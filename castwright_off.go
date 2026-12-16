//go:build nocastwright

package main

import (
	"context"
	"fmt"
	"io"

	"github.com/castwright/duplexchat/internal/hub"
	"github.com/castwright/duplexchat/internal/server"
	"github.com/castwright/duplexchat/internal/ytfeed"
)

// castwrightBuilt says whether this build has Castwright plugin mode (#111).
// This one was built with -tags nocastwright and leaves it out.
const castwrightBuilt = false

// castwrightFlags matches castwright.Flags, so the flags still parse.
type castwrightFlags struct {
	On        bool
	API       string
	TokenFile string
}

type castwrightRun struct {
	flags          castwrightFlags
	getenv         func(string) string
	port           int
	feed           *hub.Hub
	sourcePlatform func(id string) string
	server         *server.Server // the dock's send and reply target (#113)
	clear          func(platform string)
	wantCounts     func()
	log            func(string, any)
	stdout, stderr io.Writer
	stop           func()
	youtubeFeed    *ytfeed.Feed // never used: no engine, no feed
}

func startCastwright(_ context.Context, r castwrightRun) (managed bool, counting func() bool) {
	if r.flags.On || r.getenv("CASTWRIGHT_PLUGIN_TOKEN_FILE") != "" {
		fmt.Fprintln(r.stderr, "Castwright mode is off: this build of duplexchat leaves it out (nocastwright).")
	}
	return false, func() bool { return false }
}
