package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/castwright/chatwright/internal/app"
)

// Ignore is the panel's Ignored chatters card (Chatwright only; multichat
// has no such route).
type Ignore interface {
	Ignore() app.IgnoreList
	SetIgnore(app.IgnoreList) app.IgnoreList
}

const ignorePath = "/api/ignore"

// maxIgnored caps each platform's list: far more than a panel would hold.
const maxIgnored = 500

// ignore answers GET (anyone who can read /api/state) and POST
// {"twitch": [...], "youtube": [...]} (gated like the panel's other
// buttons), which replaces both lists. False means the path isn't this route.
func (s *Server) ignore(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != ignorePath || s.opts.Ignore == nil {
		return false
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.opts.Ignore.Ignore())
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
			Twitch  *[]string `json:"twitch"`
			YouTube *[]string `json:"youtube"`
		}
		if json.Unmarshal(raw, &body) != nil || body.Twitch == nil || body.YouTube == nil ||
			len(*body.Twitch) > maxIgnored || len(*body.YouTube) > maxIgnored {
			writeJSON(w, http.StatusBadRequest, errBody{`want {"twitch": ["login", …], "youtube": ["UC…", …]}`})
			return true
		}
		writeJSON(w, http.StatusOK, s.opts.Ignore.SetIgnore(app.IgnoreList{Twitch: *body.Twitch, YouTube: *body.YouTube}))
	default:
		return false
	}
	return true
}
