package ops

import (
	"context"

	"github.com/danrabinowitz/rexws/internal/config"
	"github.com/danrabinowitz/rexws/internal/rex"
)

// SwitchWorkstream selects (or creates) the Rex session labeled sessionName
// in dir using the configured Rex app client. initialWindow labels the first
// window when this call creates the session.
func SwitchWorkstream(ctx context.Context, cfg config.Config, sessionName, dir, window, initialWindow string) (rex.SwitchResult, error) {
	return SwitchWorkstreamWithClient(ctx, cfg, cfg.RexAppClient(), sessionName, dir, window, initialWindow)
}

// SwitchWorkstreamWithClient is SwitchWorkstream with an explicit app client.
// An empty client falls back to the first connected Rex app. initialWindow is
// only used when the session is created; a live session is never relabeled.
func SwitchWorkstreamWithClient(ctx context.Context, cfg config.Config, client, sessionName, dir, window, initialWindow string) (rex.SwitchResult, error) {
	return rex.New(cfg.RexBinary()).Switch(ctx, sessionName, dir, client, window, initialWindow)
}

// ResolveAppClient chooses the Rex app client for a switch: an explicit value,
// then the configured client, then the first connected Rex app. Resolving up
// front means a missing app fails before a session is created.
func ResolveAppClient(ctx context.Context, cfg config.Config, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if client := cfg.RexAppClient(); client != "" {
		return client, nil
	}
	return rex.New(cfg.RexBinary()).AppClient(ctx)
}
