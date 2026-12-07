package main

import (
	"net/http"
	"strings"
	"time"
)

type llmView struct {
	Format     string `json:"format"`
	BaseURL    string `json:"base_url"`
	Model      string `json:"model"`
	APIKeySet  bool   `json:"api_key_set"`
	APIKeyHint string `json:"api_key_hint"`
	Configured bool   `json:"configured"`
}

func viewOf(cfg LLMSettings) llmView {
	v := llmView{
		Format:     cfg.Format,
		BaseURL:    cfg.BaseURL,
		Model:      cfg.Model,
		APIKeySet:  strings.TrimSpace(cfg.APIKey) != "",
		Configured: cfg.Configured(),
	}
	key := strings.TrimSpace(cfg.APIKey)
	if len(key) > 4 {
		v.APIKeyHint = "••••" + key[len(key)-4:]
	} else if key != "" {
		v.APIKeyHint = "••••"
	}
	if v.Format == "" {
		v.Format = "openai"
	}
	return v
}

func (s *Server) handleGetLLMSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"llm": viewOf(cfg)})
}

type saveLLMReq struct {
	Format  string `json:"format"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
}

func (s *Server) handleSaveLLMSettings(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DemoMode {
		fail(w, http.StatusForbidden, "demo_readonly", "演示环境的模型设置只读")
		return
	}
	var req saveLLMReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "openai"
	}
	if format != "openai" && format != "anthropic" {
		fail(w, http.StatusBadRequest, "bad_format", "请选择有效的接口类型")
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL != "" && !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		fail(w, http.StatusBadRequest, "bad_base_url", "接口地址需以 http:// 或 https:// 开头")
		return
	}
	if len(baseURL) > 400 {
		fail(w, http.StatusBadRequest, "bad_base_url", "接口地址过长")
		return
	}
	model := strings.TrimSpace(req.Model)
	if len(model) > 160 {
		fail(w, http.StatusBadRequest, "bad_model", "模型名称过长")
		return
	}

	current, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	key := strings.TrimSpace(req.APIKey)
	switch key {
	case "":
		key = current.APIKey
	case "__clear__":
		key = ""
	}
	if len(key) > 1000 {
		fail(w, http.StatusBadRequest, "bad_key", "API Key 过长")
		return
	}
	next := LLMSettings{Format: format, BaseURL: baseURL, Model: model, APIKey: key}
	if err := s.store.SaveLLMSettings(r.Context(), next); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存模型设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"llm": viewOf(next)})
}

type testLLMReq struct {
	Format  string `json:"format"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
}

func (s *Server) handleTestLLM(w http.ResponseWriter, r *http.Request) {
	var req testLLMReq
	_ = decodeJSON(r, &req)
	saved, err := s.store.GetLLMSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取模型设置失败")
		return
	}
	cfg := saved
	if strings.TrimSpace(req.Format) != "" {
		cfg.Format = strings.ToLower(strings.TrimSpace(req.Format))
	}
	if strings.TrimSpace(req.BaseURL) != "" {
		cfg.BaseURL = strings.TrimSpace(req.BaseURL)
	}
	if strings.TrimSpace(req.Model) != "" {
		cfg.Model = strings.TrimSpace(req.Model)
	}
	if strings.TrimSpace(req.APIKey) != "" {
		cfg.APIKey = strings.TrimSpace(req.APIKey)
	}
	if !cfg.Configured() {
		fail(w, http.StatusBadRequest, "not_configured", "请先填写模型名称和 API Key")
		return
	}
	u := currentUser(r)
	start := time.Now()
	ctx, cancel := contextWithTimeout(r.Context(), 60)
	defer cancel()
	if u != nil {
		ctx = withUsageContext(ctx, usageContext{UserID: u.ID, Purpose: "test"})
	}
	reply, err := s.llmComplete(ctx, cfg,
		"你是一个连接测试助手，只用尽可能短的话回复。",
		[]LLMMessage{{Role: "user", Content: "请只回复：连接正常"}}, 0, 48)
	if err != nil {
		fail(w, http.StatusBadGateway, "test_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"reply":      truncateRunes(strings.TrimSpace(reply), 200),
		"latency_ms": time.Since(start).Milliseconds(),
	})
}
