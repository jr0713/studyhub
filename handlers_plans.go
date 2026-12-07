package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	plans, err := s.store.ListPlans(r.Context(), u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

type createPlanReq struct {
	Topic         string `json:"topic"`
	Goal          string `json:"goal"`
	Level         string `json:"level"`
	Style         string `json:"style"`
	PrereqMode    string `json:"prereq_mode"`
	Prerequisites string `json:"prerequisites"`
	SourceText    string `json:"source_text"`
	SourcePath    string `json:"source_path"`
	FolderText    string `json:"folder_text"`
	FolderFiles   int    `json:"folder_files"`
	DailyMinutes  int    `json:"daily_minutes"`
}

func validateSourceInputs(sourceText, folderText, sourcePath string, folderFiles int) (string, string, string, int, string) {
	sourceText = strings.TrimSpace(sourceText)
	folderText = strings.TrimSpace(folderText)
	sourcePath = strings.TrimSpace(sourcePath)
	if len([]rune(sourceText)) > 60000 {
		return "", "", "", 0, "参考资料请控制在 60000 字以内"
	}
	if len([]rune(folderText)) > 200000 {
		return "", "", "", 0, "文件夹内容过长，请缩小目录范围"
	}
	if len([]rune(sourcePath)) > 1000 {
		return "", "", "", 0, "文件夹路径过长"
	}
	if folderFiles < 0 || folderFiles > 10000 {
		return "", "", "", 0, "文件夹文件数量异常"
	}
	return sourceText, folderText, sourcePath, folderFiles, ""
}

var allowedLevels = map[string]bool{
	"零基础": true, "入门": true, "进阶": true, "熟练": true, "备考": true, "兴趣": true,
}
var allowedStyles = map[string]bool{"平衡": true, "原理优先": true, "应用优先": true}
var allowedPrereqModes = map[string]bool{"auto": true, "skip": true, "just_in_time": true}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req createPlanReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	topic := strings.TrimSpace(req.Topic)
	goal := strings.TrimSpace(req.Goal)
	if n := len([]rune(topic)); n < 1 || n > 120 {
		fail(w, http.StatusBadRequest, "bad_topic", "请填写想学的内容（1-120 字）")
		return
	}
	if len([]rune(goal)) > 500 {
		fail(w, http.StatusBadRequest, "bad_goal", "学习目标请控制在 500 字以内")
		return
	}
	if req.Level == "" {
		req.Level = "入门"
	}
	if !allowedLevels[req.Level] {
		fail(w, http.StatusBadRequest, "bad_level", "请选择有效的当前水平")
		return
	}
	if req.Style == "" {
		req.Style = "平衡"
	}
	if !allowedStyles[req.Style] {
		fail(w, http.StatusBadRequest, "bad_style", "请选择有效的学习风格")
		return
	}
	if req.PrereqMode == "" {
		req.PrereqMode = "auto"
	}
	if !allowedPrereqModes[req.PrereqMode] {
		fail(w, http.StatusBadRequest, "bad_prereq_mode", "请选择有效的前置处理方式")
		return
	}
	prereq := strings.TrimSpace(req.Prerequisites)
	if len([]rune(prereq)) > 1000 {
		fail(w, http.StatusBadRequest, "bad_prerequisites", "前置知识请控制在 1000 字以内")
		return
	}
	sourceText, folderText, sourcePath, folderFiles, verr := validateSourceInputs(req.SourceText, req.FolderText, req.SourcePath, req.FolderFiles)
	if verr != "" {
		fail(w, http.StatusBadRequest, "bad_source", verr)
		return
	}
	if req.DailyMinutes == 0 {
		req.DailyMinutes = 30
	}
	if req.DailyMinutes < 10 || req.DailyMinutes > 240 {
		fail(w, http.StatusBadRequest, "bad_minutes", "每日学习时间需在 10-240 分钟之间")
		return
	}
	plan, err := s.store.CreatePlan(r.Context(), u.ID, PlanInput{
		Topic: topic, Goal: goal, Level: req.Level, Style: req.Style,
		PrereqMode: req.PrereqMode, Prerequisites: prereq,
		SourceText: sourceText, SourcePath: sourcePath, FolderText: folderText,
		FolderFiles: folderFiles, DailyMinutes: req.DailyMinutes,
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "创建学习计划失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plan": plan})
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	detail, err := s.store.GetPlanDetail(r.Context(), u.ID, pathID(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	next, err := s.store.NextLesson(r.Context(), u.ID, detail.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": detail, "next_lesson": next})
}

func (s *Server) handleGetPlanSource(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	source, folder, path, files, err := s.store.GetPlanSourceDoc(r.Context(), u.ID, pathID(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "读取参考资料失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_text":  source,
		"folder_text":  folder,
		"source_path":  path,
		"folder_files": files,
	})
}

type updatePlanReq struct {
	Topic         string `json:"topic"`
	Goal          string `json:"goal"`
	Level         string `json:"level"`
	Style         string `json:"style"`
	PrereqMode    string `json:"prereq_mode"`
	Prerequisites string `json:"prerequisites"`
	SourceText    string `json:"source_text"`
	SourcePath    string `json:"source_path"`
	FolderText    string `json:"folder_text"`
	FolderFiles   int    `json:"folder_files"`
	DailyMinutes  int    `json:"daily_minutes"`
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req updatePlanReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	topic := strings.TrimSpace(req.Topic)
	if n := len([]rune(topic)); n < 1 || n > 120 {
		fail(w, http.StatusBadRequest, "bad_topic", "请填写想学的内容（1-120 字）")
		return
	}
	goal := strings.TrimSpace(req.Goal)
	if len([]rune(goal)) > 500 {
		fail(w, http.StatusBadRequest, "bad_goal", "学习目标请控制在 500 字以内")
		return
	}
	if !allowedLevels[req.Level] {
		fail(w, http.StatusBadRequest, "bad_level", "请选择有效的当前水平")
		return
	}
	if !allowedStyles[req.Style] {
		fail(w, http.StatusBadRequest, "bad_style", "请选择有效的学习风格")
		return
	}
	if !allowedPrereqModes[req.PrereqMode] {
		fail(w, http.StatusBadRequest, "bad_prereq_mode", "请选择有效的前置处理方式")
		return
	}
	prereq := strings.TrimSpace(req.Prerequisites)
	if len([]rune(prereq)) > 1000 {
		fail(w, http.StatusBadRequest, "bad_prerequisites", "前置知识请控制在 1000 字以内")
		return
	}
	sourceText, folderText, sourcePath, folderFiles, verr := validateSourceInputs(req.SourceText, req.FolderText, req.SourcePath, req.FolderFiles)
	if verr != "" {
		fail(w, http.StatusBadRequest, "bad_source", verr)
		return
	}
	if req.DailyMinutes < 10 || req.DailyMinutes > 240 {
		fail(w, http.StatusBadRequest, "bad_minutes", "每日学习时间需在 10-240 分钟之间")
		return
	}
	plan, err := s.store.UpdatePlan(r.Context(), u.ID, pathID(r, "id"), PlanInput{
		Topic: topic, Goal: goal, Level: req.Level, Style: req.Style,
		PrereqMode: req.PrereqMode, Prerequisites: prereq,
		SourceText: sourceText, SourcePath: sourcePath, FolderText: folderText,
		FolderFiles: folderFiles, DailyMinutes: req.DailyMinutes,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "保存学习设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": plan})
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if err := s.store.DeletePlan(r.Context(), u.ID, pathID(r, "id")); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "删除学习计划失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type outlineReq struct {
	Force bool `json:"force"`
	Demo  bool `json:"demo"`
}

func (s *Server) handleOutline(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	plan, err := s.store.GetPlan(r.Context(), u.ID, pathID(r, "id"))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	var req outlineReq
	_ = decodeJSON(r, &req)
	if plan.TotalLessons > 0 && !req.Force {
		detail, err := s.store.GetPlanDetail(r.Context(), u.ID, plan.ID)
		if err != nil {
			fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"plan": detail})
		return
	}

	cfg, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)
	research, researchErr := s.researchPlan(r.Context(), plan, source)
	researchErrMsg := ""
	if researchErr != nil {
		researchErrMsg = researchErr.Error()
	}
	usageCtx := withUsageContext(r.Context(), usageContext{
		UserID: u.ID, PlanID: plan.ID, PlanTopic: plan.Topic, Purpose: "outline",
	})
	var outline Outline
	if req.Demo {
		outline = demoOutline(plan, source)
	} else {
		outline, err = s.generateOutline(usageCtx, cfg, plan, source, research)
		if err != nil {
			fail(w, http.StatusBadGateway, "ai_error", err.Error())
			return
		}
	}
	if err := s.store.SaveOutline(r.Context(), plan.ID, outline); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存课程大纲失败")
		return
	}
	detail, err := s.store.GetPlanDetail(r.Context(), u.ID, plan.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	resp := map[string]any{"plan": detail, "ai_mode": cfg.Configured(), "research_count": len(research)}
	if researchErrMsg != "" {
		resp["research_error"] = researchErrMsg
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePlanResearch(w http.ResponseWriter, r *http.Request) {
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
	searchCfg, err := s.store.GetSearchSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取检索设置失败")
		return
	}
	if !searchCfg.Configured() {
		fail(w, http.StatusBadRequest, "search_disabled", "网络检索未启用，请先在设置中配置检索服务")
		return
	}
	source, _ := s.store.GetPlanSource(r.Context(), u.ID, plan.ID)
	if _, err := s.researchPlan(r.Context(), plan, source); err != nil {
		fail(w, http.StatusBadGateway, "search_error", err.Error())
		return
	}
	web, _ := s.store.ListWebResources(r.Context(), plan.ID)
	writeJSON(w, http.StatusOK, map[string]any{"web_resources": web, "count": len(web)})
}

func (s *Server) handlePlanResources(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	planID := pathID(r, "id")
	detail, err := s.store.GetPlanDetail(r.Context(), u.ID, planID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(w, http.StatusNotFound, "not_found", "学习计划不存在")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "读取学习计划失败")
		return
	}
	var lesson *Lesson
	moduleTitle := ""
	if raw := strings.TrimSpace(r.URL.Query().Get("lesson_id")); raw != "" {
		lessonID, _ := strconv.ParseInt(raw, 10, 64)
		for mi := range detail.Modules {
			for li := range detail.Modules[mi].Lessons {
				if detail.Modules[mi].Lessons[li].ID == lessonID {
					cp := detail.Modules[mi].Lessons[li]
					lesson = &cp
					moduleTitle = detail.Modules[mi].Title
					break
				}
			}
			if lesson != nil {
				break
			}
		}
		if lesson == nil {
			fail(w, http.StatusNotFound, "not_found", "课时不存在")
			return
		}
	}
	all, err := s.store.ListResources(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取学习资源失败")
		return
	}
	matched := matchResources(detail.Plan, moduleTitle, lesson, detail.Modules, all, 6)
	web, _ := s.store.ListWebResources(r.Context(), planID)
	writeJSON(w, http.StatusOK, map[string]any{"resources": matched, "web_resources": web})
}
