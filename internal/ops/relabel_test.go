package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danrabinowitz/rexws/internal/config"
	"github.com/danrabinowitz/rexws/internal/core"
)

func fakeRexRelabel(t *testing.T, sessionRenameExit int) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls.log")
	t.Setenv("FAKE_REX_LOG", logPath)
	script := fmt.Sprintf(`#!/bin/sh
log="$FAKE_REX_LOG"
case "$*" in
  "block inspect block:self --json") printf '{"session_id":"session:self","block":{"window_id":"window:self"}}\n' ;;
  "session rename "*) printf 'session:%%s\n' "$*" >> "$log"; exit %d ;;
  "window rename "*) printf 'window:%%s\n' "$*" >> "$log" ;;
  *) printf 'unexpected: %%s\n' "$*" >&2; exit 1 ;;
esac
`, sessionRenameExit)
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvRexBin, bin)
	return logPath
}

func readRelabelCalls(t *testing.T, logPath string) string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read calls: %v", err)
	}
	return string(data)
}

func relabelSessions(selfLabel, selfWindowLabel string) []core.Session {
	return []core.Session{{
		ID:      "session:self",
		Label:   selfLabel,
		Windows: []core.Window{{ID: "window:self", Label: selfWindowLabel}},
	}}
}

func TestRelabelDashboardWithoutBlockIsSilent(t *testing.T) {
	if err := RelabelDashboard(context.Background(), config.Default(), "", nil, nil); err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
}

func TestRelabelDashboardNamesDedicatedSession(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := relabelSessions("rexwd", "Window 61d746d7")

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	calls := readRelabelCalls(t, logPath)
	if !strings.Contains(calls, "session:session rename session:self RexWS") {
		t.Errorf("session was not renamed: %q", calls)
	}
	if !strings.Contains(calls, "window:window rename window:self RexWS -s session:self") {
		t.Errorf("window was not renamed: %q", calls)
	}
}

func TestRelabelDashboardLeavesWorkstreamSessionAlone(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := relabelSessions("repo/feat/auth", "Window abc123")
	workstreams := []core.Workstream{{SessionName: "repo/feat/auth"}}

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", workstreams, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("workstream session was relabeled: %q", calls)
	}
}

func TestRelabelDashboardProtectsRegisteredProjectNamespace(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	cfg := config.Default()
	cfg.Projects = []config.Project{{Name: "repo", Path: "/code/repo"}}
	sessions := relabelSessions("repo/oldbranch", "Window abc123")

	// The discovered row names a different branch (or is empty) because the
	// branch was renamed or discovery was partial. The project namespace must
	// still protect the repo session.
	workstreams := []core.Workstream{{SessionName: "repo/newbranch"}}
	err := RelabelDashboard(context.Background(), cfg, "block:self", workstreams, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("registered workstream namespace was relabeled: %q", calls)
	}

	err = RelabelDashboard(context.Background(), cfg, "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard with empty rows: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("registered workstream namespace was relabeled with no rows: %q", calls)
	}
}

func TestRelabelDashboardPreservesDefaultScratchLabel(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	cfg := config.Default()
	cfg.Scratch = &config.Scratch{Path: "/tmp/scratch"}
	sessions := relabelSessions(config.DefaultScratchLabel, "Window abc123")

	err := RelabelDashboard(context.Background(), cfg, "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("configured scratch session was relabeled: %q", calls)
	}
}

func TestRelabelDashboardPreservesCustomScratchLabel(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	cfg := config.Default()
	cfg.Scratch = &config.Scratch{Label: "notes", Path: "/tmp/notes"}
	sessions := relabelSessions("notes", "Window abc123")

	err := RelabelDashboard(context.Background(), cfg, "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("custom scratch session was relabeled: %q", calls)
	}
}

func TestRelabelDashboardRelabelsNonScratchUnregisteredSession(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	cfg := config.Default()
	cfg.Scratch = &config.Scratch{Label: "notes", Path: "/tmp/notes"}
	sessions := relabelSessions("elsewhere", "Window abc123")

	// Only the configured scratch label is protected; another unregistered
	// label keeps the documented fail-open behavior.
	err := RelabelDashboard(context.Background(), cfg, "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	calls := readRelabelCalls(t, logPath)
	if !strings.Contains(calls, "session rename session:self RexWS") {
		t.Errorf("non-scratch unregistered session was not renamed: %q", calls)
	}
	if !strings.Contains(calls, "window rename window:self RexWS -s session:self") {
		t.Errorf("non-scratch unregistered window was not renamed: %q", calls)
	}
}

func TestRelabelDashboardRenamesWindowWhenSessionAlreadyLabeled(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := relabelSessions(DashboardLabel, "Window abc123")

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	calls := readRelabelCalls(t, logPath)
	if strings.Contains(calls, "session rename") {
		t.Errorf("already-labeled session was renamed: %q", calls)
	}
	if !strings.Contains(calls, "window rename window:self RexWS -s session:self") {
		t.Errorf("window was not renamed: %q", calls)
	}
}

func TestRelabelDashboardRenamesWindowMissingFromSnapshot(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := []core.Session{{ID: "session:self", Label: "rexwd"}}

	// The snapshot did not list the self window, so its label is unknown and
	// the window is renamed best-effort.
	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	calls := readRelabelCalls(t, logPath)
	if !strings.Contains(calls, "session rename session:self RexWS") {
		t.Errorf("session was not renamed: %q", calls)
	}
	if !strings.Contains(calls, "window rename window:self RexWS -s session:self") {
		t.Errorf("unknown window was not renamed: %q", calls)
	}
}

func TestRelabelDashboardIsIdempotent(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := relabelSessions(DashboardLabel, DashboardLabel)

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("already-labeled session caused renames: %q", calls)
	}
}

func TestRelabelDashboardSkipsDuplicateSessionLabel(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)
	sessions := append(relabelSessions("rexwd", "Window abc123"),
		core.Session{ID: "session:other", Label: DashboardLabel})

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	calls := readRelabelCalls(t, logPath)
	if strings.Contains(calls, "session rename") {
		t.Errorf("session rename would duplicate an existing label: %q", calls)
	}
	if !strings.Contains(calls, "window rename window:self RexWS -s session:self") {
		t.Errorf("window was not renamed: %q", calls)
	}
}

func TestRelabelDashboardSkipsUnknownSession(t *testing.T) {
	logPath := fakeRexRelabel(t, 0)

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, nil)
	if err != nil {
		t.Fatalf("RelabelDashboard: %v", err)
	}
	if calls := readRelabelCalls(t, logPath); calls != "" {
		t.Errorf("unknown session caused renames: %q", calls)
	}
}

func TestRelabelDashboardReportsRenameFailure(t *testing.T) {
	fakeRexRelabel(t, 1)
	sessions := relabelSessions("rexwd", "Window abc123")

	err := RelabelDashboard(context.Background(), config.Default(), "block:self", nil, sessions)
	if err == nil {
		t.Fatal("RelabelDashboard ignored a failed rename")
	}
}
