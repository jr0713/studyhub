package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func (s *Store) CreateAgentRun(ctx context.Context, userID, planID int64, kind, model string) (*AgentRun, error) {
	var r AgentRun
	err := s.pool.QueryRow(ctx, `
		INSERT INTO agent_runs (user_id, plan_id, kind, status, model)
		VALUES ($1,$2,$3,'running',$4)
		RETURNING id, plan_id, kind, status, model, total_tokens, error, design_notes, created_at`,
		userID, planID, kind, model,
	).Scan(&r.ID, &r.PlanID, &r.Kind, &r.Status, &r.Model, &r.TotalTokens, &r.Error, &r.DesignNotes, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) AddAgentStep(ctx context.Context, runID int64, seq int, phase, title, status, detail string, tokens int) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO agent_steps (run_id, seq, phase, title, status, detail, tokens)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		runID, seq, phase, title, status, detail, tokens)
	return err
}

func (s *Store) FinishAgentRun(ctx context.Context, runID int64, status string, totalTokens int, errMsg, designNotes string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE agent_runs SET status=$2, total_tokens=$3, error=$4, design_notes=$5, finished_at=now()
		WHERE id=$1`, runID, status, totalTokens, errMsg, designNotes)
	return err
}

func (s *Store) SetPlanDesign(ctx context.Context, userID, planID, runID int64, notes string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE plans SET design_notes=$3, design_run_id=$4, updated_at=now()
		WHERE id=$1 AND user_id=$2`, planID, userID, notes, runID)
	return err
}

func (s *Store) LatestAgentTrace(ctx context.Context, userID, planID int64) (*AgentTrace, error) {
	var r AgentRun
	err := s.pool.QueryRow(ctx, `
		SELECT id, plan_id, kind, status, model, total_tokens, error, design_notes, created_at, finished_at
		FROM agent_runs WHERE plan_id=$1 AND user_id=$2 ORDER BY id DESC LIMIT 1`, planID, userID,
	).Scan(&r.ID, &r.PlanID, &r.Kind, &r.Status, &r.Model, &r.TotalTokens, &r.Error,
		&r.DesignNotes, &r.CreatedAt, &r.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, run_id, seq, phase, title, status, detail, tokens, created_at
		FROM agent_steps WHERE run_id=$1 ORDER BY seq`, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := []AgentStep{}
	for rows.Next() {
		var st AgentStep
		if err := rows.Scan(&st.ID, &st.RunID, &st.Seq, &st.Phase, &st.Title, &st.Status,
			&st.Detail, &st.Tokens, &st.CreatedAt); err != nil {
			return nil, err
		}
		steps = append(steps, st)
	}
	return &AgentTrace{Run: &r, Steps: steps}, rows.Err()
}
