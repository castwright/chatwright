package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/castwright/chatwright/internal/app"
)

// TwitchEvents is the panel's Twitch events card (Chatwright only; multichat
// has no such route, so /api/state stays as it was).
type TwitchEvents interface {
	TwitchEvents() app.TwitchEventsState
	SetTwitchEvents(on bool) app.TwitchEventsState
	SetTwitchEventKinds(kinds []string) app.TwitchEventsState
}

const twitchEventsPath = "/api/twitch-events"

// maxEventKinds caps a kinds list: far more than there are kinds.
const maxEventKinds = 64

// twitchEvents answers GET (anyone who can read /api/state) and POST
// {"on": bool} or {"kinds": ["follow", …]} (gated like the panel's other
// buttons). False means the path isn't this route.
func (s *Server) twitchEvents(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != twitchEventsPath || s.opts.TwitchEvents == nil {
		return false
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.opts.TwitchEvents.TwitchEvents())
	case http.MethodPost:
		if !s.guard(w, r, "") {
			return true
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeJSON(w, http.StatusBadRequest, errBody{"body too large"})
				return true
			}
			panic(err)
		}
		var body struct {
			On    *bool     `json:"on"`
			Kinds *[]string `json:"kinds"`
		}
		switch {
		case json.Unmarshal(raw, &body) != nil || (body.On == nil) == (body.Kinds == nil) || (body.Kinds != nil && len(*body.Kinds) > maxEventKinds):
			writeJSON(w, http.StatusBadRequest, errBody{`want {"on": true}, {"on": false} or {"kinds": ["follow", …]}`})
		case body.Kinds != nil:
			writeJSON(w, http.StatusOK, s.opts.TwitchEvents.SetTwitchEventKinds(*body.Kinds))
		default:
			writeJSON(w, http.StatusOK, s.opts.TwitchEvents.SetTwitchEvents(*body.On))
		}
	default:
		return false
	}
	return true
}
