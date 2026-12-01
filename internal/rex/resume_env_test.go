package rex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// testResumeToken is a valid OSC 7577 token (22 characters).
const testResumeToken = "abcdefghijklmnopqrstuv"

// fakeRexEnv writes an executable shell script to stand in for the Rex binary.
func fakeRexEnv(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunStripsResumeToken(t *testing.T) {
	bin := fakeRexEnv(t, `printf '%s|%s' "${OSC7577_TOKEN-unset}" "${REXWS_TEST_KEEP-unset}"`)
	t.Setenv("OSC7577_TOKEN", testResumeToken)
	t.Setenv("REXWS_TEST_KEEP", "kept")

	out, err := New(bin).run(context.Background(), "session", "ls")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := string(out); got != "unset|kept" {
		t.Errorf("child environment = %q, want %q", got, "unset|kept")
	}
}

func TestStreamStripsResumeToken(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "env")
	bin := fakeRexEnv(t, `printf '%s|%s' "${OSC7577_TOKEN-unset}" "${REXWS_TEST_KEEP-unset}" > "$REXWS_TEST_MARKER"`)
	t.Setenv("OSC7577_TOKEN", testResumeToken)
	t.Setenv("REXWS_TEST_KEEP", "kept")
	t.Setenv("REXWS_TEST_MARKER", marker)

	if err := New(bin).Stream(context.Background(), "", func(Event) {}); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != "unset|kept" {
		t.Errorf("child environment = %q, want %q", got, "unset|kept")
	}
}
