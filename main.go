package main

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

type Server struct {
	store *Store
	cfg   Config
}

func main() {
	log.SetFlags(log.LstdFlags)
	cfg := loadConfig()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	store, err := openStore(ctx, cfg.DSN)
	cancel()
	if err != nil {
		log.Fatalf("启动失败: %v", err)
	}
	defer store.Close()

	seedLLMFromEnv(store)
	go func() {
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			store.CleanupSessions(context.Background())
		}
	}()

	s := &Server{store: store, cfg: cfg}
	mux := http.NewServeMux()
	s.routes(mux)

	handler := recoverMiddleware(securityHeaders(logMiddleware(mux)))
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	fmt.Printf("\n  StudyHub v%s\n", cfg.Version)
	fmt.Printf("  --------------------------------\n")
	fmt.Printf("  URL      http://%s\n", cfg.Addr)
	fmt.Printf("  Database connected\n\n")

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP 服务异常: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	fmt.Println("\n  StudyHub stopped.")
}

func seedLLMFromEnv(store *Store) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cur, err := store.GetLLMSettings(ctx)
	if err != nil || cur.Model != "" || cur.APIKey != "" {
		return
	}
	model := strings.TrimSpace(os.Getenv("STUDYHUB_LLM_MODEL"))
	key := strings.TrimSpace(os.Getenv("STUDYHUB_LLM_API_KEY"))
	if model == "" || key == "" {
		return
	}
	cfg := LLMSettings{
		Format:  strings.ToLower(envOr("STUDYHUB_LLM_FORMAT", "openai")),
		BaseURL: strings.TrimSpace(os.Getenv("STUDYHUB_LLM_BASE_URL")),
		Model:   model,
		APIKey:  key,
	}
	if err := store.SaveLLMSettings(ctx, cfg); err == nil {
		log.Printf("已从环境变量载入 AI 模型配置")
	}
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "ok", "version": s.cfg.Version,
			"demo_mode": s.cfg.DemoMode, "daily_token_limit": s.cfg.DailyTokenLimit,
		})
	})

	mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("PATCH /api/me", s.auth(s.handleUpdateMe))

	mux.HandleFunc("GET /api/plans", s.auth(s.handleListPlans))
	mux.HandleFunc("POST /api/plans", s.auth(s.handleCreatePlan))
	mux.HandleFunc("GET /api/plans/{id}", s.auth(s.handleGetPlan))
	mux.HandleFunc("PATCH /api/plans/{id}", s.auth(s.handleUpdatePlan))
	mux.HandleFunc("DELETE /api/plans/{id}", s.auth(s.handleDeletePlan))
	mux.HandleFunc("GET /api/plans/{id}/source", s.auth(s.handleGetPlanSource))
	mux.HandleFunc("POST /api/plans/{id}/outline", s.auth(s.handleOutline))
	mux.HandleFunc("GET /api/plans/{id}/resources", s.auth(s.handlePlanResources))
	mux.HandleFunc("POST /api/plans/{id}/research", s.auth(s.handlePlanResearch))
	mux.HandleFunc("POST /api/plans/{id}/deep-design", s.auth(s.handleDeepDesign))
	mux.HandleFunc("GET /api/plans/{id}/design-trace", s.auth(s.handleDesignTrace))

	mux.HandleFunc("GET /api/lessons/{id}", s.auth(s.handleGetLesson))
	mux.HandleFunc("POST /api/lessons/{id}/content", s.auth(s.handleLessonContent))
	mux.HandleFunc("POST /api/lessons/{id}/complete", s.auth(s.handleCompleteLesson))
	mux.HandleFunc("GET /api/lessons/{id}/quiz", s.auth(s.handleGetQuiz))
	mux.HandleFunc("POST /api/lessons/{id}/quiz", s.auth(s.handleGenerateQuiz))
	mux.HandleFunc("POST /api/lessons/{id}/quiz/submit", s.auth(s.handleSubmitQuiz))
	mux.HandleFunc("GET /api/lessons/{id}/tutor", s.auth(s.handleTutorHistory))
	mux.HandleFunc("POST /api/lessons/{id}/tutor", s.auth(s.handleTutorStream))
	mux.HandleFunc("DELETE /api/lessons/{id}/tutor", s.auth(s.handleClearTutor))

	mux.HandleFunc("GET /api/reviews/due", s.auth(s.handleDueReviews))
	mux.HandleFunc("GET /api/reviews", s.auth(s.handleAllReviews))
	mux.HandleFunc("POST /api/reviews/{id}/grade", s.auth(s.handleGradeReview))
	mux.HandleFunc("GET /api/stats", s.auth(s.handleStats))
	mux.HandleFunc("GET /api/usage", s.auth(s.handleUsageSummary))

	mux.HandleFunc("GET /api/settings/llm", s.auth(s.handleGetLLMSettings))
	mux.HandleFunc("PUT /api/settings/llm", s.auth(s.handleSaveLLMSettings))
	mux.HandleFunc("POST /api/settings/llm/test", s.auth(s.handleTestLLM))
	mux.HandleFunc("GET /api/settings/search", s.auth(s.handleGetSearchSettings))
	mux.HandleFunc("PUT /api/settings/search", s.auth(s.handleSaveSearchSettings))
	mux.HandleFunc("POST /api/settings/search/test", s.auth(s.handleTestSearch))
	mux.HandleFunc("POST /api/folders/scan", s.auth(s.handleFolderScan))

	mux.HandleFunc("/", s.handleStatic)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		fail(w, http.StatusNotFound, "not_found", "接口不存在")
		return
	}
	p := path.Clean("/" + r.URL.Path)
	if p == "/" {
		p = "/index.html"
	}
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		http.Error(w, "前端资源缺失", http.StatusInternalServerError)
		return
	}
	name := strings.TrimPrefix(p, "/")
	data, err := fs.ReadFile(sub, name)
	if err != nil {
		// 前端为单页应用，未知路径回退到 index.html
		name = "index.html"
		data, err = fs.ReadFile(sub, name)
		if err != nil {
			http.Error(w, "前端资源缺失", http.StatusInternalServerError)
			return
		}
	}
	ct := contentType(name)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func contentType(name string) string {
	switch {
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		return "application/javascript; charset=utf-8"
	case strings.HasSuffix(name, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(name, ".png"):
		return "image/png"
	case strings.HasSuffix(name, ".ico"):
		return "image/x-icon"
	case strings.HasSuffix(name, ".json"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(name, ".webmanifest"):
		return "application/manifest+json; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			return
		}
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, rec.status, time.Since(start).Round(time.Millisecond))
	})
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("处理 %s %s 时发生异常: %v", r.Method, r.URL.Path, rec)
				fail(w, http.StatusInternalServerError, "server_error", "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
