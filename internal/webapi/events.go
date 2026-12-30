package webapi

import (
	"net/http"

	"SigxorOperations/internal/storage"
)

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	page, per := pageParams(r)
	q := r.URL.Query()
	rows, total, err := s.cfg.Events.ListPage(storage.EventFilter{
		AppID:        uintParam(r, "appId"),
		Kind:         q.Get("kind"),
		Severity:     q.Get("severity"),
		Acknowledged: boolParam(r, "acknowledged"),
		Page:         page,
		Per:          per,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取事件失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, eventJSON(&rows[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(items, total, page, per))
}

func (s *Server) ackEvent(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "事件 ID 无效")
		return
	}
	if err := s.cfg.Events.Ack(id); err != nil {
		writeError(w, statusFor(err), "确认事件失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) ackAllEvents(w http.ResponseWriter, r *http.Request) {
	n, err := s.cfg.Events.AckAll()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "确认事件失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "updated": n})
}
