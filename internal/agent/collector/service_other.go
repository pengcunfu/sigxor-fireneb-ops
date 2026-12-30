//go:build !linux && !windows

package collector

import "log/slog"

import "SigxorOperations/internal/agentproto"

// collectServices is not implemented on other platforms (e.g. macOS).
func collectServices(log *slog.Logger) []agentproto.ServiceState { return nil }
