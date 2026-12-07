package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Server) handleDeepDesign(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	planID := pathID(r, "id")
	plan, err := s.store.GetPlan(r.Context(), u.ID, planID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	cfg, err := s.store.GetLLMSettings(r.Context())
	if err != nil || !cfg.Configured() {
		fail(w, http.StatusBadRequest, "llm_required", "请先在设置中配置 AI 模型")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "server_error", "当前环境不支持流式响应")
		return
	}
	run, err := s.store.CreateAgentRun(r.Context(), u.ID, plan.ID, "deep_design", cfg.Model)
	if err != nil {
		if isUniqueViolation(err) {
			fail(w, http.StatusConflict, "running", "这个计划已经有一个深度设计在运行")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "创建设计任务失败")
		return
	}
	source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sw := &sseWriter{w: w, f: flusher}
	sw.send(DesignEvent{Type: "run", RunID: run.ID, Status: "running", Title: "深度设计开始", Detail: cfg.Model})

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	ledger := &usageLedger{}
	ctx = withUsageLedger(ctx, ledger)
	agent := &deepDesignAgent{
		s: s, cfg: cfg, userID: u.ID, planID: plan.ID, runID: run.ID,
		plan: plan, source: source, ledger: ledger,
		emit: func(ev DesignEvent) { sw.send(ev) },
	}

	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sw.send(DesignEvent{Type: "heartbeat"})
			case <-stop:
				return
			}
		}
	}()

	notes, runErr := agent.run(ctx)
	close(stop)

	if runErr != nil {
		fctx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.store.FinishAgentRun(fctx, run.ID, "failed", ledger.Total, runErr.Error(), "")
		fcancel()
		sw.send(DesignEvent{Type: "error", Error: runErr.Error(), Usage: ledger})
		return
	}
	fctx, fcancel := context.WithTimeout(context.Background(), 8*time.Second)
	detail, derr := s.store.GetPlanDetail(fctx, u.ID, plan.ID)
	_ = s.store.FinishAgentRun(fctx, run.ID, "done", ledger.Total, "", notes)
	fcancel()
	if derr != nil {
		sw.send(DesignEvent{Type: "error", Error: "路线已保存，但读取结果失败：" + derr.Error(), Usage: ledger})
		return
	}
	sw.send(DesignEvent{
		Type: "final", RunID: run.ID, Plan: detail, DesignNotes: notes, Usage: ledger,
	})
}

func (s *Server) handleDesignTrace(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	trace, err := s.store.LatestAgentTrace(r.Context(), u.ID, pathID(r, "id"))
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取设计过程失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace": trace})
}
