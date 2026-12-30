package viewers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestKeysComeFromTheWatchPageOncePerVideo(t *testing.T) {
	var hits atomic.Int32
	page := `<script>ytcfg.set({"INNERTUBE_API_KEY":"FAKE_KEY_U","INNERTUBE_CONTEXT_CLIENT_VERSION":"2.20261229.01.00"})</script>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/watch" || r.Header.Get("Cookie") != "SOCS=CAI" {
			w.WriteHeader(404)
			return
		}
		switch r.URL.Query().Get("v") {
		case "UNLISTED01":
			w.Write([]byte(page))
		case "NOKEY0000":
			w.Write([]byte(`<html>no config</html>`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	k := &Keys{Origin: srv.URL}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if key, cv := k.For(ctx, "UNLISTED01"); key != "FAKE_KEY_U" || cv != "2.20261229.01.00" {
			t.Fatalf("got %q %q", key, cv)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d fetches for one video, want 1", n)
	}
	// No key on the page: nothing kept, so each poll asks again.
	for i := 0; i < 2; i++ {
		if key, _ := k.For(ctx, "NOKEY0000"); key != "" {
			t.Fatalf("key %q from a page without one", key)
		}
	}
	if n := hits.Load(); n != 3 {
		t.Errorf("%d fetches, want 3", n)
	}
	// A refusal is no key, not an error.
	if key, cv := k.For(ctx, "GONE00000"); key != "" || cv != "" {
		t.Errorf("404 gave %q %q", key, cv)
	}
}

func TestPageInnerTubeFallsBackToAnyClientVersion(t *testing.T) {
	key, cv := PageInnerTube(`{"INNERTUBE_API_KEY": "K", "client":{"clientVersion":"2.20260101.00.00"}}`)
	if key != "K" || cv != "2.20260101.00.00" {
		t.Errorf("%q %q", key, cv)
	}
}
