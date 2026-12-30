//go:build windows

package collector

import (
	"log/slog"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"SigxorOperations/internal/agentproto"
)

// collectServices reads Windows service states. Only the minimum read
// permissions are requested (enumerate SCM + query each service), so a normal
// user account can run the agent; protected services that deny access are
// skipped without blocking the rest.
func collectServices(log *slog.Logger) []agentproto.ServiceState {
	h, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		log.Warn("连接服务控制管理器失败，服务采集不可用", "err", err)
		return nil
	}
	m := &mgr.Mgr{Handle: h}
	defer m.Disconnect()

	names, err := m.ListServices()
	if err != nil {
		log.Warn("获取 Windows 服务列表失败", "err", err)
		return nil
	}

	states := make([]agentproto.ServiceState, 0, len(names))
	for _, name := range names {
		if st, ok := readWindowsService(m, name); ok {
			states = append(states, st)
		}
	}
	return states
}

// readWindowsService reads one service and normalises it; mgr.Mgr.OpenService
// hard-codes SERVICE_ALL_ACCESS (needs admin), so the raw API is used with
// query-only rights.
func readWindowsService(m *mgr.Mgr, name string) (agentproto.ServiceState, bool) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return agentproto.ServiceState{}, false
	}
	h, err := windows.OpenService(m.Handle, namePtr, windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG)
	if err != nil {
		return agentproto.ServiceState{}, false
	}
	s := &mgr.Service{Name: name, Handle: h}
	defer s.Close()

	st, err := s.Query()
	if err != nil {
		return agentproto.ServiceState{}, false
	}
	cfg, _ := s.Config() // config failure does not affect the state

	active := normalizeWindowsState(st.State)
	return agentproto.ServiceState{
		Name:        name,
		Description: cfg.DisplayName,
		ActiveState: active,
		IsActive:    active == "active",
		Enabled:     cfg.StartType == windows.SERVICE_AUTO_START,
		MainPID:     int32(st.ProcessId),
		ExitCode:    int32(st.Win32ExitCode),
	}, true
}

func normalizeWindowsState(st svc.State) string {
	switch st {
	case svc.Running:
		return "active"
	case svc.StartPending:
		return "activating"
	case svc.Stopped:
		return "inactive"
	case svc.StopPending:
		return "deactivating"
	case svc.Paused, svc.PausePending, svc.ContinuePending:
		return "paused"
	default:
		return "failed"
	}
}
