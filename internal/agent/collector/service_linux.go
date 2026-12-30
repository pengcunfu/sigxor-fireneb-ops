//go:build linux

package collector

import (
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/coreos/go-systemd/v22/dbus"

	"SigxorOperations/internal/agentproto"
)

// collectServices reads systemd unit states. A normal user can usually access
// the systemd system bus.
func collectServices(log *slog.Logger) []agentproto.ServiceState {
	conn, err := dbus.NewSystemConnection()
	if err != nil {
		log.Warn("连接 systemd D-Bus 失败，服务采集不可用", "err", err)
		return nil
	}
	defer conn.Close()

	units, err := conn.ListUnits()
	if err != nil {
		log.Warn("获取 systemd 单元列表失败", "err", err)
		return nil
	}

	// enabled unit-file names → true (boot-time autostart)
	enabledUnits := map[string]bool{}
	if files, ferr := conn.ListUnitFiles(); ferr == nil {
		for _, f := range files {
			if f.Type == "enabled" {
				enabledUnits[filepath.Base(f.Path)] = true
			}
		}
	}

	states := make([]agentproto.ServiceState, 0, len(units))
	for _, u := range units {
		if !strings.HasSuffix(u.Name, ".service") {
			continue
		}
		states = append(states, agentproto.ServiceState{
			Name:        u.Name,
			Description: u.Description,
			ActiveState: u.ActiveState,
			IsActive:    u.ActiveState == "active",
			Enabled:     enabledUnits[u.Name],
		})
	}
	return states
}
