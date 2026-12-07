package main

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (s *Server) handleDueReviews(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	reviews, err := s.store.DueReviews(r.Context(), u.ID, 50)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取复习任务失败")
		return
	}
	count, err := s.store.CountDue(r.Context(), u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取复习任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviews": reviews, "due_count": count})
}

func (s *Server) handleAllReviews(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	reviews, err := s.store.AllReviews(r.Context(), u.ID, 200)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取复习任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviews": reviews})
}

type gradeReq struct {
	Result string `json:"result"`
}

func (s *Server) handleGradeReview(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req gradeReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	switch req.Result {
	case "again", "hard", "good":
	default:
		fail(w, http.StatusBadRequest, "bad_result", "请选择有效的复习结果")
		return
	}
	review, err := s.store.GradeReview(r.Context(), u.ID, pathID(r, "id"), req.Result)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "复习卡片不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "更新复习进度失败")
		return
	}
	s.store.AddActivity(r.Context(), u.ID, "review", "复习："+truncateRunes(review.Concept, 60), review.PlanID)
	writeJSON(w, http.StatusOK, map[string]any{"review": review})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	st, err := s.store.Stats(r.Context(), u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取学习统计失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stats": st})
}
