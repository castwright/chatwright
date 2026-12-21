#!/usr/bin/env bash
# stream-check.sh — the measuring half of the streaming-machine acceptance
# tests. It reads; it never changes Chatwright's files or settings.
#
#   stream-check.sh verify   ARCHIVE [SHA256SUMS]  checksum, unpack, --version
#   stream-check.sh snapshot DIR                   fingerprint config/secrets/fonts
#   stream-check.sh compare  DIR                   same files as the snapshot?
#   stream-check.sh watch    [MINUTES] [PORT]      sample memory, files, threads,
#                                                  sources and viewers to a CSV
#   stream-check.sh report   CSV [ERROR_LOG]       sum up a watch CSV
#
# watch finds the Chatwright listening on PORT, reads http://127.0.0.1:PORT/api/state
# once a minute (PORT defaults to 3131) and writes stream-check-<time>.csv in
# the current folder. MINUTES 0 (the default) runs until Ctrl-C.
#
# STREAM_CHECK_INTERVAL sets the seconds between samples (default 60).
# Needs bash, curl, python3 and ps: Linux and macOS.
set -euo pipefail

die() { echo "stream-check: $*" >&2; exit 2; }

sha() {
  if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

cmd_verify() {
  local archive=${1:?archive}
  local sums=${2:-$(dirname "$archive")/SHA256SUMS}
  [ -f "$sums" ] || die "no $sums (download SHA256SUMS from the same release)"
  local want got name
  name=$(basename "$archive")
  want=$(awk -v n="$name" '$2 == n || $2 == "*"n {print $1}' "$sums")
  [ -n "$want" ] || die "$name isn't listed in $sums"
  got=$(sha "$archive" | awk '{print $1}')
  if [ "$want" != "$got" ]; then echo "FAIL checksum: $name"; return 1; fi
  echo "ok   checksum: $name"
  local out; out=$(mktemp -d)
  case "$archive" in
    *.zip) unzip -q "$archive" -d "$out" ;;
    *) tar -xzf "$archive" -C "$out" ;;
  esac
  local bin; bin=$(find "$out" -type f \( -name chatwright -o -name chatwright.exe \) | head -1)
  [ -n "$bin" ] || die "no Chatwright executable in $archive"
  echo "ok   version:  $("$bin" --version)"
  if [ "$(uname -s)" = Darwin ]; then
    if codesign --verify --strict "$bin" 2>/dev/null; then
      echo "ok   signed:   $(codesign -dv "$bin" 2>&1 | sed -n 's/^Authority=//p' | head -1)"
    else
      echo "note signed:   no (0.23.3 and older are unsigned)"
    fi
  fi
  rm -rf "$out"
}

# fingerprint prints one line per file: hash and name. Values are never printed.
fingerprint() {
  local dir=$1 f
  for f in config.json secrets.json; do
    if [ -f "$dir/$f" ]; then echo "$(sha "$dir/$f" | awk '{print $1}')  $f"; else echo "missing  $f"; fi
  done
  if [ -d "$dir/fonts" ]; then
    (cd "$dir" && find fonts -type f | LC_ALL=C sort | while read -r f; do echo "$(sha "$f" | awk '{print $1}')  $f"; done)
  fi
}

cmd_snapshot() {
  local dir=${1:?folder}
  [ -d "$dir" ] || die "no folder $dir"
  local snap="$dir/.stream-check-snapshot"
  fingerprint "$dir" > "$snap"
  echo "snapshot of $(wc -l < "$snap" | tr -d ' ') files in $snap"
}

cmd_compare() {
  local dir=${1:?folder}
  local snap="$dir/.stream-check-snapshot"
  [ -f "$snap" ] || die "no snapshot in $dir: run snapshot first"
  if diff <(cat "$snap") <(fingerprint "$dir") >/dev/null; then
    echo "ok   same files as the snapshot ($(wc -l < "$snap" | tr -d ' '))"
  else
    echo "DIFF changed since the snapshot (< before, > now; names only):"
    diff <(cat "$snap") <(fingerprint "$dir") | grep '^[<>]' | awk '{print $1, $3}'
    return 1
  fi
}

# pid_of finds the Chatwright listening on PORT; CHATWRIGHT_PID overrides.
pid_of() {
  local port=$1 p=""
  if [ -n "${CHATWRIGHT_PID:-}" ]; then echo "$CHATWRIGHT_PID"; return; fi
  if command -v lsof >/dev/null; then
    p=$(lsof -nP -iTCP:"$port" -sTCP:LISTEN -t 2>/dev/null | head -1 || true)
  elif command -v ss >/dev/null; then
    p=$(ss -ltnpH "sport = :$port" 2>/dev/null | sed -n 's/.*pid=\([0-9]*\).*/\1/p' | head -1)
  fi
  if [ -z "$p" ] && [ "$(pgrep -x chatwright 2>/dev/null | wc -l)" -eq 1 ]; then p=$(pgrep -x chatwright); fi
  echo "$p"
}

proc_stats() { # rss_kb fds threads
  local pid=$1 rss fds thr
  rss=$(ps -o rss= -p "$pid" | tr -d ' ')
  if [ -d "/proc/$pid" ]; then
    fds=$(find "/proc/$pid/fd" -mindepth 1 -maxdepth 1 2>/dev/null | wc -l | tr -d ' ')
    thr=$(awk '/^Threads:/{print $2}' "/proc/$pid/status")
  else
    fds=$(lsof -p "$pid" 2>/dev/null | tail -n +2 | wc -l | tr -d ' ')
    thr=$(ps -M -p "$pid" 2>/dev/null | tail -n +2 | wc -l | tr -d ' ')
  fi
  echo "$rss,$fds,$thr"
}

state_fields() { # tw_viewers,yt_viewers,states
  curl -fsS --max-time 5 "http://127.0.0.1:$1/api/state" 2>/dev/null | python3 -c '
import json, sys
try:
    s = json.load(sys.stdin)
except Exception:
    print(",,state-unreachable"); sys.exit()
v = s.get("viewers", {})
def n(p):
    c = (v.get(p) or {}).get("count")
    return "" if c is None else str(c)
src = " ".join("%s=%s" % ((x.get("channel") or x.get("platform") or "?").replace(" ", "_"), x.get("state")) for x in s.get("sources", []))
print("%s,%s,%s" % (n("twitch"), n("youtube"), src))
'
}

cmd_watch() {
  local minutes=${1:-0} port=${2:-3131}
  local csv; csv="stream-check-$(date +%Y%m%d-%H%M).csv"
  local pid; pid=$(pid_of "$port")
  [ -n "$pid" ] || die "no Chatwright listening on port $port (set CHATWRIGHT_PID to pick one)"
  echo "t,rss_kb,fds,threads,tw_viewers,yt_viewers,states" > "$csv"
  local every=${STREAM_CHECK_INTERVAL:-60}
  echo "watching pid $pid on port $port every ${every}s -> $csv (Ctrl-C to stop)"
  local start t=0
  start=$(date +%s)
  trap 'echo; cmd_report "$csv"; exit 0' INT TERM
  while :; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "$t,,,,,,process-gone" >> "$csv"; echo "Chatwright stopped"; break
    fi
    echo "$t,$(proc_stats "$pid"),$(state_fields "$port")" >> "$csv"
    if [ "$minutes" -gt 0 ] && [ "$t" -ge $((minutes * 60)) ]; then break; fi
    sleep "$every"
    t=$(( $(date +%s) - start ))
  done
  cmd_report "$csv"
}

cmd_report() {
  local csv=${1:?csv} log=${2:-error.log}
  python3 - "$csv" <<'PY'
import csv, sys
rows = [r for r in csv.DictReader(open(sys.argv[1])) if r["rss_kb"]]
if not rows:
    print("no samples"); sys.exit()
rss = [int(r["rss_kb"]) for r in rows]
half = rss[len(rss)//2:]
print("samples: %d over %d min" % (len(rows), int(rows[-1]["t"]) // 60))
print("memory:  start %.1f MB, end %.1f MB, max %.1f MB; second half %.1f -> %.1f MB" % (
    rss[0]/1024, rss[-1]/1024, max(rss)/1024, half[0]/1024, half[-1]/1024))
for k in ("fds", "threads"):
    v = [int(r[k]) for r in rows]
    print("%-8s start %d, end %d, max %d" % (k + ":", v[0], v[-1], max(v)))
bad = {}
for r in rows:
    for kv in r["states"].split():
        name, _, st = kv.partition("=")
        if st != "live":
            bad.setdefault(name, []).append("%dm %s" % (int(r["t"]) // 60, st))
    if r["states"] == "state-unreachable":
        bad.setdefault("api", []).append("%dm unreachable" % (int(r["t"]) // 60))
if bad:
    for k, v in bad.items():
        print("not live: %s in %d sample(s): %s" % (k, len(v), ", ".join(v[:8]) + (" ..." if len(v) > 8 else "")))
else:
    print("sources: live in every sample")
for p, k in (("twitch", "tw_viewers"), ("youtube", "yt_viewers")):
    n = sum(1 for r in rows if r[k])
    print("%-8s viewer count in %d of %d samples" % (p + ":", n, len(rows)))
if any(r["states"] == "process-gone" for r in csv.DictReader(open(sys.argv[1]))):
    print("PROCESS STOPPED during the watch")
PY
  if [ -s "$log" ]; then
    echo "error.log: $(wc -l < "$log" | tr -d ' ') line(s) — last 5:"; tail -5 "$log"
  elif [ -e "$log" ]; then echo "error.log: empty"
  else echo "error.log: none ($log)"
  fi
}

case "${1:-}" in
  verify|snapshot|compare|watch|report) c=$1; shift; "cmd_$c" "$@" ;;
  *) sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
