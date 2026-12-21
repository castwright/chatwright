package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/castwright/chatwright/internal/app"
)

type fakeEvents struct {
	on    bool
	sets  []bool
	kinds [][]string
}

func (f *fakeEvents) SetTwitchEventKinds(kinds []string) app.TwitchEventsState {
	f.on = len(kinds) > 0
	f.kinds = append(f.kinds, kinds)
	return f.TwitchEvents()
}

func (f *fakeEvents) TwitchEvents() app.TwitchEventsState {
	if !f.on {
		return app.TwitchEventsState{Kinds: []string{}, State: "off"}
	}
	return app.TwitchEventsState{On: true, Kinds: []string{"follow"}, State: "live"}
}

func (f *fakeEvents) SetTwitchEvents(on bool) app.TwitchEventsState {
	f.on = on
	f.sets = append(f.sets, on)
	return f.TwitchEvents()
}

func eventsRequest(t *testing.T, ev TwitchEvents, method, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	s := New(Options{Pages: fstest.MapFS{}, Port: 3131, Token: "tok", TwitchEvents: ev})
	r := httptest.NewRequest(method, "/api/twitch-events", strings.NewReader(body))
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

func TestTwitchEventsRoute(t *testing.T) {
	f := &fakeEvents{}
	if rec := eventsRequest(t, f, http.MethodGet, "", ""); rec.Code != 200 ||
		rec.Body.String() != `{"on":false,"kinds":[],"state":"off","detail":""}` {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if rec := eventsRequest(t, f, http.MethodPost, `{"on":true}`, "tok"); rec.Code != 200 ||
		rec.Body.String() != `{"on":true,"kinds":["follow"],"state":"live","detail":""}` {
		t.Fatalf("POST on = %d %s", rec.Code, rec.Body)
	}
	if rec := eventsRequest(t, f, http.MethodPost, `{"on":false}`, "tok"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"off"`) {
		t.Fatalf("POST off = %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{``, `{}`, `null`, `{"on":"yes"}`, `{"on":1}`, `{not json`, `[true]`, `{"on":` + strings.Repeat(" ", 70000) + `true}`} {
		if rec := eventsRequest(t, f, http.MethodPost, body, "tok"); rec.Code != 400 {
			t.Errorf("POST %.20q = %d %s, want 400", body, rec.Code, rec.Body)
		}
	}
	if len(f.sets) != 2 {
		t.Fatalf("SetTwitchEvents calls = %v, want the two good ones", f.sets)
	}

	// {"kinds": […]} is the per-kind switches; not both, not junk
	if rec := eventsRequest(t, f, http.MethodPost, `{"kinds":["follow","poll"]}`, "tok"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"on":true`) {
		t.Fatalf("POST kinds = %d %s", rec.Code, rec.Body)
	}
	if rec := eventsRequest(t, f, http.MethodPost, `{"kinds":[]}`, "tok"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"state":"off"`) {
		t.Fatalf("POST no kinds = %d %s", rec.Code, rec.Body)
	}
	many := `{"kinds":[` + strings.Repeat(`"x",`, 64) + `"x"]}`
	for _, body := range []string{`{"kinds":null}`, `{"kinds":"poll"}`, `{"kinds":[1]}`, `{"on":true,"kinds":["poll"]}`, many} {
		if rec := eventsRequest(t, f, http.MethodPost, body, "tok"); rec.Code != 400 {
			t.Errorf("POST %.30q = %d %s, want 400", body, rec.Code, rec.Body)
		}
	}
	if got := fmt.Sprint(f.kinds); got != "[[follow poll] []]" || len(f.sets) != 2 {
		t.Fatalf("kinds calls = %s, sets = %v", got, f.sets)
	}
}

// Changing it is gated like the panel's other buttons; reading isn't.
func TestTwitchEventsRouteGate(t *testing.T) {
	f := &fakeEvents{}
	for _, tok := range []string{"", "wrong"} {
		if rec := eventsRequest(t, f, http.MethodPost, `{"on":true}`, tok); rec.Code != 403 {
			t.Errorf("token %q: %d, want 403", tok, rec.Code)
		}
	}
	if len(f.sets) != 0 {
		t.Fatalf("a refused request changed it: %v", f.sets)
	}
	if rec := eventsRequest(t, f, http.MethodDelete, ``, "tok"); rec.Code != 404 {
		t.Errorf("DELETE = %d, want 404", rec.Code)
	}
	if rec := eventsRequest(t, nil, http.MethodGet, ``, ""); rec.Code != 404 {
		t.Errorf("no TwitchEvents: GET = %d, want 404", rec.Code)
	}
}
