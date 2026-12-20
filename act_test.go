package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Channel actions from the binary (#109): off by default, switched on per
// platform through /api/act/settings and saved to config.json, and with no
// platform behind them yet an action answers "unsupported".
func TestChannelActionsFromTheBinary(t *testing.T) {
	a := start(t, map[string]any{"port": freePort(t), "sources": []any{}})
	h := map[string]string{"origin": fmt.Sprintf("http://127.0.0.1:%d", a.port), "x-dock-token": a.token(t)}
	if code, body := a.do(t, "POST", "/api/act/twitch/raid", h, `{"to":"friend"}`); code != 403 || !strings.Contains(body, `"code":"actions_off"`) {
		t.Fatalf("off: %d %s", code, body)
	}
	if code, body := a.do(t, "POST", "/api/act/settings", h, `{"twitch":true}`); code != 200 || !strings.Contains(body, `"twitch":{"enabled":true`) {
		t.Fatalf("settings: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(a.dir, "config.json")); !strings.Contains(string(b), "\"actions\": {\n    \"twitch\": true\n  }") {
		t.Errorf("config.json:\n%s", b)
	}
	if code, body := a.do(t, "POST", "/api/act/twitch/raid", h, `{"to":"friend"}`); code != 200 || !strings.Contains(body, `"code":"unsupported"`) {
		t.Errorf("on: %d %s", code, body)
	}
	if code, body := a.do(t, "POST", "/api/act/twitch/delete", h, `{"message":"tw:nope"}`); code != 404 || !strings.Contains(body, `"code":"unknown_message"`) {
		t.Errorf("unknown message: %d %s", code, body)
	}
	if code, body := a.do(t, "GET", "/api/act/state", map[string]string{"x-dock-token": h["x-dock-token"]}, ""); code != 200 || !strings.Contains(body, `"youtube":{"enabled":false`) {
		t.Errorf("state: %d %s", code, body)
	}
}
