package main

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Every page the server routes to must be in the embedded tree, so a file
// dropped from public/ fails here rather than as a 404 on stream.
func TestEmbeddedPages(t *testing.T) {
	want := []string{
		"panel.html", "dock.html", "setup.html", "info.html", "overlay.html",
		"overlay.css", "info-logic.js", "dock-logic.js", "viewer-bar.js",
		"overlay-options.js", "setup-logic.js", "actions-logic.js", "favicon.svg",
	}
	p := pages()
	for _, name := range want {
		if _, err := fs.Stat(p, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The README says the page titles name duplexchat; OBS and the browser show
// them, so a leftover multichat one is the first thing a user notices.
func TestPageTitlesSayDuplexchat(t *testing.T) {
	p := pages()
	names, err := fs.Glob(p, "*.html")
	if err != nil || len(names) == 0 {
		t.Fatalf("no pages: %v", err)
	}
	title := regexp.MustCompile(`<title>([^<]*)</title>`)
	for _, name := range names {
		b, _ := fs.ReadFile(p, name)
		got := ""
		if m := title.FindSubmatch(b); m != nil {
			got = string(m[1])
		}
		if !strings.HasPrefix(got, "duplexchat — ") {
			t.Errorf("%s: title %q, want duplexchat — …", name, got)
		}
	}
}
