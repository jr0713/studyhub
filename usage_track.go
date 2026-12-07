package main

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

type usageContext struct {
	UserID    int64
	PlanID    int64
	LessonID  int64
	PlanTopic string
	Purpose   string
}

type usageCtxKey struct{}

func withUsageContext(ctx context.Context, u usageContext) context.Context {
	return context.WithValue(ctx, usageCtxKey{}, u)
}

func usageFromContext(ctx context.Context) (usageContext, bool) {
	u, ok := ctx.Value(usageCtxKey{}).(usageContext)
	return u, ok
}

type usageLedger struct {
	Prompt     int `json:"prompt"`
	Completion int `json:"completion"`
	Total      int `json:"total"`
	Calls      int `json:"calls"`
}

type usageLedgerKey struct{}

func withUsageLedger(ctx context.Context, l *usageLedger) context.Context {
	return context.WithValue(ctx, usageLedgerKey{}, l)
}

func ledgerFromContext(ctx context.Context) *usageLedger {
	l, _ := ctx.Value(usageLedgerKey{}).(*usageLedger)
	return l
}

type LLMUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Estimated        bool
}

// estimateTokens 在模型服务未返回 usage 时做保守估算。
func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	ascii, other := 0, 0
	for _, r := range s {
		if r < 128 {
			ascii++
		} else {
			other++
		}
	}
	tokens := int(math.Ceil(float64(ascii)/4.0 + float64(other)*0.75))
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

func (s *Server) checkTokenBudget(ctx context.Context) error {
	if s.cfg.DailyTokenLimit <= 0 {
		return nil
	}
	uc, ok := usageFromContext(ctx)
	if !ok || uc.UserID <= 0 {
		return nil
	}
	used, err := s.store.UserTokensToday(ctx, uc.UserID)
	if err != nil {
		return nil
	}
	if used >= s.cfg.DailyTokenLimit {
		return fmt.Errorf("今日 AI 用量已达上限（%d tokens），请明天再试", s.cfg.DailyTokenLimit)
	}
	return nil
}

func (s *Server) recordLLMUsage(ctx context.Context, cfg LLMSettings, promptText, completionText string, actual *LLMUsage) {
	uc, ok := usageFromContext(ctx)
	if !ok || uc.UserID <= 0 {
		return
	}
	prompt := estimateTokens(promptText)
	completion := estimateTokens(completionText)
	total := prompt + completion
	estimated := true
	if actual != nil && actual.TotalTokens > 0 {
		prompt = actual.PromptTokens
		completion = actual.CompletionTokens
		total = actual.TotalTokens
		estimated = actual.Estimated
	}
	if total <= 0 {
		return
	}
	if ledger := ledgerFromContext(ctx); ledger != nil {
		ledger.Prompt += prompt
		ledger.Completion += completion
		ledger.Total += total
		ledger.Calls++
	}
	format := strings.ToLower(strings.TrimSpace(cfg.Format))
	if format == "" {
		format = "openai"
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "未记录模型"
	}
	rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.store.RecordLLMUsage(rctx, uc.UserID, uc.PlanID, uc.LessonID, uc.PlanTopic, uc.Purpose,
		format, model, prompt, completion, total, estimated)
}
