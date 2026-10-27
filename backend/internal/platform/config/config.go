// Package config は環境変数から設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// 写真・動画の置き場所（STORAGE_BACKEND）。
const (
	StorageLocal = "local" // 手元の開発用（backend/.local-media）。既定
	StorageGCS   = "gcs"   // 本番用（Cloud Storage）
)

type Config struct {
	Port              string
	DatabaseURL       string
	AllowedOrigins    []string
	FirebaseProjectID string

	StorageBackend string // StorageLocal か StorageGCS
	GCSBucket      string // STORAGE_BACKEND=gcs のときのバケット名
	LocalMediaDir  string // STORAGE_BACKEND=local のときにファイルを置くフォルダ
	PublicBaseURL  string // このサーバーの URL。local のときのアップロード先・表示用 URL に使う
}

// Load は環境変数を読む。DB とログインの確認がないと何もできないので、足りなければ起動時にエラーで止める。
func Load() (Config, error) {
	port := getEnv("PORT", "8080") // Cloud Run は PORT を渡してくる
	cfg := Config{
		Port:           port,
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		AllowedOrigins: splitComma(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),
		// ID トークンが「このプロジェクト向けに発行されたものか」を確かめるのに使う（秘密の値ではない）
		FirebaseProjectID: os.Getenv("FIREBASE_PROJECT_ID"),

		StorageBackend: getEnv("STORAGE_BACKEND", StorageLocal),
		GCSBucket:      os.Getenv("GCS_BUCKET"),
		LocalMediaDir:  getEnv("LOCAL_MEDIA_DIR", ".local-media"),
		PublicBaseURL:  strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:"+port), "/"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.FirebaseProjectID == "" {
		return Config{}, errors.New("FIREBASE_PROJECT_ID is required")
	}
	if err := checkStorage(cfg, os.Getenv("K_SERVICE")); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// checkStorage は写真の置き場所の設定を確かめる。
// kService は Cloud Run が自動で入れる環境変数 K_SERVICE（サービス名）。これがあれば Cloud Run の上で動いている。
func checkStorage(cfg Config, kService string) error {
	switch cfg.StorageBackend {
	case StorageLocal:
		// Cloud Run のディスクはインスタンスが止まると消え、台数が増えると共有もされない。
		// 本番で間違って local のまま動くと写真が消えるので、起動を止める。
		if kService != "" {
			return errors.New("STORAGE_BACKEND=local cannot be used on Cloud Run; set STORAGE_BACKEND=gcs and GCS_BUCKET")
		}
	case StorageGCS:
		if cfg.GCSBucket == "" {
			return errors.New("GCS_BUCKET is required when STORAGE_BACKEND=gcs")
		}
	default:
		return fmt.Errorf("STORAGE_BACKEND must be %q or %q, got %q", StorageLocal, StorageGCS, cfg.StorageBackend)
	}
	return nil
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
