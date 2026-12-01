package rex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeRexLabels(t *testing.T, inspect string) (*Client, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	t.Setenv("FAKE_REX_LOG", logPath)

	script := `#!/bin/sh
log="$FAKE_REX_LOG"
case "$*" in
  "block inspect block:self --json") printf '%s\n' '` + inspect + `' ;;
  "session rename session:self RexWS") printf 'session:%s\n' "$*" >> "$log" ;;
  "window rename window:self RexWS -s session:self") printf 'window:%s\n' "$*" >> "$log" ;;
  *) printf 'unexpected: %s\n' "$*" >&2; exit 1 ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return New(bin), logPath
}

func TestInspectBlock(t *testing.T) {
	client, _ := fakeRexLabels(t, `{"session_id":"session:self","block":{"window_id":"window:self"}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	location, err := client.InspectBlock(ctx, "block:self")
	if err != nil {
		t.Fatalf("InspectBlock: %v", err)
	}
	if location.SessionID != "session:self" || location.WindowID != "window:self" {
		t.Errorf("location = %#v", location)
	}
}

func TestInspectBlockRequiresSessionAndWindow(t *testing.T) {
	client, _ := fakeRexLabels(t, `{"session_id":"","block":{"window_id":"window:self"}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := client.InspectBlock(ctx, "block:self")
	if err == nil || !strings.Contains(err.Error(), "no session or window") {
		t.Fatalf("err = %v, want an incomplete-location error", err)
	}
}

func TestRenameSessionAndWindow(t *testing.T) {
	client, logPath := fakeRexLabels(t, `{"session_id":"session:self","block":{"window_id":"window:self"}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.RenameSession(ctx, "session:self", "RexWS"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	if err := client.RenameWindow(ctx, "window:self", "session:self", "RexWS"); err != nil {
		t.Fatalf("RenameWindow: %v", err)
	}

	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read calls: %v", err)
	}
	if !strings.Contains(string(calls), "session:session rename session:self RexWS") {
		t.Errorf("session rename call = %q", calls)
	}
	if !strings.Contains(string(calls), "window:window rename window:self RexWS -s session:self") {
		t.Errorf("window rename call = %q", calls)
	}
}
