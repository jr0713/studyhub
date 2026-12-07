package main

import (
	"context"
)

func (s *Store) GetSearchSettings(ctx context.Context) (SearchSettings, error) {
	var cfg SearchSettings
	err := s.pool.QueryRow(ctx,
		`SELECT search_provider, search_api_key, search_base_url, search_proxy
		 FROM app_settings WHERE id=1`).
		Scan(&cfg.Provider, &cfg.APIKey, &cfg.BaseURL, &cfg.Proxy)
	if cfg.Provider == "" {
		cfg.Provider = "bing"
	}
	return cfg, err
}

func (s *Store) SaveSearchSettings(ctx context.Context, cfg SearchSettings) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE app_settings SET search_provider=$1, search_api_key=$2,
		 search_base_url=$3, search_proxy=$4, updated_at=now() WHERE id=1`,
		cfg.Provider, cfg.APIKey, cfg.BaseURL, cfg.Proxy)
	return err
}

func (s *Store) ReplaceWebResources(ctx context.Context, planID int64, results []SearchResult) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM plan_web_resources WHERE plan_id=$1`, planID); err != nil {
		return err
	}
	for _, r := range results {
		if r.URL == "" || r.Title == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO plan_web_resources (plan_id, title, url, snippet, query, provider)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (plan_id, url) DO NOTHING`,
			planID, r.Title, r.URL, r.Snippet, r.Query, r.Provider); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListWebResources(ctx context.Context, planID int64) ([]WebResource, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, url, snippet, query, provider, created_at
		FROM plan_web_resources WHERE plan_id=$1 ORDER BY id`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebResource{}
	for rows.Next() {
		var w WebResource
		if err := rows.Scan(&w.ID, &w.Title, &w.URL, &w.Snippet, &w.Query, &w.Provider, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
