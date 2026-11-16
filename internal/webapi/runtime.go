package webapi

import "net/http"

// runtimeInfo describes how this process is deployed. The desktop UI uses it
// to decide whether the agent install flow should ask for a public server URL
// (web deployment) or use the desktop's reverse SSH tunnel automatically.
func (s *Server) runtimeInfo(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"desktop": s.cfg.Desktop,
	}
	if !s.cfg.Desktop {
		// In a web deployment the agent reports straight back to the admin
		// origin it was installed from.
		out["agentServerUrl"] = requestOrigin(r)
	}
	writeJSON(w, http.StatusOK, out)
}
