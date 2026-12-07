package main

import (
	"context"
	"strconv"
)

func (s *Store) RecordLLMUsage(ctx context.Context, userID, planID, lessonID int64, planTopic, purpose, format, model string, promptTokens, completionTokens, totalTokens int, estimated bool) {
	if userID <= 0 {
		return
	}
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO llm_usage (user_id, plan_id, lesson_id, plan_topic, purpose, format, model,
		                       prompt_tokens, completion_tokens, total_tokens, estimated)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		userID, planID, lessonID, planTopic, purpose, format, model,
		promptTokens, completionTokens, totalTokens, estimated)
}

func (s *Store) UserTokensToday(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(total_tokens), 0)
		FROM llm_usage
		WHERE user_id = $1 AND created_at >= date_trunc('day', now())`, userID).Scan(&n)
	return n, err
}

func (s *Store) UsageSummary(ctx context.Context, userID int64) (*UsageSummary, error) {
	out := &UsageSummary{
		ByModel:   []UsageBreakdown{},
		ByPlan:    []UsageBreakdown{},
		ByPurpose: []UsageBreakdown{},
		Daily:     []UsageDaily{},
		Recent:    []UsageRecord{},
	}
	err := s.pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(sum(total_tokens),0), COALESCE(sum(prompt_tokens),0),
		       COALESCE(sum(completion_tokens),0), count(*) FILTER (WHERE estimated)
		FROM llm_usage WHERE user_id = $1`, userID,
	).Scan(&out.Totals.Calls, &out.Totals.TotalTokens, &out.Totals.PromptTokens,
		&out.Totals.CompletionTokens, &out.Totals.EstimatedCalls)
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(model,''), '未记录模型'), sum(total_tokens), count(*)
		FROM llm_usage WHERE user_id = $1
		GROUP BY 1 ORDER BY 2 DESC LIMIT 20`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b UsageBreakdown
		if err := rows.Scan(&b.Label, &b.Tokens, &b.Calls); err != nil {
			rows.Close()
			return nil, err
		}
		b.Key = b.Label
		out.ByModel = append(out.ByModel, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT plan_id, COALESCE(NULLIF(plan_topic,''), '未关联学习计划'), sum(total_tokens), count(*)
		FROM llm_usage WHERE user_id = $1
		GROUP BY plan_id, 2 ORDER BY 3 DESC LIMIT 30`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var planID int64
		var b UsageBreakdown
		if err := rows.Scan(&planID, &b.Label, &b.Tokens, &b.Calls); err != nil {
			rows.Close()
			return nil, err
		}
		if planID > 0 {
			b.Key = strconv.FormatInt(planID, 10)
		}
		out.ByPlan = append(out.ByPlan, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(purpose,''), 'unknown'), sum(total_tokens), count(*)
		FROM llm_usage WHERE user_id = $1
		GROUP BY 1 ORDER BY 2 DESC`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b UsageBreakdown
		if err := rows.Scan(&b.Key, &b.Tokens, &b.Calls); err != nil {
			rows.Close()
			return nil, err
		}
		b.Label = usagePurposeLabel(b.Key)
		out.ByPurpose = append(out.ByPurpose, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT to_char(created_at, 'YYYY-MM-DD'), sum(total_tokens), count(*)
		FROM llm_usage
		WHERE user_id = $1 AND created_at > now() - interval '30 days'
		GROUP BY 1 ORDER BY 1`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d UsageDaily
		if err := rows.Scan(&d.Date, &d.Tokens, &d.Calls); err != nil {
			rows.Close()
			return nil, err
		}
		out.Daily = append(out.Daily, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT id, COALESCE(NULLIF(model,''), '未记录模型'), purpose, plan_id, plan_topic,
		       prompt_tokens, completion_tokens, total_tokens, estimated, created_at
		FROM llm_usage WHERE user_id = $1 ORDER BY id DESC LIMIT 40`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r UsageRecord
		if err := rows.Scan(&r.ID, &r.Model, &r.Purpose, &r.PlanID, &r.PlanTopic,
			&r.PromptTokens, &r.CompletionTokens, &r.TotalTokens, &r.Estimated, &r.CreatedAt); err != nil {
			return nil, err
		}
		out.Recent = append(out.Recent, r)
	}
	return out, rows.Err()
}

func usagePurposeLabel(k string) string {
	switch k {
	case "outline":
		return "课程大纲"
	case "lesson_content":
		return "课时讲义"
	case "quiz":
		return "练习生成"
	case "tutor":
		return "AI 辅导"
	case "test":
		return "连接测试"
	case "deep_analysis":
		return "深度分析"
	case "deep_concept_map":
		return "概念建模"
	case "deep_draft":
		return "路线起草"
	case "deep_critique":
		return "自我评审"
	case "deep_revise":
		return "路线修订"
	default:
		return k
	}
}
