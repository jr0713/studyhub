package main

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr            string
	DSN             string
	SecureCookies   bool
	Version         string
	DemoMode        bool
	DailyTokenLimit int
}

const defaultDSN = "postgres://studyhub@127.0.0.1:5433/studyhub?sslmode=disable"

func loadConfig() Config {
	cfg := Config{
		Addr:    envOr("STUDYHUB_ADDR", "127.0.0.1:18787"),
		DSN:     envOr("STUDYHUB_PG_DSN", defaultDSN),
		Version: "1.0.0",
	}
	if strings.EqualFold(os.Getenv("STUDYHUB_SECURE_COOKIES"), "1") ||
		strings.EqualFold(os.Getenv("STUDYHUB_SECURE_COOKIES"), "true") {
		cfg.SecureCookies = true
	}
	if v := strings.TrimSpace(os.Getenv("STUDYHUB_DEMO_MODE")); v == "1" || strings.EqualFold(v, "true") {
		cfg.DemoMode = true
	}
	if v := strings.TrimSpace(os.Getenv("STUDYHUB_DAILY_TOKEN_LIMIT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.DailyTokenLimit = n
		}
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
