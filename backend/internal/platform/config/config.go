// Package config は環境変数から設定を読み込む。
package config

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	Port           string
	DatabaseURL    string
	AllowedOrigins []string
}

// Load は環境変数を読む。DATABASE_URL がないと何もできないので、起動時にエラーで止める。
func Load() (Config, error) {
	cfg := Config{
		Port:           getEnv("PORT", "8080"), // Cloud Run は PORT を渡してくる
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		AllowedOrigins: splitComma(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func splitComma(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
