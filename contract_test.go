package main

// The pages are carried over unchanged, so the server has to answer every
// URL they use. This reads every embedded page, finds each local URL it
// references, and checks the server accounts for it: served now, behind the
// gate, or listed below as landing with a later issue. A page that starts
// using a route nobody serves fails here, not on stream.

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var localURL = regexp.MustCompile("['\"`](/(?:api|fonts|events|overlay|dock|setup|info|viewer-bar|dock-logic|info-logic|actions-logic|overlay-options|favicon)[^'\"`?#$ ]*)")

// notYet are routes the pages call that arrive with later issues. When one
// lands, move it out of here and the test checks it's really served.
var notYet = map[string]string{}

// gated are the panel's writes: without the session headers they're a 403,
// which proves the route exists.
var gated = map[string]string{
	"/api/sources":     "POST",
	"/api/sources/":    "DELETE", // + <id>, and <id>/reconnect
	"/api/test":        "POST",
	"/api/clear":       "POST",
	"/api/dock/target": "POST",
	"/api/send":        "POST",
	"/api/setup/state": "GET",
	"/api/setup/":      "POST", // + <platform>/<action>

	"/api/setup/twitch/signin":   "POST",
	"/api/setup/twitch/signout":  "POST",
	"/api/setup/twitch/cancel":   "POST",
	"/api/setup/youtube/signin":  "POST",
	"/api/setup/youtube/signout": "POST",
	"/api/setup/youtube/client":  "POST",
	"/api/setup/youtube/viewers": "POST",
	"/api/act/settings":          "POST", // the channel actions switch (#109)
	"/api/act/state":             "GET",  // what the dock's message menu offers (#109)
	"/api/act/twitch/modes":      "GET",  // the channel panel's chat modes (#109)
	"/api/act/twitch/":           "POST", // + <action>, from the channel panel
	"/api/act/":                  "POST", // + <platform>/<action>

	"/api/info/state":          "GET",
	"/api/info/current":        "GET",
	"/api/info/categories":     "GET",
	"/api/info/save":           "POST",
	"/api/info/presets":        "POST",
	"/api/info/presets/delete": "POST",
}

// suffix completes a prefix route the pages build on.
var suffix = map[string]string{"/api/sources/": "abcd1234", "/api/setup/": "twitch/client", "/api/act/": "twitch/delete", "/api/act/twitch/": "delete"}

func referenced(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	err := fs.WalkDir(pages(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(pages(), path)
		if err != nil {
			return err
		}
		for _, m := range localURL.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = append(out[m[1]], path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// missing is how the server says nobody serves a path: the static
// fallthrough's plain "not found", or the JSON not_found that the setup and
// info routes give a path or action they don't have.
func missing(code int, body string) bool {
	return code == 404 && (body == "not found" || strings.Contains(body, `"code":"not_found"`))
}

func TestPagesOnlyUseKnownRoutes(t *testing.T) {
	a := start(t, map[string]any{"port": freePort(t), "sources": []any{}})
	token := a.token(t)
	session := map[string]string{"origin": fmt.Sprintf("http://127.0.0.1:%d", a.port), "x-dock-token": token}
	refs := referenced(t)
	var paths []string
	for p := range refs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	if len(paths) < 20 {
		t.Fatalf("found only %d referenced URLs — is the pattern still right?", len(paths))
	}
	for _, p := range paths {
		switch {
		case notYet[p] != "":
			continue
		case gated[p] != "":
			path := p
			path += suffix[p]
			if code, body := a.do(t, gated[p], path, map[string]string{}, ""); code != 403 {
				t.Errorf("%s %s (used by %v): %d %s, want 403 from the gate", gated[p], path, refs[p], code, body)
			}
			// The gate runs before the catch-all under /api/info/ and
			// /api/setup/, so a 403 alone doesn't prove the route is there.
			// Past the gate, it must answer something other than "missing".
			body := ""
			if gated[p] == "POST" {
				body = "{}"
			}
			if code, got := a.do(t, gated[p], path, session, body); missing(code, got) {
				t.Errorf("%s %s (used by %v): past the gate, nobody serves it: %d %s", gated[p], path, refs[p], code, got)
			}
		case p == "/events":
			continue // a stream; TestViewersAndOverlayFiles reads it
		default:
			path := p
			if p == "/fonts/" {
				continue // a prefix; TestFonts covers names
			}
			if code, _, _ := a.get(t, path, ""); code != 200 && code != 204 {
				t.Errorf("GET %s (used by %v): %d", path, refs[p], code)
			}
		}
	}
	// notYet must not list routes the pages no longer use
	for p, issue := range notYet {
		if _, ok := refs[p]; !ok {
			t.Errorf("notYet lists %s (%s), which no page uses any more", p, issue)
		}
	}
}

// Every overlay setting multichat supports still gets the overlay page, so
// existing OBS browser-source URLs keep working (#15).
func TestOverlaySettingsURLs(t *testing.T) {
	a := start(t, map[string]any{"port": freePort(t), "sources": []any{}})
	for _, q := range []string{"limit=40", "fade=20", "ts=1", "dir=top", "platform=0", "badges=0", "size=22", "font=Inter", "origcolors=1", "bg=0", "bg=100",
		"viewers=1", "viewerstyle=inside", "viewersoffline=1", "viewersfmt=short", "size=20&dir=top&fade=30"} {
		code, _, body := a.get(t, "/overlay?"+q, "")
		if code != 200 || !strings.Contains(body, `id="chat"`) {
			t.Errorf("/overlay?%s: %d", q, code)
		}
	}
	_, _, body := a.get(t, "/overlay", "")
	for _, js := range []string{"/overlay-options.js", "/viewer-bar.js", "/overlay.css"} {
		if !strings.Contains(body, js) {
			t.Errorf("overlay page no longer loads %s", js)
		}
	}
	if !strings.Contains(fmt.Sprint(referenced(t)["/events"]), "overlay.html") {
		t.Error("overlay page no longer listens to /events")
	}
}
