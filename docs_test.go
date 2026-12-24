package main

// The setup page sends people to docs/SETUP-SENDING.md on GitHub, and the
// docs link to each other. A renamed or missing file breaks those links only
// after main moves, so check them here: every link to a file in this repo,
// absolute or relative, names a file that exists.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/castwright/chatwright/internal/server"
)

var (
	repoBlob = regexp.MustCompile(`https://github\.com/castwright/chatwright/blob/main/([^"'\s)#?]+)`)
	mdLink   = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading  = regexp.MustCompile(`(?m)^#{1,6} (.+)$`)
)

// anchors are the #fragments GitHub gives a Markdown file's headings:
// lowercased, punctuation dropped, spaces to hyphens.
func anchors(md string) map[string]bool {
	out := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(md, -1) {
		var b strings.Builder
		for _, r := range strings.ToLower(m[1]) {
			switch {
			case r == ' ':
				b.WriteRune('-')
			case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r):
				b.WriteRune(r)
			}
		}
		out[b.String()] = true
	}
	return out
}

func TestLinksToRepoFilesExist(t *testing.T) {
	var files []string
	for _, glob := range []string{"public/*.html", "*.md", "docs/*.md"} {
		m, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	exists := func(from, path string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s links to %s, which doesn't exist", from, path)
		}
	}
	checked := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range repoBlob.FindAllStringSubmatch(string(b), -1) {
			exists(f, filepath.FromSlash(m[1]))
			checked++
		}
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		for _, m := range mdLink.FindAllStringSubmatch(string(b), -1) {
			target, frag, _ := strings.Cut(m[1], "#")
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			path := f
			if target != "" {
				path = filepath.Join(filepath.Dir(f), filepath.FromSlash(target))
				exists(f, path)
			}
			checked++
			if frag == "" || !strings.HasSuffix(path, ".md") {
				continue
			}
			if md, err := os.ReadFile(path); err == nil && !anchors(string(md))[frag] {
				t.Errorf("%s links to %s#%s, which has no such heading", f, filepath.ToSlash(path), frag)
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no links to check; the patterns are wrong")
	}
}

// Every address the docs tell you to open — on this machine or from another
// one — is a page the server really serves.
var docURL = regexp.MustCompile("http://(?:127\\.0\\.0\\.1|192\\.168\\.[0-9x.]+):3131(/[^\\s)*`\"\u2026]*)?")

func TestDocsAddressesAreServed(t *testing.T) {
	feed := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }) // the hub, when it runs
	emotes := func(context.Context) any { return map[string]any{"channels": []any{}} }                      // the lister, when it runs
	srv := server.New(server.Options{Pages: pages(), Port: 3131, Events: feed, Emotes: emotes})
	files, _ := filepath.Glob("docs/*.md")
	checked, lanChecked := 0, 0
	for _, f := range append(files, "README.md") {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range docURL.FindAllStringSubmatch(string(b), -1) {
			path := m[1]
			if path == "" {
				path = "/"
			}
			// a network address is one the DJ machine opens, so ask from
			// another machine the way it would
			peer, host := "127.0.0.1:50000", "127.0.0.1:3131"
			lan := strings.HasPrefix(m[0], "http://192.168.")
			if lan {
				peer, host = "192.168.1.30:50000", "192.168.1.20:3131"
			}
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr, r.Host = peer, host
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, r)
			if rec.Code != 200 {
				t.Errorf("%s: %s answers %d", f, m[0], rec.Code)
			}
			checked++
			if lan {
				lanChecked++
			}
		}
	}
	if checked == 0 || lanChecked == 0 {
		t.Fatalf("checked %d addresses, %d of them network ones; the pattern is wrong", checked, lanChecked)
	}
}

// OBS-SETUP.md says a dock added from another machine "can't do anything":
// the page loads, but the session it needs to send is refused.
func TestDockFromAnotherMachineCantSend(t *testing.T) {
	srv := server.New(server.Options{Pages: pages(), Port: 3131, Token: "t"})
	for path, want := range map[string]int{"/dock": 200, "/api/dock/session": 403, "/api/setup/state": 403} {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr, r.Host = "192.168.1.30:50000", "192.168.1.20:3131"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Errorf("%s from the network answers %d, want %d", path, rec.Code, want)
		}
	}
}

// The setup page's "Steps:" link is the guide in this repo, not the fork's.
func TestSetupPageLinksToThisRepositorysGuide(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("public", "setup.html"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "https://github.com/castwright/chatwright/blob/main/docs/SETUP-SENDING.md"
	if !strings.Contains(string(b), `href="`+want+`"`) {
		t.Errorf("setup.html doesn't link to %s", want)
	}
}

var (
	readmeParam = regexp.MustCompile("(?m)^\\| `([a-z]+)=")
	pageParam   = regexp.MustCompile(`q\.get\('([a-z]+)'\)`)
)

// The README's overlay parameter table lists exactly the parameters the
// overlay reads: none missing, none made up.
func TestReadmeOverlayParametersMatchTheOverlay(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(readme)
	start := strings.Index(s, "## Overlay parameters")
	if start < 0 {
		t.Fatal(`README has no "## Overlay parameters" section`)
	}
	section := s[start+1:]
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	documented := map[string]bool{}
	for _, m := range readmeParam.FindAllStringSubmatch(section, -1) {
		documented[m[1]] = true
	}
	read := map[string]bool{}
	for _, f := range []string{"overlay.html", "overlay-options.js", "viewer-bar.js", "event-lines.js", "theme-link.js"} {
		b, err := os.ReadFile(filepath.Join("public", f))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range pageParam.FindAllStringSubmatch(string(b), -1) {
			read[m[1]] = true
		}
	}
	if len(read) < 10 {
		t.Fatalf("found only %d parameters in the overlay — is the pattern still right?", len(read))
	}
	for p := range read {
		if !documented[p] {
			t.Errorf("the overlay reads ?%s=, but the README's table doesn't list it", p)
		}
	}
	for p := range documented {
		if !read[p] {
			t.Errorf("the README lists ?%s=, but the overlay doesn't read it", p)
		}
	}
}
