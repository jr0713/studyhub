package main

import "net/http"

func (s *Server) handleUsageSummary(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	summary, err := s.store.UsageSummary(r.Context(), u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取用量统计失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"usage": summary})
}
