package main

// scripts/stream-check.sh does the measuring for the streaming-machine
// acceptance tests. Those run once, by hand, on a machine CI never sees, so a
// broken script would only show up on the day. Run every subcommand here
// against a fake release, a fake folder and a fake /api/state.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func streamCheck(t *testing.T, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	script, err := filepath.Abs("scripts/stream-check.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func needShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the streaming machine is Linux; the script is bash")
	}
	for _, c := range []string{"bash", "python3", "curl", "tar"} {
		if _, err := exec.LookPath(c); err != nil {
			t.Skip(c + " not installed")
		}
	}
}

func TestStreamCheckVerify(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	name := "chatwright_9.9.9_linux_amd64"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	bin := []byte("#!/bin/sh\necho 9.9.9\n")
	tw.WriteHeader(&tar.Header{Name: name + "/chatwright", Mode: 0o755, Size: int64(len(bin))})
	tw.Write(bin)
	tw.Close()
	gz.Close()
	archive := filepath.Join(dir, name+".tar.gz")
	os.WriteFile(archive, buf.Bytes(), 0o644)
	sum := sha256.Sum256(buf.Bytes())
	sums := filepath.Join(dir, "SHA256SUMS")

	os.WriteFile(sums, []byte(hex.EncodeToString(sum[:])+"  "+name+".tar.gz\n"), 0o644)
	out, code := streamCheck(t, dir, nil, "verify", archive)
	if code != 0 || !strings.Contains(out, "ok   checksum") || !strings.Contains(out, "version:  9.9.9") {
		t.Fatalf("good archive: exit %d\n%s", code, out)
	}

	os.WriteFile(sums, []byte(strings.Repeat("0", 64)+"  "+name+".tar.gz\n"), 0o644)
	if out, code := streamCheck(t, dir, nil, "verify", archive); code == 0 || !strings.Contains(out, "FAIL checksum") {
		t.Fatalf("tampered archive passed: exit %d\n%s", code, out)
	}

	os.WriteFile(sums, []byte("x  other.tar.gz\n"), 0o644)
	if out, code := streamCheck(t, dir, nil, "verify", archive); code == 0 || !strings.Contains(out, "isn't listed") {
		t.Fatalf("unlisted archive passed: exit %d\n%s", code, out)
	}
}

func TestStreamCheckSnapshotCompare(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"port":3131}`), 0o644)
	os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(`{"never":"printed-value"}`), 0o600)
	os.MkdirAll(filepath.Join(dir, "fonts"), 0o755)
	os.WriteFile(filepath.Join(dir, "fonts", "a.ttf"), []byte("font"), 0o644)

	out, code := streamCheck(t, dir, nil, "snapshot", dir)
	if code != 0 || !strings.Contains(out, "snapshot of 3 files") {
		t.Fatalf("snapshot: exit %d\n%s", code, out)
	}
	if out, code := streamCheck(t, dir, nil, "compare", dir); code != 0 || !strings.Contains(out, "ok   same files") {
		t.Fatalf("unchanged folder: exit %d\n%s", code, out)
	}

	os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(`{"never":"changed-value"}`), 0o600)
	out, code = streamCheck(t, dir, nil, "compare", dir)
	if code == 0 || !strings.Contains(out, "secrets.json") {
		t.Fatalf("changed secrets.json not caught: exit %d\n%s", code, out)
	}
	if strings.Contains(out, "value") {
		t.Fatalf("compare printed file contents:\n%s", out)
	}
}

func TestStreamCheckWatchAndReport(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	var calls atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/state" {
			http.NotFound(w, r)
			return
		}
		n := calls.Add(1)
		yt := "live"
		if n == 2 {
			yt = "connecting"
		}
		fmt.Fprintf(w, `{"sources":[{"channel":"bench","state":"live"},{"channel":"Lofi Girl","state":%q}],`+
			`"viewers":{"twitch":{"count":12},"youtube":{"count":null}}}`, yt)
	}))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)

	// A stand-in process that stops after a few samples, so the watch ends
	// on its own the way it does when Chatwright exits.
	proc := exec.Command("sleep", "3")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	go proc.Wait()
	os.WriteFile(filepath.Join(dir, "error.log"), []byte("one\ntwo\n"), 0o644)

	out, code := streamCheck(t, dir, []string{
		"CHATWRIGHT_PID=" + strconv.Itoa(proc.Process.Pid), "STREAM_CHECK_INTERVAL=1",
	}, "watch", "0", port)
	if code != 0 {
		t.Fatalf("watch: exit %d\n%s", code, out)
	}
	for _, want := range []string{
		"samples: ",
		"memory:  start ",
		"not live: Lofi_Girl in 1 sample(s): 0m connecting",
		"twitch:  viewer count in ",
		"youtube: viewer count in 0 of ",
		"PROCESS STOPPED",
		"error.log: 2 line(s)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	csvs, _ := filepath.Glob(filepath.Join(dir, "stream-check-*.csv"))
	if len(csvs) != 1 {
		t.Fatalf("want one CSV, got %v", csvs)
	}
	data, _ := os.ReadFile(csvs[0])
	if !strings.HasPrefix(string(data), "t,rss_kb,fds,threads,tw_viewers,yt_viewers,states\n") {
		t.Fatalf("CSV header:\n%s", data)
	}
}
