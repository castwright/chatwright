//go:build !nocastwright

package main

import (
	"context"
	"fmt"
	"io"

	"github.com/castwright/duplexchat/internal/castwright"
	"github.com/castwright/duplexchat/internal/hub"
	"github.com/castwright/duplexchat/internal/server"
	"github.com/castwright/duplexchat/internal/ytfeed"
)

// castwrightBuilt says whether this build has Castwright plugin mode (#111).
const castwrightBuilt = true

// castwrightFlags are the command line's say.
type castwrightFlags = castwright.Flags

// castwrightRun is what main hands the adapter.
type castwrightRun struct {
	flags          castwrightFlags
	getenv         func(string) string
	port           int
	feed           *hub.Hub
	sourcePlatform func(id string) string
	server         *server.Server // the dock's send and reply target (#113)
	clear          func(platform string)
	wantCounts     func() // fresh viewer counts, now
	log            func(string, any)
	stdout, stderr io.Writer
	stop           func()       // ends the run, as a signal does
	youtubeFeed    *ytfeed.Feed // the engine's YouTube chat, ahead of the chat page (castwright#529)
}

// startCastwright starts the adapter if the engine started this copy or
// --castwright asks for it. managed says whether the engine owns the
// process, so a stop has to be quick; counting, whether the engine wants
// viewer counts from it (#112).
func startCastwright(ctx context.Context, r castwrightRun) (managed bool, counting func() bool) {
	off := func() bool { return false }
	s, err := castwright.Resolve(r.getenv, r.flags)
	if err != nil {
		fmt.Fprintln(r.stderr, "Castwright mode is off:", err)
		r.log("castwright", err)
		return false, off
	}
	if s.Mode == castwright.Off {
		return false, off
	}
	a := castwright.Start(ctx, castwright.Options{
		Settings:       s,
		Version:        castwright.PluginVersion(version),
		BaseURL:        fmt.Sprintf("http://127.0.0.1:%d", r.port),
		Feed:           r.feed,
		SourcePlatform: r.sourcePlatform,
		Controls:       controls{r.server, r.clear},
		Log:            r.log,
		Say:            func(line string) { fmt.Fprintln(r.stdout, "  "+line) },
		Shutdown:       r.stop,
		WantCounts:     r.wantCounts,
		YouTubeFeed:    r.youtubeFeed,
	})
	return s.Mode == castwright.Managed, a.Counting
}

// controls are the dock's controls, for Castwright's actions.
type controls struct {
	*server.Server
	clear func(platform string)
}

func (c controls) Clear(platform string) { c.clear(platform) }
