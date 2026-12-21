package main

// Castwright plugin mode (#111) from the outside: the real binary against a
// fake engine. Castwright's own conformance fake runs in CI as well; see
// TestCastwrightConformance.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/castwright/castwrighttest"
)

const pluginToken = "cw-test-token-never-printed-5f1d2c3b"

// startArgs is startIn with command-line arguments.
func startArgs(t *testing.T, dir string, args []string, env ...string) *instance {
	t.Helper()
	a := &instance{dir: dir, out: &syncBuf{}}
	a.cmd = exec.Command(binary, args...)
	a.cmd.Env = append(append(append(os.Environ(), offline...), "CHATWRIGHT_DIR="+dir), env...)
	a.cmd.Stdout, a.cmd.Stderr = a.out, a.out
	if err := a.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.cmd.Process.Kill(); a.cmd.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m := dockLine.FindStringSubmatch(a.out.String()); m != nil {
			fmt.Sscan(m[1], &a.port)
			return a
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no banner in 10 s:\n%s", a.out.String())
	return nil
}

func writeConfig(t *testing.T, dir string, cfg map[string]any) {
	t.Helper()
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// The engine starts Chatwright: it says hello with the port it really got,
// answers the health check, publishes the panel's test messages, and exits
// within 2 s of plugin.shutdown. The token is never printed.
func TestCastwrightManagedFromTheBinary(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	engine := castwrighttest.New(pluginToken, []string{"chat:publish", "actions:provide", "sources:provide", "docks:provide"}, []string{"chat.twitch", "chat.youtube"})
	defer engine.Close()
	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t), "sources": []any{}})
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(pluginToken), 0o600)
	a := startArgs(t, dir, []string{"--castwright"},
		"CASTWRIGHT_API="+engine.URL, "CASTWRIGHT_PLUGIN_TOKEN_FILE="+tokenFile, "CASTWRIGHT_PLUGIN_API=1", "CASTWRIGHT_PLUGIN_ID=chatwright")
	conn, ok := engine.WaitConnected(10 * time.Second)
	if !ok {
		t.Fatalf("no hello:\n%s", a.out.String())
	}
	hello := engine.Calls()[0]
	var p struct {
		ID, Version, API string
		BaseURL          string `json:"base_url"`
	}
	json.Unmarshal(hello.Params, &p)
	if p.ID != "chatwright" || p.Version != "0.0.0-dev" || p.API != "1" || p.BaseURL != fmt.Sprintf("http://127.0.0.1:%d", a.port) {
		t.Errorf("hello = %s", hello.Params)
	}
	if code, _, body := a.get(t, "/healthz", ""); code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Errorf("/healthz = %d %s", code, body)
	}

	good := map[string]string{"origin": fmt.Sprintf("http://127.0.0.1:%d", a.port), "x-dock-token": a.token(t)}
	var published []string
	for try := 0; try < 20 && len(published) < 5; try++ {
		if code, body := a.do(t, "POST", "/api/test", good, ""); code != 200 {
			t.Fatalf("test button: %d %s", code, body)
		}
		for {
			c, ok := engine.NextCall("chat.publish", 300*time.Millisecond)
			if !ok {
				break
			}
			published = append(published, string(c.Params))
		}
	}
	if len(published) < 5 {
		t.Fatalf("published %d messages:\n%s", len(published), strings.Join(published, "\n"))
	}
	for _, kind := range []string{`"kind":"chat"`, `"kind":"highlight"`, `"kind":"system"`} {
		if !strings.Contains(strings.Join(published, "\n"), kind) {
			t.Errorf("no %s among:\n%s", kind, strings.Join(published, "\n"))
		}
	}

	// Actions (#113) reach the dock's own handlers: the target as the dock
	// shows it, a send refused the way the dock refuses it, a clear.
	// NextCall drops calls of other methods, so read every call here and keep
	// the chat.publish ones: the clear's frame can arrive before its answer
	// (#192).
	var stream []string
	call := func(id, action string, params any) string {
		t.Helper()
		conn.Event("plugin.action", map[string]any{"call_id": id, "action": action, "params": params, "timeout_ms": 5000})
		for {
			c, ok := engine.NextCall("", 5*time.Second)
			if !ok {
				t.Fatalf("no answer to %s", action)
			}
			switch {
			case c.Method == "chat.publish":
				stream = append(stream, string(c.Params))
			case c.Method == "plugin.action.result" && strings.Contains(string(c.Params), `"call_id":"`+id+`"`):
				return string(c.Params)
			}
		}
	}
	if got := call("c-1", "chat.target.get", map[string]any{}); !strings.Contains(got, `"twitch":{"signed_in":false`) || !strings.Contains(got, `"choices":[]`) {
		t.Errorf("chat.target.get: %s", got)
	}
	if got := call("c-2", "chat.send", map[string]any{"platform": "twitch", "text": "hi"}); !strings.Contains(got, `"error":{"code":409`) || !strings.Contains(got, "not_signed_in") {
		t.Errorf("chat.send while signed out: %s", got)
	}
	if got := call("c-3", "chat.clear", map[string]any{}); got != `{"call_id":"c-3","result":{"cleared":"both"}}` {
		t.Errorf("chat.clear: %s", got)
	}
	// A test-button message can still be queued ahead of the clear: skip
	// other frames, and give a slow runner a generous deadline.
	const clearFrame = `{"event":"chat.clear","data":{}}`
	for deadline := time.Now().Add(10 * time.Second); !slices.Contains(stream, clearFrame); {
		c, ok := engine.NextCall("chat.publish", time.Until(deadline))
		if !ok {
			t.Errorf("the clear didn't reach the chat stream; saw instead:\n%s", strings.Join(stream, "\n"))
			break
		}
		stream = append(stream, string(c.Params))
	}

	exited := make(chan error, 1)
	go func() { exited <- a.cmd.Wait() }()
	start := time.Now()
	conn.Event("plugin.shutdown", map[string]any{"reason": "engine-exit", "grace_ms": 2000})
	select {
	case err := <-exited:
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("exited after %v", d)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			t.Errorf("exit status %d", ee.ExitCode())
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("still running 2 s after plugin.shutdown:\n%s", a.out.String())
	}
	if strings.Contains(a.out.String(), pluginToken) {
		t.Error("the token was printed")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "error.log")); strings.Contains(string(b), pluginToken) {
		t.Error("the token is in error.log")
	}
}

// Off by default: nothing about Castwright on a normal start. --castwright
// without a token file says why it's off, and Chatwright runs anyway.
func TestCastwrightOffAndMisconfigured(t *testing.T) {
	a := start(t, map[string]any{"port": freePort(t), "sources": []any{}})
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(a.out.String(), "Castwright") {
		t.Errorf("a normal start mentions Castwright:\n%s", a.out.String())
	}

	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t), "sources": []any{}})
	b := startArgs(t, dir, []string{"--castwright"})
	if !strings.Contains(b.out.String(), "Castwright mode is off:") {
		t.Errorf("no reason given:\n%s", b.out.String())
	}
	if code, _, _ := b.get(t, "/overlay", ""); code != 200 {
		t.Errorf("/overlay = %d", code)
	}
}

// Castwright's own conformance suite (castwright-plugin-fake, castwright#240)
// against this build, as the engine would start it. CI builds the fake and
// sets CASTWRIGHT_PLUGIN_FAKE to it; without it this is skipped.
func TestCastwrightConformance(t *testing.T) {
	fake := os.Getenv("CASTWRIGHT_PLUGIN_FAKE")
	if fake == "" {
		t.Skip("CASTWRIGHT_PLUGIN_FAKE isn't set")
	}
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	// The plugin's folder, named for its id, as a release archive unpacks.
	plugin := filepath.Join(t.TempDir(), "chatwright")
	if err := os.CopyFS(plugin, os.DirFS("castwright")); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(plugin, filepath.Base(binary))
	if b, err := os.ReadFile(binary); err != nil || os.WriteFile(exe, b, 0o755) != nil {
		t.Fatal("copying the binary:", err)
	}
	port := freePort(t)
	writeConfig(t, plugin, map[string]any{"port": port, "sources": []any{}})

	cmd := exec.Command(fake, plugin, "--observe", "6", "--expect", "chat.publish=5")
	// The plugin's config and the offline endpoints reach it through the
	// fake, which passes on everything but CASTWRIGHT_*.
	cmd.Env = append(append(os.Environ(), offline...), "CHATWRIGHT_DIR="+plugin)
	out := &syncBuf{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Press the panel's test button while the fake watches, so there's chat
	// to publish.
	go func() {
		a := &instance{port: port}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			time.Sleep(300 * time.Millisecond)
			tok, ok := tryToken(port)
			if !ok {
				continue
			}
			good := map[string]string{"origin": fmt.Sprintf("http://127.0.0.1:%d", port), "x-dock-token": tok}
			if code, _ := a.tryDo("POST", "/api/test", good); code == 200 {
				return
			}
		}
	}()
	err := cmd.Wait()
	t.Logf("castwright-plugin-fake:\n%s", out.String())
	if err != nil {
		t.Fatalf("conformance failed: %v", err)
	}
}

// tryToken is the dock's session token, without failing a test from a
// goroutine.
func tryToken(port int) (string, bool) {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/dock/session", port))
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	var s struct{ Token string }
	json.NewDecoder(resp.Body).Decode(&s)
	return s.Token, s.Token != ""
}

// tryDo is do without a *testing.T.
func (a *instance) tryDo(method, path string, headers map[string]string) (int, error) {
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", a.port, path), nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}
