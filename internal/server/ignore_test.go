package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/config"
)

type fakeIgnore struct{ list app.IgnoreList }

func (f *fakeIgnore) Ignore() app.IgnoreList { return config.IgnoreLists(f.list) }
func (f *fakeIgnore) SetIgnore(l app.IgnoreList) app.IgnoreList {
	f.list = config.IgnoreLists(l)
	return f.list
}

func ignoreRequest(t *testing.T, ig Ignore, method, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	s := New(Options{Pages: fstest.MapFS{}, Port: 3131, Token: "tok", Ignore: ig})
	r := httptest.NewRequest(method, "/api/ignore", strings.NewReader(body))
	r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3131"
	if method == http.MethodPost {
		r.Header.Set("Origin", "http://127.0.0.1:3131")
	}
	if token != "" {
		r.Header.Set("X-Dock-Token", token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	return rec
}

func TestIgnoreRoute(t *testing.T) {
	f := &fakeIgnore{}
	if rec := ignoreRequest(t, f, http.MethodGet, "", ""); rec.Code != 200 || rec.Body.String() != `{"twitch":[],"youtube":[]}` {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if rec := ignoreRequest(t, f, http.MethodPost, `{"twitch":["Nightbot"],"youtube":["UCx"]}`, ""); rec.Code != 403 {
		t.Fatalf("POST without the session = %d, want 403", rec.Code)
	}
	if rec := ignoreRequest(t, f, http.MethodPost, `{"twitch":["Nightbot"],"youtube":["UCx"]}`, "tok"); rec.Code != 200 || rec.Body.String() != `{"twitch":["nightbot"],"youtube":["UCx"]}` {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body)
	}
	many := `{"twitch":[` + strings.Repeat(`"a",`, maxIgnored) + `"a"],"youtube":[]}`
	for _, body := range []string{``, `{}`, `null`, `{"twitch":[]}`, `{"twitch":"a","youtube":[]}`, `{not json`, many} {
		if rec := ignoreRequest(t, f, http.MethodPost, body, "tok"); rec.Code != 400 {
			t.Errorf("POST %.30q = %d %s, want 400", body, rec.Code, rec.Body)
		}
	}
	if s := New(Options{Pages: fstest.MapFS{}, Port: 3131, Token: "tok"}); s != nil {
		r := httptest.NewRequest(http.MethodGet, "/api/ignore", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:50000", "127.0.0.1:3131"
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, r)
		if rec.Code != 404 {
			t.Errorf("no Ignore option: GET = %d, want 404", rec.Code)
		}
	}
}
