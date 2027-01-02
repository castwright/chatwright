package app

import (
	"context"
	"sync"
	"time"

	"github.com/castwright/chatwright/internal/sources"
)

// standIn is the reader on the engine's own YouTube broadcast while the
// engine's chat feed isn't reading it and no source in the list does (#249):
// at 90 % of the day's quota the engine stops reading chat but stays on air,
// and an Unlisted broadcast has no source to go back to.
type standIn struct {
	mu    sync.Mutex
	shown map[string]bool // the chat page's recent lines: true if the stand-in's
	queue []string

	// Only StandIn's goroutine uses these.
	video   string
	reader  Adapter
	waiting string
	ticks   int
}

const (
	standInEvery = time.Second
	// standInAfter is how many looks in a row find nobody reading the
	// broadcast before the stand-in starts: a source that's reconnecting has
	// no broadcast for a moment. The chat page's backlog covers the wait.
	standInAfter = 3
	standInShown = 3000
)

// first says whether to show a chat page line. The stand-in and a source can
// both have one when either takes over from the other: the stand-in leaves
// out what any source showed, and a source what the stand-in showed. Between
// sources nothing changes.
func (s *standIn) first(fields []Field, mine bool) bool {
	id := ""
	for _, f := range fields {
		if f.Key == "id" {
			id, _ = f.Value.(string)
		}
	}
	if id == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if by, ok := s.shown[id]; ok {
		return !mine && !by
	}
	if s.shown == nil {
		s.shown = map[string]bool{}
	}
	s.shown[id] = mine
	s.queue = append(s.queue, id)
	if len(s.queue) > standInShown {
		delete(s.shown, s.queue[0])
		s.queue = s.queue[1:]
	}
	return true
}

// StandIn keeps the stand-in and removal readers until ctx ends.
func (a *App) StandIn(ctx context.Context) {
	t := time.NewTicker(standInEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			a.standInFor("", "")
			a.removalsFor("")
			return
		case <-t.C:
			a.standInLook()
			a.removalsLook()
		}
	}
}

// standInLook starts or stops the stand-in for how things are now.
func (a *App) standInLook() {
	s := &a.standIn
	video, title, ok := "", "", false
	if a.EngineUncovered != nil {
		video, title, ok = a.EngineUncovered()
	}
	if ok {
		_, taken := a.YouTubeSource(video)
		ok = !taken
	}
	if !ok {
		s.waiting, s.ticks = "", 0
		a.standInFor("", "")
		return
	}
	if s.reader != nil && s.video == video {
		return
	}
	if s.waiting != video {
		s.waiting, s.ticks = video, 0
	}
	if s.ticks++; s.ticks >= standInAfter {
		a.standInFor(video, title)
	}
}

// standInFor puts the stand-in on video, or stops it ("").
func (a *App) standInFor(video, title string) {
	s := &a.standIn
	if s.reader != nil {
		s.reader.Stop()
		s.reader, s.video = nil, ""
	}
	f := a.Readers["youtube"]
	if video == "" || f == nil {
		return
	}
	h := a.EngineYouTube(video, title)
	show := h.Message
	h.Message = func(fields []Field) {
		if s.first(fields, true) {
			show(fields)
		}
	}
	ad, _, err := f(sources.Entry{ID: EngineSourceID, Platform: "youtube", URL: "https://www.youtube.com/watch?v=" + video}, h)
	if err != nil {
		return
	}
	s.reader, s.video = ad, video
	ad.Start()
}
