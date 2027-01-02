package app

import (
	"strings"

	"github.com/castwright/chatwright/internal/sources"
)

// removalWatch is the reader that listens for removals on the engine's
// YouTube broadcast (#266). The engine's chat feed doesn't pass on every
// message taken down on YouTube, and the readers that would see it on the
// chat page wait while the feed has the chat. This one stays on the page for
// as long as the engine is live, shows nothing, and passes on what's gone.
// Only StandIn's goroutine uses it.
type removalWatch struct {
	video  string
	reader Adapter
}

// removalsLook starts, moves or stops the removal reader for how things are
// now.
func (a *App) removalsLook() {
	video := ""
	if a.EngineLive != nil {
		if v, _, _, ok := a.EngineLive(); ok {
			video = v
		}
	}
	a.removalsFor(video)
}

// removalsFor puts the removal reader on video, or stops it ("").
func (a *App) removalsFor(video string) {
	w := &a.removals
	if w.video == video {
		return
	}
	if w.reader != nil {
		w.reader.Stop()
	}
	w.reader, w.video = nil, video
	if video == "" || a.RemovalReader == nil {
		return
	}
	ad, _, err := a.RemovalReader(
		sources.Entry{ID: EngineSourceID, Platform: "youtube", URL: "https://www.youtube.com/watch?v=" + video},
		Handlers{
			Message: func([]Field) {},
			Remove: func(id string) {
				if a.YouTubeRemoved != nil {
					a.YouTubeRemoved(video, strings.TrimPrefix(id, "yt:"))
				}
			},
			RemoveAuthor: func(key string) {
				if a.YouTubeBanned != nil {
					a.YouTubeBanned(video, key)
				}
			},
			Clear:  func() {},
			Status: func(string, string) {},
			Meta:   func(string) {},
		})
	if err != nil {
		return
	}
	w.reader = ad
	ad.Start()
}
