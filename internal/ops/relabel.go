package ops

import (
	"context"
	"strings"

	"github.com/danrabinowitz/rexws/internal/config"
	"github.com/danrabinowitz/rexws/internal/core"
	"github.com/danrabinowitz/rexws/internal/rex"
)

// DashboardLabel is the fixed label for the session and window that run the
// TUI. Workstream sessions keep their <project>/<branch> labels.
const DashboardLabel = "RexWS"

// RelabelDashboard names the Rex session and window that hold blockID
// "RexWS". It is best-effort: callers treat any error as non-fatal.
//
// It is intended for the TUI only, which runs inside the session it labels.
// One-shot CLI commands run inside arbitrary repo sessions and must not call
// it. The guards are:
//
//   - An empty blockID (REX_BLOCK unset) does nothing.
//   - The session must be in the loaded snapshot. A missing entry means the
//     snapshot is stale; labels are left alone.
//   - When the session's label falls in a registered project's namespace
//     (<project>/...), it is a workstream session: both the session and its
//     window are left untouched. The namespace check fails closed when
//     discovery missed the row (a renamed branch, detached HEAD, or an
//     unlistable project).
//   - When the session's label is the configured scratch label, it is left
//     untouched as well. Only that label is protected; other unregistered
//     sessions are indistinguishable from the dashboard and may be relabeled.
//   - When both labels are already "RexWS", no rename is issued. One
//     `rex block inspect` lookup still runs to resolve the block.
//   - The session is not renamed when another live session already carries
//     that label, because rexws reports duplicate labels as a conflict. The
//     window rename still proceeds.
//
// The duplicate check is time-of-check/time-of-use: two TUI processes starting
// together can each observe no duplicate before either renames. Rex labels are
// not locked here; the conflict guard only catches an existing duplicate.
func RelabelDashboard(ctx context.Context, cfg config.Config, blockID string, workstreams []core.Workstream, sessions []core.Session) error {
	if blockID == "" {
		return nil
	}

	client := rex.New(cfg.RexBinary())
	location, err := client.InspectBlock(ctx, blockID)
	if err != nil {
		return err
	}

	self, ok := sessionByID(sessions, location.SessionID)
	if !ok {
		return nil
	}
	if isWorkstreamSession(cfg, workstreams, self.Label) {
		return nil
	}
	if scratchLabel, _, ok := cfg.ScratchWorkspace(); ok && self.Label == scratchLabel {
		return nil
	}

	windowLabel, windowKnown := windowLabelByID(self.Windows, location.WindowID)
	sessionNeedsRename := self.Label != DashboardLabel
	windowNeedsRename := !windowKnown || windowLabel != DashboardLabel
	if !sessionNeedsRename && !windowNeedsRename {
		return nil
	}

	var firstErr error
	if sessionNeedsRename && !hasDashboardLabel(sessions, self.ID) {
		if err := client.RenameSession(ctx, self.ID, DashboardLabel); err != nil {
			firstErr = err
		}
	}
	if windowNeedsRename {
		if err := client.RenameWindow(ctx, location.WindowID, self.ID, DashboardLabel); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// sessionByID returns the snapshot entry for a session ID. Rex IDs are unique,
// so the first match is authoritative.
func sessionByID(sessions []core.Session, id string) (core.Session, bool) {
	for _, session := range sessions {
		if session.ID == id {
			return session, true
		}
	}
	return core.Session{}, false
}

// isWorkstreamSession reports whether label belongs to a workstream. The
// registered-project prefix is the primary guard: it holds even when the
// worktree row is missing from discovery, so a repo session is never renamed
// because its branch moved or its project could not be listed. Discovered
// rows are a secondary exact match for callers whose config and workstreams
// are supplied independently.
func isWorkstreamSession(cfg config.Config, workstreams []core.Workstream, label string) bool {
	for _, project := range cfg.Projects {
		if project.Name != "" && strings.HasPrefix(label, project.Name+"/") {
			return true
		}
	}
	for _, ws := range workstreams {
		if ws.SessionName == label {
			return true
		}
	}
	return false
}

// windowLabelByID returns a window's label and whether the snapshot knew it.
func windowLabelByID(windows []core.Window, id string) (string, bool) {
	for _, window := range windows {
		if window.ID == id {
			return window.Label, true
		}
	}
	return "", false
}

// hasDashboardLabel reports whether a live session other than self already has
// the dashboard label.
func hasDashboardLabel(sessions []core.Session, selfID string) bool {
	for _, session := range sessions {
		if session.ID != selfID && session.Label == DashboardLabel {
			return true
		}
	}
	return false
}
