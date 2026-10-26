// main.go は設定を読み、部品を組み立てて（依存性の注入）、サーバーを起動するだけ。
// 業務のルールは internal/ の各モジュールに置く（docs/architecture.md）。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/config"
	"github.com/uttc-hackathon/backend/internal/platform/database"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

func main() {
	// Cloud Run のログ画面で項目ごとに検索できるように、JSON 形式でログを出す
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	// Ctrl+C や Cloud Run の停止の合図（SIGTERM）を受けたら、処理中のリクエストを終えてから止まる
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// 部品の組み立て：repository（DB）→ usecase（ルール）→ handler（HTTP）
	itemHandler := item.NewHandler(item.NewUsecase(item.NewRepository(pool)))
	demandHandler := demand.NewHandler(demand.NewUsecase(demand.NewRepository(pool)))

	// このサーバーにある API の一覧
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", httpx.Health(pool))
	mux.HandleFunc("GET /api/items", itemHandler.List)
	mux.HandleFunc("GET /api/demand/rankings", demandHandler.Rankings)
	// TODO(認証): デプロイ前に Cloud Scheduler の OIDC トークン確認で守る（いまは誰でも呼べる）
	mux.HandleFunc("POST /api/internal/jobs/refresh-demand", demandHandler.RefreshSnapshot)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpx.Logging(httpx.CORS(cfg.AllowedOrigins)(mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	slog.Info("listening", "port", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
