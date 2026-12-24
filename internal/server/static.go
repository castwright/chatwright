// Package server is Chatwright's HTTP server. For now it serves the
// carried-over pages; the SSE feed, config and APIs land with #4.
package server

import (
	"context"
	"errors"
	"github.com/castwright/chatwright/internal/emotes"
	"github.com/castwright/chatwright/internal/info"
	"github.com/castwright/chatwright/internal/targets"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

// routes is the source's static route table (multichat server.js at 29a9d2c).
// Paths match exactly: no trailing-slash variants, no direct file names.
var routes = map[string]string{
	"/":                      "panel.html",
	"/dock":                  "dock.html",
	"/setup":                 "setup.html",
	"/info":                  "info.html",
	"/overlay":               "overlay.html",
	"/overlay.css":           "overlay.css",
	"/info-logic.js":         "info-logic.js",
	"/dock-logic.js":         "dock-logic.js",
	"/viewer-bar.js":         "viewer-bar.js",
	"/overlay-options.js":    "overlay-options.js",
	"/event-lines.js":        "event-lines.js",        // not in multichat: event classes and ?events=
	"/setup-logic.js":        "setup-logic.js",        // not in multichat: /setup's permission wording
	"/theme-link.js":         "theme-link.js",         // not in multichat: themes (#171)
	"/theme-editor":          "theme-editor.html",     // not in multichat: the theme editor (#172)
	"/theme-editor-logic.js": "theme-editor-logic.js", // not in multichat: the theme editor (#172)
	"/theme-preview.js":      "theme-preview.js",      // not in multichat: the editor's preview (#172)
	"/font-faces.js":         "font-faces.js",         // not in multichat: the fonts folder as @font-face
	"/actions-logic.js":      "actions-logic.js",      // not in multichat: channel actions in the dock (#109)
	"/favicon.svg":           "favicon.svg",
}

// mimeTypes matches the source's MIME table. The font types are for the
// user's fonts/ folder, served with #4.
var mimeTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
	".woff":  "font/woff",
	".woff2": "font/woff2",
}

func contentType(name string) string {
	if t, ok := mimeTypes[path.Ext(name)]; ok {
		return t
	}
	return "application/octet-stream"
}

// Options are what the server serves from.
type Options struct {
	Pages  fs.FS        // public/, usually embedded
	Events http.Handler // GET /events (the SSE hub); nil → 404
	State  func() State // GET /api/state; nil → 404
	// Emotes is GET /api/emotes: the Twitch channels in the sources and their
	// own emotes; nil → 404. Anyone who can read the feed can read it.
	Emotes   func(context.Context) []emotes.Channel
	FontsDir string // the user's fonts/ folder; "" → no fonts
	// OverlayCSS is the user's own overlay.css in the app folder. When the
	// file is there, GET /overlay.css serves it instead of the built-in copy
	// (#173: in multichat the file sat on disk and was meant to be edited).
	// "" or a missing file → the built-in copy.
	OverlayCSS string
	// ThemesDir is the user's themes/ folder (themes/overlay, themes/dock);
	// "" → only the built-in presets (#171).
	ThemesDir string
	Themes    Themes            // the saved theme per page; nil → /api/themes 404s and every page has the built-in look
	Log       func(string, any) // error.log; nil → ignored

	Port  int     // the port actually bound; Host and Origin must name it
	Token string  // the per-process session token
	Peer  *string // test seam for the gate: the peer address
	Panel Panel   // the panel's buttons; nil → their routes 404

	TwitchEvents TwitchEvents // the panel's Twitch events card; nil → 404
	Ignore       Ignore       // the panel's Ignored chatters card; nil → 404

	// Sending. With none of it set, every platform reads as not in this build.
	Disabled  func() string                        // why sending is off in this copy, or ""
	Targets   func() map[string]targets.Target     // where replies go; nil → nowhere
	SetTarget func(platform, sourceID string) bool // a pick from the dock
	Senders   map[string]Sender                    // by platform
	Notices   func() []string                      // for /setup: what the owner should see (never secrets)

	// Channel actions (#109). With Actions nil every platform reads as off.
	Actions    ActionSettings                                      // the per-platform opt-in
	Moderators map[string]Moderator                                // by platform; none → "unsupported"
	Refs       ActionRefs                                          // a message's platform IDs
	Source     func(id string) (platform, channel string, ok bool) // a source in the list
	// SourceVideo is the broadcast a YouTube source is on and the channel ID
	// it's on; "" for what isn't known.
	SourceVideo func(id string) (video, owner string)

	// Stream info presets, kept in config.json: the raw value as found, and
	// a cleaned list to save.
	GetPresets func() any
	SetPresets func([]info.Preset)
}

// Server answers HTTP requests.
type Server struct {
	opts Options
}

// New returns a server.
func New(opts Options) *Server {
	if opts.Log == nil {
		opts.Log = func(string, any) {}
	}
	return &Server{opts: opts}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rw := &recorder{ResponseWriter: w}
	defer s.recover(rw)
	if r.Method == http.MethodGet && r.URL.Path == "/api/dock/session" {
		s.session(rw, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/send" {
		s.send(rw, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/api/dock/target" {
		s.dockTarget(rw, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/setup/state" {
		s.setupState(rw, r)
		return
	}
	if m := setupPath.FindStringSubmatch(r.URL.Path); m != nil && r.Method == http.MethodPost {
		s.setupAction(rw, r, m[1], m[2])
		return
	}
	if s.actRoutes(rw, r) {
		return
	}
	if s.info(rw, r) {
		return
	}
	if s.twitchEvents(rw, r) {
		return
	}
	if s.themeRoutes(rw, r) {
		return
	}
	if s.ignore(rw, r) {
		return
	}
	// a sign-in redirect is claimed before the panel gets /
	if s.callback(rw, r) {
		return
	}
	if r.Method == http.MethodGet && s.get(rw, r) {
		return
	}
	if s.opts.Panel != nil && s.panel(rw, r) {
		return
	}
	notFound(rw)
}

// get answers the GET routes; false means none matched.
func (s *Server) get(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/favicon.ico":
		w.WriteHeader(http.StatusNoContent)
	case p == "/healthz":
		// Castwright's health check (#111), and anything else's: answering
		// at all is the news. Ungated, and it says nothing else.
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case p == "/events" && s.opts.Events != nil:
		s.opts.Events.ServeHTTP(w, r)
	case p == "/api/state" && s.opts.State != nil:
		writeJSON(w, http.StatusOK, s.opts.State())
	case p == "/api/emotes" && s.opts.Emotes != nil:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string][]emotes.Channel{"channels": s.opts.Emotes(r.Context())})
	case p == "/api/fonts":
		writeJSON(w, http.StatusOK, s.fontList())
	case strings.HasPrefix(p, "/fonts/"):
		s.serveFont(w, r)
	case p == "/overlay.css" && s.serveUserCSS(w):
	default:
		name, ok := routes[p]
		if !ok {
			return false
		}
		s.serveFile(w, name)
	}
	return true
}

func (s *Server) serveFile(w http.ResponseWriter, name string) {
	data, err := fs.ReadFile(s.opts.Pages, name)
	if err != nil {
		notFound(w)
		return
	}
	w.Header().Set("Content-Type", contentType(name))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
}

// serveUserCSS serves the user's overlay.css; false means there isn't one
// and the built-in copy should go out instead. Read on every request, so a
// Refresh in OBS picks up an edit without a restart.
func (s *Server) serveUserCSS(w http.ResponseWriter) bool {
	if s.opts.OverlayCSS == "" {
		return false
	}
	data, err := os.ReadFile(s.opts.OverlayCSS)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.opts.Log("overlay.css", err)
		}
		return false
	}
	w.Header().Set("Content-Type", contentType("overlay.css"))
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(data)
	return true
}

func notFound(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte("not found"))
}
