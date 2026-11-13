// Package config は環境変数から設定を読み込む。
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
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

	// AI（Vertex AI の Gemini）。GoogleCloudProject が空なら AI を使わずに起動し、AI の API は 502 を返す
	// （AI を使わない作業なら、gcloud の準備なしで手元で動かせるように）。
	GoogleCloudProject     string // GCP のプロジェクト ID
	GoogleCloudLocation    string // GCP のリージョン（既定 asia-northeast1）
	GeminiLocation         string // Gemini を最初に呼ぶリージョン（既定 global。2026-11-14 に東京が 20 秒固まって 500 を返し続けたため）
	GeminiModel            string // 使うモデル（既定 DefaultGeminiModel）
	GeminiFallbackLocation string // やり直し用のリージョン（既定 asia-northeast1。空ならやり直しも同じリージョン）

	// 内部ジョブ（Cloud Scheduler から呼ぶ API）を呼んでよい相手。空なら手元では誰でも呼べ、Cloud Run の上では全部断る
	JobAudience     string // Cloud Scheduler が付ける ID トークンの宛先（このサーバーの URL）
	JobInvokerEmail string // 呼んでよいサービスアカウントのメール
	OnCloudRun      bool   // Cloud Run の上で動いているか（K_SERVICE がある）

	// WebSocket（需要のリアルタイム表示）の費用の見張り。0 なら realtime の既定値（200 本・10 分・270 秒）
	WSMaxConns    int           // WS_MAX_CONNS：1 サーバーの接続の上限
	WSIdleTimeout time.Duration // WS_IDLE_TIMEOUT：subscribe・ping がないと切る時間（例 10m）
	WSMaxLifetime time.Duration // WS_MAX_LIFETIME：1 接続の最長（Cloud Run のリクエストのタイムアウトより短く。例 270s）
}

// DefaultGeminiModel は既定の Gemini のモデル。2026-10 にこのプロジェクトの asia-northeast1（東京）で
// 実際に呼べることを確かめた Flash の安定版（-preview の付かないもの）。
const DefaultGeminiModel = "gemini-3.5-flash"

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

		GoogleCloudProject:     os.Getenv("GOOGLE_CLOUD_PROJECT"),
		GoogleCloudLocation:    getEnv("GOOGLE_CLOUD_LOCATION", "asia-northeast1"),
		GeminiModel:            getEnv("GEMINI_MODEL", DefaultGeminiModel),
		GeminiLocation:         getEnv("GEMINI_LOCATION", "global"),
		GeminiFallbackLocation: lookupEnv("GEMINI_FALLBACK_LOCATION", "asia-northeast1"),

		JobAudience:     os.Getenv("JOB_AUDIENCE"),
		JobInvokerEmail: os.Getenv("JOB_INVOKER_EMAIL"),
		OnCloudRun:      os.Getenv("K_SERVICE") != "",

		WSMaxConns:    envInt("WS_MAX_CONNS"),
		WSIdleTimeout: envDuration("WS_IDLE_TIMEOUT"),
		WSMaxLifetime: envDuration("WS_MAX_LIFETIME"),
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

// lookupEnv は、設定されていなければ fallback、設定されていて空なら空を返す（空で「使わない」を表すため）。
func lookupEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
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

// envInt は整数の環境変数（ないか読めなければ 0 = 既定値を使う）。
func envInt(key string) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// envDuration は「10m」「270s」のような環境変数（ないか読めなければ 0 = 既定値を使う）。
func envDuration(key string) time.Duration {
	d, err := time.ParseDuration(os.Getenv(key))
	if err != nil || d < 0 {
		return 0
	}
	return d
}
