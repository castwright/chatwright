// Package hub is the server-sent events feed every page listens to: chat
// messages, deletions, source status and viewer counts, plus the last 100
// messages for pages that connect late (multichat server.js at 29a9d2c: the
// SSE hub, pushHistory and makeHandlers' history edits).
//
// One goroutine owns all state. Methods hand it work and wait for it to be
// done, and it never blocks: a client that can't keep up is dropped rather
// than slowing the feed for everyone else.
package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// HistoryCap is how many messages a newly connected page receives.
const HistoryCap = 100

// Count is one platform's viewer count as the pages expect it.
type Count struct {
	State string   `json:"state"`
	Count *float64 `json:"count"`
	Note  string   `json:"note"`
}

// ViewerCounts is the viewers payload, Twitch first.
type ViewerCounts struct {
	Twitch  Count `json:"twitch"`
	YouTube Count `json:"youtube"`
}

// NoViewers is what pages get while nothing is being counted.
var NoViewers = ViewerCounts{Twitch: Count{State: "none"}, YouTube: Count{State: "none"}}

// Msg is a chat message ready to send: its encoded JSON, plus the fields the
// history is edited by. AuthorKey is nil when the message has no author key.
// Ref is nil when the reader didn't give one.
type Msg struct {
	ID        string
	Source    string
	AuthorKey *string
	JSON      []byte
	Ref       *Ref // for channel actions (#109); never encoded, never sent
}

// Ref is what channel actions need about a message that its JSON doesn't
// carry: the platform's own IDs. It stays on the server.
type Ref struct {
	UserID   string // Twitch: the user-id tag. YouTube: the author's channel ID
	NativeID string // the platform's message ID, without the "tw:" / "yt:" prefix
	RoomID   string // Twitch: the channel the line was read in (room-id), the one a delete goes to
	DataAPI  bool   // YouTube: NativeID is a Data API ID (the engine's feed), not an InnerTube one
}

// Options are the hub's settings; zero values mean multichat's.
type Options struct {
	Heartbeat     time.Duration // 25 s
	Buffer        int           // frames queued per client before it's dropped; 256
	OnFirstClient func()        // run (in its own goroutine) when the first page connects
}

type client struct {
	out    chan []byte
	gone   chan struct{}
	events bool // asked for typed events: /events?events=1
}

// listener is a Listen subscriber: it gets each frame's JSON, without the
// SSE framing, the history or the heartbeats.
type listener struct {
	out  chan []byte
	gone chan struct{}
}

// Hub is the feed. Create it with New and start it with Run.
type Hub struct {
	opts    Options
	cmds    chan func()
	done    chan struct{} // closed when Run returns
	history []Msg
	sources any
	viewers any
	raid    any // a raid counting down (#109), or nil
	clients map[*client]struct{}
	n       atomic.Int32

	listeners map[*listener]struct{}
}

// New returns a hub with no history, no sources and no viewer counts.
func New(opts Options) *Hub {
	if opts.Heartbeat <= 0 {
		opts.Heartbeat = 25 * time.Second
	}
	if opts.Buffer <= 0 {
		opts.Buffer = 256
	}
	return &Hub{
		opts:    opts,
		cmds:    make(chan func()),
		done:    make(chan struct{}),
		sources: []any{},
		viewers: NoViewers,
		clients: map[*client]struct{}{},

		listeners: map[*listener]struct{}{},
	}
}

// Run owns the hub's state until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	tick := time.NewTicker(h.opts.Heartbeat)
	defer tick.Stop()
	defer close(h.done)
	for {
		select {
		case <-ctx.Done():
			for c := range h.clients {
				h.drop(c)
			}
			for l := range h.listeners {
				h.unlisten(l)
			}
			return
		case f := <-h.cmds:
			f()
		case <-tick.C:
			h.sendClients([]byte(":hb\n\n"))
		}
	}
}

// do runs f on the hub's goroutine and waits for it. Once Run has
// returned, f doesn't run and do returns at once.
func (h *Hub) do(f func()) {
	done := make(chan struct{})
	select {
	case h.cmds <- func() { f(); close(done) }:
	case <-h.done:
		return
	}
	<-done
}

// frame is v as JSON, the payload of one SSE frame.
func frame(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // only for values that can't be JSON, which is a bug
	}
	buf.Truncate(buf.Len() - 1) // Encode's newline
	return buf.Bytes()
}

// sse wraps a frame's JSON as a "data:" line.
func sse(payload []byte) []byte {
	out := make([]byte, 0, len(payload)+8)
	out = append(out, "data: "...)
	out = append(out, payload...)
	return append(out, '\n', '\n')
}

// send queues a frame's JSON for every listener and, as SSE, for every
// client, dropping any whose queue is full.
func (h *Hub) send(payload []byte) {
	h.sendListeners(payload)
	h.sendClients(sse(payload))
}

// sendListeners queues a frame's JSON for every listener.
func (h *Hub) sendListeners(payload []byte) {
	for l := range h.listeners {
		select {
		case l.out <- payload:
		default:
			h.unlisten(l)
		}
	}
}

// sendClients queues raw SSE bytes for every client.
func (h *Hub) sendClients(f []byte) {
	for c := range h.clients {
		h.queue(c, f)
	}
}

// queue queues raw SSE bytes for one client, dropping it if it's full.
func (h *Hub) queue(c *client, f []byte) {
	select {
	case c.out <- f:
	default:
		h.drop(c)
	}
}

func (h *Hub) drop(c *client) {
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	h.n.Add(-1)
	close(c.gone)
}

func (h *Hub) keep(pred func(Msg) bool) {
	kept := h.history[:0]
	for _, m := range h.history {
		if pred(m) {
			kept = append(kept, m)
		}
	}
	for i := len(kept); i < len(h.history); i++ {
		h.history[i] = Msg{}
	}
	h.history = kept
}

// Publish adds a message to the history and sends it.
func (h *Hub) Publish(m Msg) {
	h.do(func() {
		h.history = append(h.history, m)
		if over := len(h.history) - HistoryCap; over > 0 {
			h.history = append([]Msg(nil), h.history[over:]...)
		}
		h.send(m.JSON)
	})
}

// Remove deletes one message by ID.
func (h *Hub) Remove(id string) {
	h.do(func() {
		h.keep(func(m Msg) bool { return m.ID != id })
		h.send(frame(struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}{"remove", id}))
	})
}

// RemoveAuthor deletes one author's messages from one source.
func (h *Hub) RemoveAuthor(source, key string) {
	h.do(func() {
		h.keep(func(m Msg) bool { return !(m.Source == source && m.AuthorKey != nil && *m.AuthorKey == key) })
		h.send(frame(struct {
			Type   string `json:"type"`
			Source string `json:"source"`
			Key    string `json:"key"`
		}{"removeAuthor", source, key}))
	})
}

// ClearSource deletes everything from one source.
func (h *Hub) ClearSource(source string) {
	h.do(func() {
		h.keep(func(m Msg) bool { return m.Source != source })
		h.send(frame(struct {
			Type   string `json:"type"`
			Source string `json:"source"`
		}{"clear", source}))
	})
}

// ClearAll deletes everything (the panel's clear button).
func (h *Hub) ClearAll() {
	h.do(func() {
		h.history = nil
		h.send(frame(struct {
			Type string `json:"type"`
		}{"clear"}))
	})
}

// Status sends the source list and keeps it for pages that connect later.
func (h *Hub) Status(sources any) {
	h.do(func() {
		h.sources = sources
		h.send(frame(struct {
			Type    string `json:"type"`
			Sources any    `json:"sources"`
		}{"status", sources}))
	})
}

// Viewers sends viewer counts and keeps them for pages that connect later.
func (h *Hub) Viewers(v any) {
	h.do(func() {
		h.viewers = v
		h.send(frame(struct {
			Type    string `json:"type"`
			Viewers any    `json:"viewers"`
		}{"viewers", v}))
	})
}

// Theme tells the pages that kind's saved theme is now name (#171). It goes
// to pages only and isn't kept: a page that connects later loads the saved
// theme with its first request.
func (h *Hub) Theme(kind, name string) {
	h.do(func() {
		h.sendClients(sse(frame(struct {
			Type string `json:"type"`
			Kind string `json:"kind"`
			Name string `json:"name"`
		}{"theme", kind, name})))
	})
}

// Raid tells the pages a raid is counting down (r), or isn't any more
// (nil), and keeps it for pages that connect later: the overlay and the dock
// show the countdown. It goes to pages only; the Castwright adapter has no
// such frame. With no raid, hello is what it always was.
func (h *Hub) Raid(r any) {
	h.do(func() {
		h.raid = r
		h.sendClients(sse(frame(struct {
			Type string `json:"type"`
			Raid any    `json:"raid"`
		}{"raid", r})))
	})
}

// Notify sends v to listeners only: never kept, never on a page. It's how
// a reader's typed events reach the Castwright adapter without changing
// what the overlay gets.
func (h *Hub) Notify(v any) {
	h.do(func() { h.sendListeners(frame(v)) })
}

// Event sends v to the clients that asked for typed events with
// /events?events=1 (#237), and to nobody else: the pages don't ask, and the
// Castwright adapter hears from Notify and the chat lines. It's never kept,
// so a client that reconnects isn't told about the same raid twice.
func (h *Hub) Event(v any) {
	h.do(func() {
		var f []byte
		for c := range h.clients {
			if !c.events {
				continue
			}
			if f == nil {
				f = sse(frame(v))
			}
			h.queue(c, f)
		}
	})
}

// History returns a copy of the current history (for tests and /api/state).
func (h *Hub) History() []Msg {
	var out []Msg
	h.do(func() { out = append(out, h.history...) })
	return out
}

// Sources returns the last source list sent.
func (h *Hub) Sources() any {
	var out any
	h.do(func() { out = h.sources })
	return out
}

// CurrentViewers returns the last viewer counts sent.
func (h *Hub) CurrentViewers() any {
	var out any
	h.do(func() { out = h.viewers })
	return out
}

func (h *Hub) unlisten(l *listener) {
	if _, ok := h.listeners[l]; !ok {
		return
	}
	delete(h.listeners, l)
	close(l.gone)
}

// Listen subscribes to the feed from inside the program: every frame a page
// would get after its hello (messages, removals, clears, status, viewer
// counts), as JSON, in order. A listener isn't a page: it isn't counted in
// Clients, gets no history and no heartbeats. Like a page, one that falls
// buffer frames behind is dropped rather than slowing the feed: gone is
// closed then, and it may Listen again. stop ends it.
func (h *Hub) Listen(buffer int) (frames <-chan []byte, gone <-chan struct{}, stop func()) {
	if buffer <= 0 {
		buffer = h.opts.Buffer
	}
	l := &listener{out: make(chan []byte, buffer), gone: make(chan struct{})}
	added := false
	h.do(func() { h.listeners[l] = struct{}{}; added = true })
	if !added { // the hub has stopped
		close(l.gone)
	}
	var once sync.Once
	return l.out, l.gone, func() {
		once.Do(func() {
			select {
			case <-l.gone:
			default:
				h.do(func() { h.unlisten(l) })
			}
		})
	}
}

// Clients is how many pages are connected.
func (h *Hub) Clients() int { return int(h.n.Load()) }

func (h *Hub) hello() []byte {
	hist := make([]json.RawMessage, len(h.history))
	for i, m := range h.history {
		hist[i] = m.JSON
	}
	return sse(frame(struct {
		Type    string            `json:"type"`
		History []json.RawMessage `json:"history"`
		Sources any               `json:"sources"`
		Viewers any               `json:"viewers"`
		Raid    any               `json:"raid,omitempty"`
	}{"hello", hist, h.sources, h.viewers, h.raid}))
}

// ServeHTTP is GET /events. With ?events=1 the client gets typed events too
// (Event).
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	c := &client{out: make(chan []byte, h.opts.Buffer), gone: make(chan struct{}), events: r.URL.Query().Get("events") == "1"}
	var hello []byte
	h.do(func() {
		hello = h.hello()
		h.clients[c] = struct{}{}
		if h.n.Add(1) == 1 && h.opts.OnFirstClient != nil {
			go h.opts.OnFirstClient()
		}
	})
	defer func() {
		select {
		case <-c.gone:
		default:
			h.do(func() { h.drop(c) })
		}
	}()

	write := func(b []byte) bool {
		if _, err := w.Write(b); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}
	if !write([]byte(":ok\n\n")) || !write(hello) {
		return
	}
	for {
		select {
		case f := <-c.out:
			if !write(f) {
				return
			}
		case <-c.gone:
			return
		case <-r.Context().Done():
			return
		}
	}
}
