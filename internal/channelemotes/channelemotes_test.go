package channelemotes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTwitch scripts the sign-in's answers and counts what was asked.
type fakeTwitch struct {
	mu      sync.Mutex
	ids     map[string]string
	emotes  map[string][]Emote
	err     error // returned by both while set
	asked   []string
	idCalls int
}

func (f *fakeTwitch) UserIDs(_ context.Context, logins []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.idCalls++
	f.asked = append(f.asked, "users "+strings.Join(logins, ","))
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]string{}
	for _, l := range logins {
		if id, ok := f.ids[l]; ok {
			out[l] = id
		}
	}
	return out, nil
}

func (f *fakeTwitch) ChannelEmotes(_ context.Context, id string) ([]Emote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, "emotes "+id)
	if f.err != nil {
		return nil, f.err
	}
	return f.emotes[id], nil
}

func (f *fakeTwitch) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

func (f *fakeTwitch) set(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }

func answer(t *testing.T, l *Lister) string {
	t.Helper()
	b, err := json.Marshal(l.Emotes(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var hype = Emote{Name: "examplHype", Image: "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_aaa/static/light/2.0", Type: "subscriptions", Tier: "1000"}

// Without a sign-in a channel still has its login, and its id once chat
// has said it; the note says why there are no emotes.
func TestWithoutASignIn(t *testing.T) {
	l := &Lister{Logins: func() []string { return []string{"examplechannel", "second", "examplechannel", ""} }}
	if got, want := answer(t, l), `{"channels":[{"login":"examplechannel","emotes":null},{"login":"second","emotes":null}],"note":"`+NoteSignIn+`"}`; got != want {
		t.Errorf("before chat\n got %s\nwant %s", got, want)
	}
	l.Room("examplechannel", "1234")
	l.Room("", "1")
	l.Room("x", "")
	if got, want := answer(t, l), `{"channels":[{"login":"examplechannel","id":"1234","emotes":null},{"login":"second","emotes":null}],"note":"`+NoteSignIn+`"}`; got != want {
		t.Errorf("after chat\n got %s\nwant %s", got, want)
	}
	l.NoTwitch = "elsewhere"
	if got := answer(t, l); !strings.HasSuffix(got, `"note":"elsewhere"}`) {
		t.Errorf("another copy sends: %s", got)
	}
	f := &fakeTwitch{err: ErrSignedOut}
	l.Twitch = f
	if got := answer(t, l); !strings.HasSuffix(got, `"note":"`+NoteSignIn+`"}`) || !strings.Contains(got, `"id":"1234"`) {
		t.Errorf("signed out: %s", got)
	}
}

// Signed in: ids chat hasn't given come from Get Users, and every channel
// lists its own emotes; [] for a channel with none, and no note.
func TestSignedIn(t *testing.T) {
	f := &fakeTwitch{ids: map[string]string{"second": "5678"}, emotes: map[string][]Emote{"1234": {hype}}}
	l := &Lister{Logins: func() []string { return []string{"examplechannel", "second", "nobody"} }, Twitch: f}
	l.Room("examplechannel", "1234")
	got := answer(t, l)
	want := `{"channels":[{"login":"examplechannel","id":"1234","emotes":[{"name":"examplHype","image":"https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_aaa/static/light/2.0","type":"subscriptions","tier":"1000"}]},{"login":"second","id":"5678","emotes":[]},{"login":"nobody","emotes":null}]}`
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	if c := strings.Join(f.calls(), "; "); c != "users second,nobody; emotes 1234; emotes 5678" {
		t.Errorf("asked %s", c)
	}
}

// Polling doesn't reach Twitch: emotes are kept for TTL, ids for good.
// A login Twitch doesn't know is asked again only after TTL too.
func TestAnswersAreKept(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)}
	f := &fakeTwitch{ids: map[string]string{"examplechannel": "1234"}, emotes: map[string][]Emote{"1234": {hype}}}
	l := &Lister{Logins: func() []string { return []string{"examplechannel", "nobody"} }, Twitch: f, Now: c.now, TTL: 10 * time.Minute, Retry: time.Minute}
	first := answer(t, l)
	for i := 0; i < 50; i++ {
		c.add(10 * time.Second)
		if got := answer(t, l); got != first {
			t.Fatalf("poll %d: %s", i, got)
		}
	}
	if n := len(f.calls()); n != 2 {
		t.Fatalf("50 polls in 8 minutes asked Twitch %d times: %v", n, f.calls())
	}
	c.add(2 * time.Minute)
	answer(t, l)
	if c := f.calls(); len(c) != 4 || c[2] != "users nobody" || c[3] != "emotes 1234" {
		t.Errorf("after TTL: %v", c)
	}
}

// A failure holds Twitch off for Retry, keeps what was already known, and
// says so; a rate limit says it's holding off.
func TestFailuresHoldOff(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)}
	f := &fakeTwitch{ids: map[string]string{"examplechannel": "1234", "second": "5678"}, emotes: map[string][]Emote{"1234": {hype}}}
	l := &Lister{Logins: func() []string { return []string{"examplechannel"} }, Twitch: f, Now: c.now, TTL: time.Minute, Retry: 30 * time.Second}
	ok := answer(t, l)
	c.add(2 * time.Minute)
	f.set(errors.New("connection refused"))
	if got := answer(t, l); got != ok {
		t.Errorf("stale emotes not kept: %s", got)
	}
	n := len(f.calls())
	for i := 0; i < 5; i++ {
		c.add(5 * time.Second)
		answer(t, l)
	}
	if len(f.calls()) != n {
		t.Errorf("asked again while holding off: %v", f.calls())
	}
	// a channel with nothing kept gets the note
	l.Logins = func() []string { return []string{"examplechannel", "second"} }
	if got := answer(t, l); !strings.HasSuffix(got, `"note":"`+NoteUnreached+`"}`) {
		t.Errorf("no note: %s", got)
	}
	c.add(time.Minute)
	f.set(ErrRateLimited)
	if got := answer(t, l); !strings.HasSuffix(got, `"note":"`+NoteHeld+`"}`) {
		t.Errorf("rate limit: %s", got)
	}
	n = len(f.calls())
	c.add(10 * time.Second)
	answer(t, l)
	if len(f.calls()) != n {
		t.Errorf("asked again inside the rate limit's hold: %v", f.calls())
	}
	c.add(time.Minute)
	f.set(nil)
	if got := answer(t, l); strings.Contains(got, "note") || !strings.Contains(got, `"id":"5678","emotes":[]`) {
		t.Errorf("recovered: %s", got)
	}
}

// Get Users takes 100 logins at most.
func TestAtMost100Logins(t *testing.T) {
	var logins []string
	for i := 0; i < 120; i++ {
		logins = append(logins, "c"+strings.Repeat("x", i%3)+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	f := &fakeTwitch{}
	l := &Lister{Logins: func() []string { return logins }, Twitch: f}
	l.Emotes(context.Background())
	if c := f.calls(); len(c) != 1 || len(strings.Split(strings.TrimPrefix(c[0], "users "), ",")) != 100 {
		t.Errorf("asked %v", c)
	}
}

// Chat's id wins over the sign-in's, and a room heard during a slow
// Twitch call doesn't wait for it.
func TestRoomDoesNotWaitOnTwitch(t *testing.T) {
	release := make(chan struct{})
	slow := &blockingTwitch{release: release, started: make(chan struct{})}
	l := &Lister{Logins: func() []string { return []string{"examplechannel"} }, Twitch: slow}
	done := make(chan Answer)
	go func() { done <- l.Emotes(context.Background()) }()
	<-slow.started
	roomed := make(chan struct{})
	go func() { l.Room("examplechannel", "1234"); close(roomed) }()
	select {
	case <-roomed:
	case <-time.After(2 * time.Second):
		t.Fatal("Room waited on Twitch")
	}
	close(release)
	<-done
	if a := l.Emotes(context.Background()); a.Channels[0].ID != "1234" {
		t.Errorf("id = %q", a.Channels[0].ID)
	}
}

type blockingTwitch struct {
	release, started chan struct{}
	once             sync.Once
}

func (b *blockingTwitch) UserIDs(context.Context, []string) (map[string]string, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return map[string]string{"examplechannel": "9999"}, nil
}

func (b *blockingTwitch) ChannelEmotes(context.Context, string) ([]Emote, error) { return nil, nil }
