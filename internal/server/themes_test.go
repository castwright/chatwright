package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/castwright/chatwright/internal/config"
)

type fakeThemes struct {
	saved config.Object
	sets  []string
}

func (f *fakeThemes) Themes() config.Object { return f.saved }
func (f *fakeThemes) SetTheme(kind, name string) config.Object {
	f.sets = append(f.sets, kind+"="+name)
	m := map[string]any{}
	for _, fl := range f.saved {
		m[fl.Key] = fl.Value
	}
	m[kind] = name
	f.saved = config.ThemeChoices(m)
	return f.saved
}

var themePages = fstest.MapFS{
	"themes/overlay/minimal.css":       {Data: []byte("/* minimal */")},
	"themes/overlay/high-contrast.css": {Data: []byte("/* hc */")},
	"themes/dock/light.css":            {Data: []byte("/* light */")},
}

func themeServer(t *testing.T, th *fakeThemes) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "overlay"), 0o755)
	os.WriteFile(filepath.Join(dir, "overlay", "Brand.css"), []byte("/* brand */"), 0o644)
	opts := Options{Pages: themePages, Port: 3131, Token: "tok", ThemesDir: dir}
	if th != nil {
		opts.Themes = th
	}
	return New(opts), dir
}

func postTheme(t *testing.T, s *Server, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/themes", strings.NewReader(body))
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3131"
	r.Header.Set("Origin", "http://127.0.0.1:3131")
	if token != "" {
		r.Header.Set("X-Dock-Token", token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

func TestThemesList(t *testing.T) {
	s, _ := themeServer(t, &fakeThemes{saved: config.ThemeChoices(map[string]any{"overlay": "minimal", "dock": "gone"})})
	rec := get(t, s, "/api/themes")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var got map[string]ThemeKind
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	ov, dk := got["overlay"], got["dock"]
	if ov.Theme != "minimal" || ov.Missing {
		t.Errorf("overlay: %+v", ov)
	}
	names := []string{}
	for _, c := range ov.Themes {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "default,Brand,high-contrast,minimal" || !ov.Themes[1].Custom || ov.Themes[2].Custom {
		t.Errorf("overlay themes: %+v", ov.Themes)
	}
	if dk.Theme != "gone" || !dk.Missing {
		t.Errorf("a saved theme whose file went away should say so: %+v", dk)
	}
	// no Themes wired: no route (the panel hides its card)
	s, _ = themeServer(t, nil)
	if rec := get(t, s, "/api/themes"); rec.Code != 404 {
		t.Errorf("unwired: %d", rec.Code)
	}
}

func TestSetTheme(t *testing.T) {
	th := &fakeThemes{}
	s, _ := themeServer(t, th)
	cases := []struct {
		body, token string
		code        int
	}{
		{`{"kind":"overlay","name":"minimal"}`, "", 403}, // gated like the panel
		{`{"kind":"overlay","name":"minimal"}`, "tok", 200},
		{`{"kind":"overlay","name":"Brand"}`, "tok", 200},
		{`{"kind":"dock","name":"light"}`, "tok", 200},
		{`{"kind":"dock","name":"default"}`, "tok", 200},
		{`{"kind":"dock","name":"minimal"}`, "tok", 404}, // an overlay theme
		{`{"kind":"overlay","name":"nope"}`, "tok", 404},
		{`{"kind":"panel","name":"minimal"}`, "tok", 400},
		{`{"kind":"overlay","name":"../dock/light"}`, "tok", 400},
		{`{"kind":"overlay"}`, "tok", 400},
		{`not json`, "tok", 400},
	}
	for _, c := range cases {
		if rec := postTheme(t, s, c.body, c.token); rec.Code != c.code {
			t.Errorf("%s (token %q): %d %s, want %d", c.body, c.token, rec.Code, rec.Body, c.code)
		}
	}
	if got := strings.Join(th.sets, " "); got != "overlay=minimal overlay=Brand dock=light dock=default" {
		t.Errorf("saved: %s", got)
	}
	rec := postTheme(t, s, `{"kind":"overlay","name":"high-contrast"}`, "tok")
	if !strings.Contains(rec.Body.String(), `"overlay":{"theme":"high-contrast","missing":false`) {
		t.Errorf("answer is the new state: %s", rec.Body)
	}
}

func TestThemeFiles(t *testing.T) {
	th := &fakeThemes{saved: config.ThemeChoices(map[string]any{"overlay": "Brand"})}
	s, dir := themeServer(t, th)
	for _, c := range []struct {
		path, body string
		code       int
	}{
		{"/themes/overlay/minimal.css", "/* minimal */", 200},
		{"/themes/overlay/Brand.css", "/* brand */", 200},
		{"/themes/overlay/default.css", "", 200},
		{"/themes/dock/light.css", "/* light */", 200},
		{"/themes/dock/minimal.css", "not found", 404},
		{"/themes/overlay/nope.css", "not found", 404},
		{"/themes/overlay/minimal", "not found", 404},
		{"/themes/overlay/..%2Fdock%2Flight.css", "not found", 404},
		{"/themes/panel/minimal.css", "not found", 404},
		{"/theme/overlay.css", "/* brand */", 200}, // the saved one
		{"/theme/dock.css", "", 200},               // none saved: empty, the built-in look
	} {
		rec := get(t, s, c.path)
		if rec.Code != c.code || rec.Body.String() != c.body {
			t.Errorf("%s: %d %q, want %d %q", c.path, rec.Code, rec.Body, c.code, c.body)
		}
		if c.code == 200 && (rec.Header().Get("Content-Type") != "text/css; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-cache") {
			t.Errorf("%s headers: %v", c.path, rec.Header())
		}
	}
	// the saved theme's file goes away: the built-in look, not an error
	os.Remove(filepath.Join(dir, "overlay", "Brand.css"))
	if rec := get(t, s, "/theme/overlay.css"); rec.Code != 200 || rec.Body.String() != "" {
		t.Errorf("after removing it: %d %q", rec.Code, rec.Body)
	}
	// /theme/<kind>.css works with nothing wired, since every page links it
	s, _ = themeServer(t, nil)
	if rec := get(t, s, "/theme/overlay.css"); rec.Code != 200 || rec.Body.String() != "" {
		t.Errorf("unwired: %d %q", rec.Code, rec.Body)
	}
}

func putTheme(t *testing.T, s *Server, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3131"
	r.Header.Set("Origin", "http://127.0.0.1:3131")
	if token != "" {
		r.Header.Set("X-Dock-Token", token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

func TestSaveTheme(t *testing.T) {
	th := &fakeThemes{saved: config.ThemeChoices(map[string]any{"overlay": "Brand"})}
	s, dir := themeServer(t, th)
	for _, c := range []struct {
		path, body, token string
		code              int
	}{
		{"/themes/overlay/Neon.css", ":root{}", "", 403}, // gated like the panel
		{"/themes/overlay/Neon.css", ":root{--size:20px}", "tok", 200},
		{"/themes/overlay/My%20Theme.css", ":root{}", "tok", 200},
		{"/themes/overlay/minimal.css", ":root{}", "tok", 409}, // a preset's name
		{"/themes/overlay/brand.css", ":root{}", "tok", 409},   // Brand in other capitals
		{"/themes/overlay/default.css", ":root{}", "tok", 400},
		{"/themes/overlay/..%2Fdock%2Fx.css", ":root{}", "tok", 400},
		{"/themes/panel/x.css", ":root{}", "tok", 400},
		{"/themes/overlay/x", ":root{}", "tok", 404},
		{"/themes/overlay/Bin.css", "\xff\xfe", "tok", 400},
		{"/themes/overlay/Huge.css", strings.Repeat("a", 64<<10+1), "tok", 400},
	} {
		if rec := putTheme(t, s, c.path, c.body, c.token); rec.Code != c.code {
			t.Errorf("PUT %s (token %q): %d %s, want %d", c.path, c.token, rec.Code, rec.Body, c.code)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "overlay", "Neon.css")); string(b) != ":root{--size:20px}" {
		t.Errorf("Neon.css = %q", b)
	}
	if rec := get(t, s, "/themes/overlay/My%20Theme.css"); rec.Code != 200 {
		t.Errorf("a name with a space: %d", rec.Code)
	}
	if len(th.sets) != 0 {
		t.Errorf("saving a theme nobody uses picked it: %v", th.sets)
	}
	// saving the one in use reloads the pages: the same choice, sent again
	rec := putTheme(t, s, "/themes/overlay/Brand.css", "/* new brand */", "tok")
	if rec.Code != 200 || strings.Join(th.sets, " ") != "overlay=Brand" {
		t.Errorf("saving the theme in use: %d %s, sets %v", rec.Code, rec.Body, th.sets)
	}
	if !strings.Contains(rec.Body.String(), `"name":"Neon","custom":true`) {
		t.Errorf("answer is the new state: %s", rec.Body)
	}
	if rec := get(t, s, "/theme/overlay.css"); rec.Body.String() != "/* new brand */" {
		t.Errorf("saved theme now: %q", rec.Body)
	}
	// no themes folder: nowhere to save
	s = New(Options{Pages: themePages, Port: 3131, Token: "tok", Themes: th})
	if rec := putTheme(t, s, "/themes/overlay/Neon.css", ":root{}", "tok"); rec.Code != 503 {
		t.Errorf("no folder: %d", rec.Code)
	}
}
