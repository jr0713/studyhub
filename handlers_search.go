package main

import (
	"net/http"
	"strings"
	"time"
)

type searchView struct {
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	Proxy      string `json:"proxy"`
	APIKeySet  bool   `json:"api_key_set"`
	APIKeyHint string `json:"api_key_hint"`
	Configured bool   `json:"configured"`
}

func searchViewOf(cfg SearchSettings) searchView {
	v := searchView{
		Provider:   cfg.Provider,
		BaseURL:    cfg.BaseURL,
		Proxy:      cfg.Proxy,
		APIKeySet:  strings.TrimSpace(cfg.APIKey) != "",
		Configured: cfg.Configured(),
	}
	key := strings.TrimSpace(cfg.APIKey)
	if len(key) > 4 {
		v.APIKeyHint = "••••" + key[len(key)-4:]
	} else if key != "" {
		v.APIKeyHint = "••••"
	}
	if v.Provider == "" {
		v.Provider = "bing"
	}
	return v
}

func validSearchProvider(p string) bool {
	switch p {
	case "bing", "tavily", "serper", "brave", "searxng", "off":
		return true
	default:
		return false
	}
}

func (s *Server) handleGetSearchSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSearchSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取检索设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"search": searchViewOf(cfg)})
}

type saveSearchReq struct {
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
	BaseURL  string `json:"base_url"`
	Proxy    string `json:"proxy"`
}

func (s *Server) handleSaveSearchSettings(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DemoMode {
		fail(w, http.StatusForbidden, "demo_readonly", "演示环境的检索设置只读")
		return
	}
	var req saveSearchReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = "bing"
	}
	if !validSearchProvider(provider) {
		fail(w, http.StatusBadRequest, "bad_provider", "请选择有效的检索服务")
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL != "" && !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		fail(w, http.StatusBadRequest, "bad_base_url", "检索服务地址需以 http:// 或 https:// 开头")
		return
	}
	proxy := strings.TrimSpace(req.Proxy)
	if proxy != "" && !strings.HasPrefix(proxy, "http://") && !strings.HasPrefix(proxy, "https://") {
		fail(w, http.StatusBadRequest, "bad_proxy", "代理地址需以 http:// 或 https:// 开头")
		return
	}
	current, err := s.store.GetSearchSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取检索设置失败")
		return
	}
	key := strings.TrimSpace(req.APIKey)
	switch key {
	case "":
		key = current.APIKey
	case "__clear__":
		key = ""
	}
	next := SearchSettings{Provider: provider, APIKey: key, BaseURL: baseURL, Proxy: proxy}
	if err := s.store.SaveSearchSettings(r.Context(), next); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "保存检索设置失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"search": searchViewOf(next)})
}

type testSearchReq struct {
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
	BaseURL  string `json:"base_url"`
	Proxy    string `json:"proxy"`
	Query    string `json:"query"`
}

func (s *Server) handleTestSearch(w http.ResponseWriter, r *http.Request) {
	var req testSearchReq
	_ = decodeJSON(r, &req)
	saved, err := s.store.GetSearchSettings(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取检索设置失败")
		return
	}
	cfg := saved
	if strings.TrimSpace(req.Provider) != "" {
		cfg.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	}
	if strings.TrimSpace(req.APIKey) != "" {
		cfg.APIKey = strings.TrimSpace(req.APIKey)
	}
	if strings.TrimSpace(req.BaseURL) != "" {
		cfg.BaseURL = strings.TrimSpace(req.BaseURL)
	}
	if strings.TrimSpace(req.Proxy) != "" {
		cfg.Proxy = strings.TrimSpace(req.Proxy)
	}
	if !validSearchProvider(cfg.Provider) {
		fail(w, http.StatusBadRequest, "bad_provider", "请选择有效的检索服务")
		return
	}
	if !cfg.Configured() {
		fail(w, http.StatusBadRequest, "not_configured", "请先选择检索服务并填写必要信息")
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		query = "Python 编程 教程"
	}
	start := time.Now()
	ctx, cancel := contextWithTimeout(r.Context(), 30)
	defer cancel()
	results, err := webSearch(ctx, cfg, query, 5)
	if err != nil {
		fail(w, http.StatusBadGateway, "search_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "query": query, "results": results,
		"latency_ms": time.Since(start).Milliseconds(),
	})
}
