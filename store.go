package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool *pgxpool.Pool
}

func openStore(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("解析数据库连接串失败: %w", err)
	}
	if err := ensureDatabase(ctx, cfg); err != nil {
		return nil, err
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("数据库无响应: %w", err)
	}
	s := &Store{pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.seedResources(ctx); err != nil {
		log.Printf("加载精选学习资源失败（不影响启动）: %v", err)
	}
	return s, nil
}

// ensureDatabase 在目标库不存在时自动创建，让首次启动无需手工建库。
func ensureDatabase(ctx context.Context, cfg *pgx.ConnConfig) error {
	adminCfg := cfg.Copy()
	adminCfg.Database = "postgres"
	conn, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		return fmt.Errorf("连接 PostgreSQL 失败: %w", err)
	}
	defer conn.Close(ctx)

	var exists bool
	if err := conn.QueryRow(ctx, "select exists(select 1 from pg_database where datname=$1)", cfg.Database).Scan(&exists); err != nil {
		return fmt.Errorf("检查数据库失败: %w", err)
	}
	if exists {
		return nil
	}
	quoted := `"` + strings.ReplaceAll(cfg.Database, `"`, `""`) + `"`
	if _, err := conn.Exec(ctx, "create database "+quoted); err != nil {
		return fmt.Errorf("自动创建数据库 %s 失败: %w", cfg.Database, err)
	}
	return nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	mrr := conn.Conn().PgConn().Exec(ctx, schemaSQL)
	if _, err := mrr.ReadAll(); err != nil {
		return fmt.Errorf("初始化数据库结构失败: %w", err)
	}
	return nil
}

// ---------- 数据模型 ----------

type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type Plan struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"-"`
	Topic         string    `json:"topic"`
	Goal          string    `json:"goal"`
	Level         string    `json:"level"`
	Style         string    `json:"style"`
	PrereqMode    string    `json:"prereq_mode"`
	Prerequisites string    `json:"prerequisites"`
	DailyMinutes  int       `json:"daily_minutes"`
	Summary       string    `json:"summary"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	TotalLessons  int       `json:"total_lessons"`
	DoneLessons   int       `json:"done_lessons"`
	UsageTokens   int64     `json:"usage_tokens"`
	SourceChars   int       `json:"source_chars"`
	SourcePreview string    `json:"source_preview"`
	SourcePath    string    `json:"source_path"`
	FolderChars   int       `json:"folder_chars"`
	FolderFiles   int       `json:"folder_files"`
	DesignNotes   string    `json:"design_notes"`
	DesignRunID   int64     `json:"design_run_id"`
}

type Lesson struct {
	ID           int64      `json:"id"`
	PlanID       int64      `json:"plan_id"`
	ModuleID     int64      `json:"module_id"`
	Position     int        `json:"position"`
	Title        string     `json:"title"`
	Objective    string     `json:"objective"`
	Why          string     `json:"why"`
	KeyConcepts  string     `json:"key_concepts"`
	Assessment   string     `json:"assessment"`
	SourceRefs   string     `json:"source_refs"`
	Content      string     `json:"content,omitempty"`
	Status       string     `json:"status"`
	ModuleTitle  string     `json:"module_title,omitempty"`
	Keywords     string     `json:"keywords,omitempty"`
	Mastery      string     `json:"mastery,omitempty"`
	ReviewDue    int        `json:"review_due"`
	ReviewReps   int        `json:"review_reps"`
	QuizAttempts int        `json:"quiz_attempts"`
	QuizAccuracy float64    `json:"quiz_accuracy"`
	CompletedAt  *time.Time `json:"completed_at,omitempty"`
}

type Module struct {
	ID        int64    `json:"id"`
	PlanID    int64    `json:"plan_id"`
	Position  int      `json:"position"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Objective string   `json:"objective"`
	Why       string   `json:"why"`
	Lessons   []Lesson `json:"lessons"`
}

type AgentRun struct {
	ID          int64      `json:"id"`
	PlanID      int64      `json:"plan_id"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	Model       string     `json:"model"`
	TotalTokens int        `json:"total_tokens"`
	Error       string     `json:"error"`
	DesignNotes string     `json:"design_notes"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

type AgentStep struct {
	ID        int64     `json:"id"`
	RunID     int64     `json:"run_id"`
	Seq       int       `json:"seq"`
	Phase     string    `json:"phase"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Detail    string    `json:"detail"`
	Tokens    int       `json:"tokens"`
	CreatedAt time.Time `json:"created_at"`
}

type AgentTrace struct {
	Run   *AgentRun   `json:"run"`
	Steps []AgentStep `json:"steps"`
}

type PlanDetail struct {
	Plan
	Modules []Module `json:"modules"`
}

type Question struct {
	ID          int64    `json:"id"`
	Position    int      `json:"position"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Answer      int      `json:"answer"`
	Explanation string   `json:"explanation"`
}

type Review struct {
	ID           int64     `json:"id"`
	PlanID       int64     `json:"plan_id"`
	LessonID     int64     `json:"lesson_id"`
	Concept      string    `json:"concept"`
	Detail       string    `json:"detail"`
	Ease         float64   `json:"ease"`
	IntervalDays int       `json:"interval_days"`
	Reps         int       `json:"reps"`
	Lapses       int       `json:"lapses"`
	DueAt        time.Time `json:"due_at"`
	LastResult   string    `json:"last_result"`
	PlanTopic    string    `json:"plan_topic"`
	LessonTitle  string    `json:"lesson_title"`
}

type TutorMessage struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type LLMSettings struct {
	Format  string `json:"format"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
}

func (l LLMSettings) Configured() bool {
	if strings.TrimSpace(l.Model) == "" {
		return false
	}
	if strings.TrimSpace(l.APIKey) != "" {
		return true
	}
	// 本地推理服务通常不需要 API Key
	b := strings.ToLower(strings.TrimSpace(l.BaseURL))
	return strings.Contains(b, "127.0.0.1") || strings.Contains(b, "localhost")
}

type SearchSettings struct {
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
	BaseURL  string `json:"base_url"`
	Proxy    string `json:"proxy"`
}

func (s SearchSettings) Configured() bool {
	switch s.Provider {
	case "", "off":
		return false
	case "bing":
		return true
	case "searxng":
		return s.BaseURL != ""
	default:
		return s.APIKey != ""
	}
}

type WebResource struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Snippet   string    `json:"snippet"`
	Query     string    `json:"query"`
	Provider  string    `json:"provider"`
	CreatedAt time.Time `json:"created_at"`
}

type FolderScanResult struct {
	Path      string `json:"path"`
	Text      string `json:"text"`
	Files     int    `json:"files"`
	Chars     int    `json:"chars"`
	Truncated bool   `json:"truncated"`
	Skipped   string `json:"skipped"`
}

type PlanInput struct {
	Topic         string
	Goal          string
	Level         string
	Style         string
	PrereqMode    string
	Prerequisites string
	SourceText    string
	SourcePath    string
	FolderText    string
	FolderFiles   int
	DailyMinutes  int
}

type Resource struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Provider    string   `json:"provider"`
	Kind        string   `json:"kind"`
	Description string   `json:"description"`
	Language    string   `json:"language"`
	Level       string   `json:"level"`
	Style       string   `json:"style"`
	Tags        []string `json:"tags"`
}

type UsageTotals struct {
	TotalTokens      int64 `json:"total_tokens"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	Calls            int64 `json:"calls"`
	EstimatedCalls   int64 `json:"estimated_calls"`
}

type UsageBreakdown struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Tokens int64  `json:"tokens"`
	Calls  int64  `json:"calls"`
}

type UsageDaily struct {
	Date   string `json:"date"`
	Tokens int64  `json:"tokens"`
	Calls  int64  `json:"calls"`
}

type UsageRecord struct {
	ID               int64     `json:"id"`
	Model            string    `json:"model"`
	Purpose          string    `json:"purpose"`
	PlanID           int64     `json:"plan_id"`
	PlanTopic        string    `json:"plan_topic"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	Estimated        bool      `json:"estimated"`
	CreatedAt        time.Time `json:"created_at"`
}

type UsageSummary struct {
	Totals    UsageTotals      `json:"totals"`
	ByModel   []UsageBreakdown `json:"by_model"`
	ByPlan    []UsageBreakdown `json:"by_plan"`
	ByPurpose []UsageBreakdown `json:"by_purpose"`
	Daily     []UsageDaily     `json:"daily"`
	Recent    []UsageRecord    `json:"recent"`
}

type Stats struct {
	Plans        int          `json:"plans"`
	LessonsDone  int          `json:"lessons_done"`
	DueReviews   int          `json:"due_reviews"`
	StreakDays   int          `json:"streak_days"`
	QuizAccuracy float64      `json:"quiz_accuracy"`
	Week         []DayStat    `json:"week"`
	Recent       []RecentItem `json:"recent"`
}

type DayStat struct {
	Date  string `json:"date"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type RecentItem struct {
	Kind     string    `json:"kind"`
	Detail   string    `json:"detail"`
	At       time.Time `json:"at"`
	PlanID   int64     `json:"plan_id"`
	PlanName string    `json:"plan_name"`
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS users (
  id BIGSERIAL PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);

CREATE TABLE IF NOT EXISTS app_settings (
  id INT PRIMARY KEY CHECK (id = 1),
  llm_format TEXT NOT NULL DEFAULT 'openai',
  base_url TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  api_key TEXT NOT NULL DEFAULT '',
  search_provider TEXT NOT NULL DEFAULT 'bing',
  search_api_key TEXT NOT NULL DEFAULT '',
  search_base_url TEXT NOT NULL DEFAULT '',
  search_proxy TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO app_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS plans (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  topic TEXT NOT NULL,
  goal TEXT NOT NULL DEFAULT '',
  level TEXT NOT NULL DEFAULT '入门',
  daily_minutes INT NOT NULL DEFAULT 30,
  summary TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_plans_user ON plans(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS modules (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  position INT NOT NULL,
  title TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_modules_plan ON modules(plan_id, position);

CREATE TABLE IF NOT EXISTS lessons (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  module_id BIGINT NOT NULL REFERENCES modules(id) ON DELETE CASCADE,
  position INT NOT NULL,
  title TEXT NOT NULL,
  objective TEXT NOT NULL DEFAULT '',
  content_md TEXT NOT NULL DEFAULT '',
  keywords TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'todo',
  completed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_lessons_plan ON lessons(plan_id, position);
CREATE INDEX IF NOT EXISTS idx_lessons_module ON lessons(module_id, position);

CREATE TABLE IF NOT EXISTS quiz_questions (
  id BIGSERIAL PRIMARY KEY,
  lesson_id BIGINT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
  position INT NOT NULL,
  question TEXT NOT NULL,
  options JSONB NOT NULL,
  answer INT NOT NULL,
  explanation TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_questions_lesson ON quiz_questions(lesson_id, position);

CREATE TABLE IF NOT EXISTS quiz_attempts (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  lesson_id BIGINT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
  score INT NOT NULL,
  total INT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS quiz_answers (
  id BIGSERIAL PRIMARY KEY,
  attempt_id BIGINT NOT NULL REFERENCES quiz_attempts(id) ON DELETE CASCADE,
  question_id BIGINT NOT NULL,
  choice INT NOT NULL,
  correct BOOLEAN NOT NULL
);

CREATE TABLE IF NOT EXISTS reviews (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  lesson_id BIGINT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
  concept TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT '',
  ease DOUBLE PRECISION NOT NULL DEFAULT 2.5,
  interval_days INT NOT NULL DEFAULT 1,
  reps INT NOT NULL DEFAULT 0,
  lapses INT NOT NULL DEFAULT 0,
  due_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_result TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_reviews_due ON reviews(user_id, due_at);
CREATE UNIQUE INDEX IF NOT EXISTS uq_reviews_lesson_concept ON reviews(lesson_id, concept);

CREATE TABLE IF NOT EXISTS tutor_messages (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  lesson_id BIGINT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
  role TEXT NOT NULL,
  content TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_tutor_lesson ON tutor_messages(lesson_id, id);

CREATE TABLE IF NOT EXISTS activity (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT '',
  plan_id BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_activity_user ON activity(user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS resources (
  id BIGSERIAL PRIMARY KEY,
  title TEXT NOT NULL,
  url TEXT NOT NULL UNIQUE,
  provider TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT '课程',
  description TEXT NOT NULL DEFAULT '',
  language TEXT NOT NULL DEFAULT '中文',
  level TEXT NOT NULL DEFAULT '通用',
  style TEXT NOT NULL DEFAULT '通用',
  tags TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS llm_usage (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id BIGINT NOT NULL DEFAULT 0,
  lesson_id BIGINT NOT NULL DEFAULT 0,
  plan_topic TEXT NOT NULL DEFAULT '',
  purpose TEXT NOT NULL DEFAULT '',
  format TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  prompt_tokens INT NOT NULL DEFAULT 0,
  completion_tokens INT NOT NULL DEFAULT 0,
  total_tokens INT NOT NULL DEFAULT 0,
  estimated BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_usage_user ON llm_usage(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_usage_plan ON llm_usage(plan_id);

ALTER TABLE plans ADD COLUMN IF NOT EXISTS style TEXT NOT NULL DEFAULT '平衡';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS prereq_mode TEXT NOT NULL DEFAULT 'auto';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS prerequisites TEXT NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS source_text TEXT NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS source_path TEXT NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS folder_text TEXT NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS folder_files INT NOT NULL DEFAULT 0;
ALTER TABLE plans ADD COLUMN IF NOT EXISTS design_notes TEXT NOT NULL DEFAULT '';
ALTER TABLE plans ADD COLUMN IF NOT EXISTS design_run_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE modules ADD COLUMN IF NOT EXISTS objective TEXT NOT NULL DEFAULT '';
ALTER TABLE modules ADD COLUMN IF NOT EXISTS why TEXT NOT NULL DEFAULT '';
ALTER TABLE lessons ADD COLUMN IF NOT EXISTS why TEXT NOT NULL DEFAULT '';
ALTER TABLE lessons ADD COLUMN IF NOT EXISTS key_concepts TEXT NOT NULL DEFAULT '';
ALTER TABLE lessons ADD COLUMN IF NOT EXISTS assessment TEXT NOT NULL DEFAULT '';
ALTER TABLE lessons ADD COLUMN IF NOT EXISTS source_refs TEXT NOT NULL DEFAULT '';
ALTER TABLE app_settings ADD COLUMN IF NOT EXISTS search_provider TEXT NOT NULL DEFAULT 'bing';
ALTER TABLE app_settings ADD COLUMN IF NOT EXISTS search_api_key TEXT NOT NULL DEFAULT '';
ALTER TABLE app_settings ADD COLUMN IF NOT EXISTS search_base_url TEXT NOT NULL DEFAULT '';
ALTER TABLE app_settings ADD COLUMN IF NOT EXISTS search_proxy TEXT NOT NULL DEFAULT '';
ALTER TABLE lessons ADD COLUMN IF NOT EXISTS keywords TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS plan_web_resources (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  url TEXT NOT NULL,
  snippet TEXT NOT NULL DEFAULT '',
  query TEXT NOT NULL DEFAULT '',
  provider TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(plan_id, url)
);
CREATE INDEX IF NOT EXISTS idx_plan_web_resources_plan ON plan_web_resources(plan_id, id);

CREATE TABLE IF NOT EXISTS agent_runs (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  plan_id BIGINT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
  kind TEXT NOT NULL DEFAULT 'deep_design',
  status TEXT NOT NULL DEFAULT 'running',
  model TEXT NOT NULL DEFAULT '',
  total_tokens INT NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  design_notes TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_agent_runs_running ON agent_runs(plan_id) WHERE status='running';
CREATE INDEX IF NOT EXISTS idx_agent_runs_plan ON agent_runs(plan_id, id DESC);

CREATE TABLE IF NOT EXISTS agent_steps (
  id BIGSERIAL PRIMARY KEY,
  run_id BIGINT NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
  seq INT NOT NULL,
  phase TEXT NOT NULL,
  title TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'done',
  detail TEXT NOT NULL DEFAULT '',
  tokens INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_agent_steps_run ON agent_steps(run_id, seq);

UPDATE agent_runs SET status='failed', error='服务重启，运行中断', finished_at=now()
WHERE status='running';
`
