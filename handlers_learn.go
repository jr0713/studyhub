package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Server) lessonOr404(w http.ResponseWriter, r *http.Request) (*Lesson, *Plan, bool) {
	u := currentUser(r)
	l, plan, err := s.store.GetLesson(r.Context(), u.ID, pathID(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "课时不存在")
		} else {
			fail(w, http.StatusInternalServerError, "server_error", "读取课时失败")
		}
		return nil, nil, false
	}
	return l, plan, true
}

type publicQuestion struct {
	ID       int64    `json:"id"`
	Position int      `json:"position"`
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func publicQuestions(qs []Question) []publicQuestion {
	out := make([]publicQuestion, 0, len(qs))
	for _, q := range qs {
		out = append(out, publicQuestion{ID: q.ID, Position: q.Position, Question: q.Question, Options: q.Options})
	}
	return out
}

func (s *Server) handleGetLesson(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	questions, err := s.store.ListQuestions(r.Context(), l.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取练习失败")
		return
	}
	msgs, err := s.store.ListTutorMessages(r.Context(), u.ID, l.ID, 60)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取对话失败")
		return
	}
	cfg, _ := s.store.GetLLMSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"lesson": l,
		"plan": map[string]any{
			"id": plan.ID, "topic": plan.Topic, "goal": plan.Goal,
			"level": plan.Level, "daily_minutes": plan.DailyMinutes,
		},
		"questions":      publicQuestions(questions),
		"tutor_messages": msgs,
		"ai_configured":  cfg.Configured(),
	})
}

type contentReq struct {
	Force bool `json:"force"`
	Demo  bool `json:"demo"`
}

func (s *Server) handleLessonContent(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var req contentReq
	_ = decodeJSON(r, &req)
	if strings.TrimSpace(l.Content) != "" && !req.Force {
		writeJSON(w, http.StatusOK, map[string]any{"content": l.Content, "cached": true})
		return
	}
	cfg, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)
	web, _ := s.store.ListWebResources(r.Context(), plan.ID)
	usageCtx := withUsageContext(r.Context(), usageContext{
		UserID: u.ID, PlanID: plan.ID, LessonID: l.ID, PlanTopic: plan.Topic, Purpose: "lesson_content",
	})
	var content string
	if req.Demo {
		content = demoLessonContent(plan, l.ModuleTitle, l, source)
	} else {
		content, err = s.generateLessonContent(usageCtx, cfg, plan, l.ModuleTitle, l, source, web)
		if err != nil {
			fail(w, http.StatusBadGateway, "ai_error", err.Error())
			return
		}
	}
	if err := s.store.SetLessonContent(r.Context(), l.ID, content); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存讲义失败")
		return
	}
	if l.Status == "todo" {
		_ = s.store.SetLessonStatus(r.Context(), l.ID, "doing", false)
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": content, "ai_mode": cfg.Configured()})
}

func (s *Server) handleCompleteLesson(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	if l.Status != "done" {
		if err := s.store.SetLessonStatus(r.Context(), l.ID, "done", true); err != nil {
			fail(w, http.StatusInternalServerError, "server_error", "更新学习进度失败")
			return
		}
		s.store.AddActivity(r.Context(), u.ID, "lesson_done", l.Title, plan.ID)
		_ = s.store.AddReview(r.Context(), u.ID, plan.ID, l.ID,
			"复述："+truncateRunes(l.Title, 60),
			"用自己的话复述本节要点，并举一个例子。\n\n"+l.Objective)
	}
	updated, _, err := s.store.GetLesson(r.Context(), u.ID, l.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取课时失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lesson": updated})
}

func (s *Server) handleGetQuiz(w http.ResponseWriter, r *http.Request) {
	l, _, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	questions, err := s.store.ListQuestions(r.Context(), l.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取练习失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": publicQuestions(questions)})
}

type quizReq struct {
	Force bool `json:"force"`
}

func (s *Server) handleGenerateQuiz(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var req quizReq
	_ = decodeJSON(r, &req)
	if !req.Force {
		existing, err := s.store.ListQuestions(r.Context(), l.ID)
		if err == nil && len(existing) > 0 {
			writeJSON(w, http.StatusOK, map[string]any{"questions": publicQuestions(existing), "cached": true})
			return
		}
	}
	if strings.TrimSpace(l.Content) == "" {
		fail(w, http.StatusConflict, "no_content", "请先生成本节讲义，再生成练习")
		return
	}
	cfg, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)
	usageCtx := withUsageContext(r.Context(), usageContext{
		UserID: u.ID, PlanID: plan.ID, LessonID: l.ID, PlanTopic: plan.Topic, Purpose: "quiz",
	})
	gens, err := s.generateQuiz(usageCtx, cfg, l, l.Content, source)
	if err != nil {
		fail(w, http.StatusBadGateway, "ai_error", err.Error())
		return
	}
	questions, err := s.store.ReplaceQuestions(r.Context(), l.ID, gens)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存练习失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": publicQuestions(questions)})
}

type submitQuizReq struct {
	Answers []AnswerInput `json:"answers"`
}

func (s *Server) handleSubmitQuiz(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var req submitQuizReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	questions, err := s.store.ListQuestions(r.Context(), l.ID)
	if err != nil || len(questions) == 0 {
		fail(w, http.StatusConflict, "no_quiz", "还没有可提交的练习")
		return
	}
	byID := map[int64]Question{}
	for _, q := range questions {
		byID[q.ID] = q
	}
	choiceByID := map[int64]int{}
	for _, a := range req.Answers {
		if _, ok := byID[a.QuestionID]; ok {
			choiceByID[a.QuestionID] = a.Choice
		}
	}
	graded := make([]GradedAnswer, 0, len(questions))
	score := 0
	reviewCount := 0
	for _, q := range questions {
		choice, answered := choiceByID[q.ID]
		if !answered {
			choice = -1
		}
		correct := choice == q.Answer
		if correct {
			score++
		} else if answered {
			detail := "正确答案：" + q.Options[q.Answer]
			if q.Explanation != "" {
				detail += "\n\n" + q.Explanation
			}
			if err := s.store.AddReview(r.Context(), u.ID, plan.ID, l.ID,
				"错题："+truncateRunes(q.Question, 80), detail); err == nil {
				reviewCount++
			}
		}
		graded = append(graded, GradedAnswer{
			QuestionID: q.ID, Choice: choice, Correct: correct,
			Answer: q.Answer, Explanation: q.Explanation,
		})
	}
	if err := s.store.CreateAttempt(r.Context(), u.ID, l.ID, score, len(questions), graded); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存练习结果失败")
		return
	}
	s.store.AddActivity(r.Context(), u.ID, "quiz",
		fmt.Sprintf("完成《%s》练习，答对 %d/%d", truncateRunes(l.Title, 40), score, len(questions)), plan.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"score": score, "total": len(questions), "answers": graded, "reviews_added": reviewCount,
	})
}

func (s *Server) handleTutorHistory(w http.ResponseWriter, r *http.Request) {
	l, _, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	msgs, err := s.store.ListTutorMessages(r.Context(), u.ID, l.ID, 100)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取对话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) handleClearTutor(w http.ResponseWriter, r *http.Request) {
	l, _, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	if err := s.store.ClearTutorMessages(r.Context(), u.ID, l.ID); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "清空对话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type sseWriter struct {
	w  http.ResponseWriter
	f  http.Flusher
	mu sync.Mutex
}

func (sw *sseWriter) send(v any) bool {
	b, _ := json.Marshal(v)
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if _, err := fmt.Fprintf(sw.w, "data: %s\n\n", b); err != nil {
		return false
	}
	sw.f.Flush()
	return true
}

type tutorReq struct {
	Message string `json:"message"`
}

func (s *Server) handleTutorStream(w http.ResponseWriter, r *http.Request) {
	l, plan, ok := s.lessonOr404(w, r)
	if !ok {
		return
	}
	u := currentUser(r)
	var req tutorReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		fail(w, http.StatusBadRequest, "empty_message", "请输入你的问题")
		return
	}
	if len([]rune(msg)) > 4000 {
		fail(w, http.StatusBadRequest, "too_long", "问题请控制在 4000 字以内")
		return
	}
	if _, err := s.store.AddTutorMessage(r.Context(), u.ID, plan.ID, l.ID, "user", msg); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存消息失败")
		return
	}
	history, _ := s.store.ListTutorMessages(r.Context(), u.ID, l.ID, 20)
	messages := make([]LLMMessage, 0, len(history))
	for _, m := range history {
		if m.Role == "user" || m.Role == "assistant" {
			messages = append(messages, LLMMessage{Role: m.Role, Content: m.Content})
		}
	}
	cfg, _ := s.store.GetLLMSettings(r.Context())

	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		fail(w, http.StatusInternalServerError, "server_error", "当前环境不支持流式响应")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sw := &sseWriter{w: w, f: flusher}
	flusher.Flush()

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	var full string
	if !cfg.Configured() {
		full = demoTutorReply(l, plan)
		sw.send(map[string]string{"delta": full})
	} else {
		source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)
		usageCtx := withUsageContext(ctx, usageContext{
			UserID: u.ID, PlanID: plan.ID, LessonID: l.ID, PlanTopic: plan.Topic, Purpose: "tutor",
		})
		reply, err := s.llmStream(usageCtx, cfg, tutorSystemPrompt(plan, l, l.Content, source), messages, 0.6, 1600,
			func(delta string) error {
				if !sw.send(map[string]string{"delta": delta}) {
					return errors.New("客户端已断开")
				}
				return nil
			})
		full = reply
		if err != nil {
			sw.send(map[string]string{"error": err.Error()})
		}
	}
	if strings.TrimSpace(full) != "" {
		id, err := s.store.AddTutorMessage(context.Background(), u.ID, plan.ID, l.ID, "assistant", full)
		if err == nil {
			sw.send(map[string]any{"done": true, "message_id": id})
			return
		}
	}
	sw.send(map[string]any{"done": true})
}
