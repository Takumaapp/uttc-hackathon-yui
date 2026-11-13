// main.go は設定を読み、部品を組み立てて（依存性の注入）、サーバーを起動するだけ。
// 業務のルールは internal/ の各モジュールに置く（docs/architecture.md）。
// 本番へは main に取り込むと GitHub Actions が自動で出す（.github/workflows/ci.yml。マイグレーションがあるときは手で出す。docs/deploy.md）。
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

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/ai"
	"github.com/uttc-hackathon/backend/internal/comment"
	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/dm"
	"github.com/uttc-hackathon/backend/internal/insight"
	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
	"github.com/uttc-hackathon/backend/internal/offer"
	"github.com/uttc-hackathon/backend/internal/pickup"
	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/config"
	"github.com/uttc-hackathon/backend/internal/platform/database"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
	"github.com/uttc-hackathon/backend/internal/realtime"
	"github.com/uttc-hackathon/backend/internal/transaction"
	"github.com/uttc-hackathon/backend/internal/user"
	"github.com/uttc-hackathon/backend/internal/wanted"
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

	// ログインの確認（Firebase の ID トークン）。Google の公開鍵だけで確かめるので、鍵ファイルはいらない
	verifier, err := auth.NewFirebaseVerifier(ctx, cfg.FirebaseProjectID)
	if err != nil {
		return err
	}
	requireAuth := auth.RequireAuth(verifier)   // 認証「○」：ログイン必須
	optionalAuth := auth.OptionalAuth(verifier) // 認証「△」：なくても使えるが、あると中身が変わる

	// 写真・動画の置き場所（手元は backend/.local-media、本番は Cloud Storage）
	store, localStore, err := openStorage(ctx, cfg)
	if err != nil {
		return err
	}

	// AI（Vertex AI の Gemini）。GOOGLE_CLOUD_PROJECT がなければ AI なしで起動する（AI の API は 502）
	gen, err := openGemini(ctx, cfg)
	if err != nil {
		return err
	}

	// 部品の組み立て：repository（DB）→ usecase（ルール）→ handler（HTTP）
	userUsecase := user.NewUsecase(user.NewRepository(pool))
	userHandler := user.NewHandler(userUsecase)
	aiRepo := ai.NewRepository(pool)
	// item は「uid → users.id」を user の usecase に、「AI の下書きのジョブが使えるか」を ai に頼む
	// （architecture.md「モジュール同士のきまり」）。ai は item を使うので、item には ai の小さな部品（JobChecker）だけを渡す
	itemRepo := item.NewRepository(pool)
	itemUsecase := item.NewUsecase(itemRepo, userUsecase, store, ai.NewJobChecker(aiRepo))
	itemHandler := item.NewHandler(itemUsecase)
	demandRepo := demand.NewRepository(pool)
	demandUsecase := demand.NewUsecase(demandRepo, userUsecase)
	// 「探している人」（出品フォーム・ホームの「あなた向けの需要」）も demand の repository で数える
	demandUsecase.UseSeekers(demandRepo)
	// さがすの検索候補（需要ランキング・3 人以上が入力した検索ワード・ブランド・カテゴリ。60 秒キャッシュ）
	demandUsecase.UseSuggest(demandRepo)
	demandUsecase.UseDemandIndex(demandRepo)
	// 売りどきアラート（需要の集計の定期ジョブの中で、このアプリで買った服を探している人が増えたら持ち主に知らせる）
	demandUsecase.UseSellTiming(notification.NewWriter(pool))
	// 見張りのサムネイル（写真の URL）
	demandUsecase.UseMedia(store)
	demandHandler := demand.NewHandler(demandUsecase)
	// 出品者の分析（自分の商品の閲覧・いいね・保存の日ごとの数と、ひとことアドバイス。探している人・価格のグラフは demand のきまりを使う）
	insightRepo := insight.NewRepository(pool)
	insightHandler := insight.NewHandler(insight.NewUsecase(insightRepo, userUsecase, demandRepo, demandUsecase, store))
	// 需要まわり：検索・いいね・保存・閲覧の需要ログは demand の Recorder に、キーワードの正規化は ai の Normalizer に頼む。
	// ai は item を使う（依存の向き ai → item）ので、item には後から小さなインターフェースとして渡す（UseDemand）
	normalizer := ai.NewNormalizer(aiRepo, gen)
	itemUsecase.UseDemand(item.DemandDeps{
		Recorder:   demand.NewRecorder(demandRepo, userUsecase),
		Normalizer: normalizer,
		Profiles:   userUsecase,
		Seekers:    demandRepo, // 商品ごとの「探している人」（一覧は 1 回の SQL）
	})
	normalizeHandler := ai.NewNormalizeHandler(normalizer, userUsecase)
	// 声で探す：1 回の Gemini で文字起こしと条件づくり。音声は保存せず、需要の記録は画面がふつうの検索を実行したときの 1 回だけ
	voiceHandler := ai.NewVoiceHandler(ai.NewVoiceSearcher(aiRepo, gen))
	aiHandler := ai.NewHandler(ai.NewUsecase(aiRepo, userUsecase, itemUsecase, store, gen))
	// 価格提案：材料は DB から読むだけ（読み取り専用の例外）、決めるのはルール、説明文だけ Gemini（ai_jobs に記録）
	priceHandler := ai.NewPriceHandler(ai.NewPriceAdvisor(aiRepo, userUsecase, gen))
	// 出品のときの「公式の情報をAIで調べる」：Gemini に Google 検索を使わせる（本物の Gemini の Client だけが Searcher を満たす。
	// AI なしの設定では nil のまま → 502）。DM の自動回答はウェブを検索しない（説明文に足された情報だけを使う）
	searcher, _ := gen.(gemini.Searcher)
	officialInfoHandler := ai.NewOfficialInfoHandler(ai.NewOfficialInfoFinder(aiRepo, userUsecase, itemUsecase, searcher))
	// 新品参考価格：同じ Searcher。呼んだ記録（ai_jobs）から出品の保存で値を読む（item.AIJobs.ReferencePriceFor）
	referencePriceHandler := ai.NewReferencePriceHandler(ai.NewReferencePriceFinder(aiRepo, userUsecase, itemUsecase, searcher))
	// 購入では「商品を sold にする（item）」「取引を作る」「通知を入れる（notification）」を 1 つの DB トランザクションで行う。
	// transaction の usecase がトランザクションを始め、item の repository（SellTo）と通知の Writer をその中で呼ぶ
	// （architecture.md「書き込みの例外」。依存の向きは transaction → item, notification）
	notifier := notification.NewWriter(pool)
	// 出品中の商品を値下げしたら、いいね・保存した人に知らせる（item → notification）
	itemUsecase.UseNotifier(notifier)
	offerRepo := offer.NewRepository(pool)
	txUsecase := transaction.NewUsecase(
		transaction.NewRepository(pool), itemRepo, userUsecase, notifier, store)
	// 値下げ交渉：承認済みの提案の値段で買う（購入の DB トランザクションの中で offer の Redeem を呼ぶ。依存の向きは transaction → offer）
	txUsecase.UseOffers(offerRepo)
	txHandler := transaction.NewHandler(txUsecase)
	// 値下げ交渉の提案・承認・お断り：offer の持ち物。通知は notification、需要ログ（price_offer）は demand の Recorder に頼む
	offerUsecase := offer.NewUsecase(offerRepo, userUsecase, notifier, store)
	offerUsecase.UseDemand(demand.NewRecorder(demandRepo, userUsecase))
	// 探している人にオファーを送る：受け取り手は demand の SeekerIDsForItem（CountSeekersForItems と同じ数え方）、通知は 1 回の SQL でまとめて入れる
	offerUsecase.UseSeekers(demandRepo, notifier)
	offerHandler := offer.NewHandler(offerUsecase)
	// DM：スレッドとメッセージは dm の持ち物。相手への通知は notification の Writer に頼む（依存の向きは dm → notification）
	// 買い手のメッセージには、商品のデータだけで答えられるときに AI が裏で答える（ai が dm.AutoAnswerer を満たす。依存の向きは ai → dm）
	dmUsecase := dm.NewUsecase(dm.NewRepository(pool), userUsecase, notifier, store)
	dmUsecase.UseAutoAnswer(ai.NewDMAnswerer(aiRepo, gen))
	dmHandler := dm.NewHandler(dmUsecase)
	// 公開の「質問・コメント」：コメントは comment の持ち物。通知は notification、需要ログ（comment）は demand の Recorder に頼む。
	// 投稿の前のチェックと AI の回答は ai が comment.AIChecker を満たす（依存の向きは ai → comment。DM と同じく
	// 商品のデータだけで答え、ウェブは検索しない）。どちらも投稿のリクエストの中で終える（応答のあとの goroutine は使わない）
	commentUsecase := comment.NewUsecase(comment.NewRepository(pool), userUsecase, notifier)
	commentUsecase.UseAI(ai.NewCommentReviewer(aiRepo, gen))
	commentUsecase.UseDemand(demand.NewRecorder(demandRepo, userUsecase))
	commentHandler := comment.NewHandler(commentUsecase)
	// 通知の一覧・未読数・既読：notifications の持ち主 notification が受け持つ（自分の通知だけ）
	notificationHandler := notification.NewHandler(notification.NewUsecase(notification.NewRepository(pool), userUsecase))
	// 「探してます」投稿：投稿は wanted の持ち物。需要ログ（wanted_post）は demand の Recorder、お知らせは notification に頼む。
	// 商品が新しく出品されたら、item が wanted に「合う投稿の書き手に知らせて」と頼む（依存の向きは wanted → item。UseWanted で渡す）
	wantedUsecase := wanted.NewUsecase(wanted.NewRepository(pool), userUsecase, notifier, demand.NewRecorder(demandRepo, userUsecase))
	itemUsecase.UseWanted(wantedUsecase)
	wantedHandler := wanted.NewHandler(wantedUsecase)

	// ホームの「ピックアップ」（需要から作る商品の行）と、出品者の「ピックアップに載せる」（PR 枠。デモのため無料）。
	// 需要の集計は demand の Rankings、探している人の数は CountSeekersForItems（依存の向きは pickup → demand）
	pickupHandler := pickup.NewHandler(pickup.NewUsecase(pickup.NewRepository(pool), demandUsecase, demandRepo, userUsecase, store))

	// 需要のリアルタイム表示：NOTIFY（demand の InsertEvent）を LISTEN して、購読中の画面にだけ「探している人」の言葉を送る。
	// 出品者の購読（seller:me）は、自分の出品中の商品（insight の一覧と同じ）を数える
	hub := realtime.NewHub(realtime.Config{
		MaxConns: cfg.WSMaxConns, IdleTimeout: cfg.WSIdleTimeout, MaxLifetime: cfg.WSMaxLifetime, AllowedOrigins: cfg.AllowedOrigins,
	}, demandRepo, func(ctx context.Context, uid string) ([]uuid.UUID, error) {
		seller, ok, err := userUsecase.UserIDByFirebaseUID(ctx, uid)
		if err != nil || !ok {
			return nil, err
		}
		rows, err := insightRepo.ListItems(ctx, seller)
		if err != nil {
			return nil, err
		}
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		return ids, nil
	})
	// このサーバーにある API の一覧（認証の列は api-design.md 2 章）
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", httpx.Health(pool))
	mux.Handle("POST /api/auth/register", requireAuth(http.HandlerFunc(userHandler.Register)))
	mux.Handle("GET /api/users/me", requireAuth(http.HandlerFunc(userHandler.GetMe)))
	mux.Handle("PATCH /api/users/me", requireAuth(http.HandlerFunc(userHandler.UpdateMe)))
	mux.Handle("PATCH /api/users/me/settings", requireAuth(http.HandlerFunc(userHandler.UpdateSettings)))
	mux.HandleFunc("GET /api/categories", itemHandler.Categories)
	mux.HandleFunc("GET /api/colors", itemHandler.Colors)
	mux.HandleFunc("GET /api/materials", itemHandler.Materials)
	mux.Handle("POST /api/media/upload-urls", requireAuth(http.HandlerFunc(itemHandler.RequestUploads)))
	mux.Handle("POST /api/media/{mediaId}/complete", requireAuth(http.HandlerFunc(itemHandler.CompleteUpload)))
	mux.Handle("GET /api/items", optionalAuth(http.HandlerFunc(itemHandler.List)))
	mux.Handle("GET /api/feed/videos", optionalAuth(http.HandlerFunc(itemHandler.VideoFeed)))
	mux.Handle("POST /api/items", requireAuth(http.HandlerFunc(itemHandler.Create)))
	mux.Handle("GET /api/items/{itemId}", optionalAuth(http.HandlerFunc(itemHandler.Get)))
	mux.Handle("GET /api/items/{itemId}/recommendations", optionalAuth(http.HandlerFunc(itemHandler.Recommendations)))
	mux.Handle("GET /api/items/similar-search", optionalAuth(http.HandlerFunc(itemHandler.SimilarSearch)))
	mux.Handle("PATCH /api/items/{itemId}", requireAuth(http.HandlerFunc(itemHandler.Update)))
	mux.Handle("DELETE /api/items/{itemId}", requireAuth(http.HandlerFunc(itemHandler.Delete)))
	mux.Handle("GET /api/items/{itemId}/price-suggestion", requireAuth(http.HandlerFunc(priceHandler.Suggest)))
	mux.Handle("GET /api/users/me/items", requireAuth(http.HandlerFunc(itemHandler.ListMine)))
	mux.Handle("GET /api/users/me/insights", requireAuth(http.HandlerFunc(insightHandler.Overview)))
	mux.Handle("GET /api/items/{itemId}/insights", requireAuth(http.HandlerFunc(insightHandler.Item)))
	mux.Handle("PUT /api/items/{itemId}/like", requireAuth(http.HandlerFunc(itemHandler.Like)))
	mux.Handle("DELETE /api/items/{itemId}/like", requireAuth(http.HandlerFunc(itemHandler.Unlike)))
	mux.Handle("POST /api/items/{itemId}/views", requireAuth(http.HandlerFunc(itemHandler.FeedView)))
	mux.Handle("PUT /api/items/{itemId}/save", requireAuth(http.HandlerFunc(itemHandler.Save)))
	mux.Handle("DELETE /api/items/{itemId}/save", requireAuth(http.HandlerFunc(itemHandler.Unsave)))
	mux.Handle("GET /api/users/me/likes", requireAuth(http.HandlerFunc(itemHandler.ListLikes)))
	mux.Handle("GET /api/users/me/saved-items", requireAuth(http.HandlerFunc(itemHandler.ListSaved)))
	mux.Handle("POST /api/items/{itemId}/purchase", requireAuth(http.HandlerFunc(txHandler.Purchase)))
	mux.Handle("POST /api/items/{itemId}/offers", requireAuth(http.HandlerFunc(offerHandler.Post)))
	mux.Handle("GET /api/items/{itemId}/offers", requireAuth(http.HandlerFunc(offerHandler.ListForItem)))
	mux.Handle("GET /api/items/{itemId}/offers/mine", requireAuth(http.HandlerFunc(offerHandler.Mine)))
	mux.Handle("GET /api/items/{itemId}/seeker-offers", requireAuth(http.HandlerFunc(offerHandler.SeekerOffers)))
	mux.Handle("POST /api/items/{itemId}/seeker-offers", requireAuth(http.HandlerFunc(offerHandler.SendSeekerOffer)))
	mux.Handle("GET /api/users/me/offers/received", requireAuth(http.HandlerFunc(offerHandler.ListReceived)))
	mux.Handle("GET /api/offers/{offerId}", requireAuth(http.HandlerFunc(offerHandler.Get)))
	mux.Handle("POST /api/offers/{offerId}/approve", requireAuth(http.HandlerFunc(offerHandler.Approve)))
	mux.Handle("POST /api/offers/{offerId}/decline", requireAuth(http.HandlerFunc(offerHandler.Decline)))
	mux.Handle("GET /api/users/me/transactions", requireAuth(http.HandlerFunc(txHandler.ListMine)))
	mux.Handle("GET /api/users/me/balance", requireAuth(http.HandlerFunc(txHandler.Balance)))
	mux.Handle("GET /api/transactions/{txId}", requireAuth(http.HandlerFunc(txHandler.Get)))
	mux.Handle("POST /api/transactions/{txId}/ship", requireAuth(http.HandlerFunc(txHandler.Ship)))
	mux.Handle("PUT /api/transactions/{txId}/tracking", requireAuth(http.HandlerFunc(txHandler.SetTracking)))
	mux.Handle("POST /api/transactions/{txId}/receive", requireAuth(http.HandlerFunc(txHandler.Receive)))
	mux.Handle("POST /api/transactions/{txId}/remind-receive", requireAuth(http.HandlerFunc(txHandler.RemindReceive)))
	mux.Handle("POST /api/transactions/{txId}/seller-review", requireAuth(http.HandlerFunc(txHandler.SellerReview)))
	mux.Handle("POST /api/items/{itemId}/dm-threads", requireAuth(http.HandlerFunc(dmHandler.Start)))
	mux.Handle("GET /api/users/me/dm-threads", requireAuth(http.HandlerFunc(dmHandler.ListMine)))
	mux.Handle("GET /api/dm-threads/{threadId}", requireAuth(http.HandlerFunc(dmHandler.Get)))
	mux.Handle("GET /api/dm-threads/{threadId}/messages", requireAuth(http.HandlerFunc(dmHandler.Messages)))
	mux.Handle("POST /api/dm-threads/{threadId}/messages", requireAuth(http.HandlerFunc(dmHandler.Send)))
	mux.Handle("POST /api/dm-threads/{threadId}/read", requireAuth(http.HandlerFunc(dmHandler.MarkRead)))
	mux.Handle("POST /api/dm-threads/{threadId}/messages/{messageId}/escalate", requireAuth(http.HandlerFunc(dmHandler.Escalate)))
	mux.Handle("POST /api/dm-threads/{threadId}/messages/{messageId}/auto-answer", requireAuth(http.HandlerFunc(dmHandler.AutoAnswer)))
	mux.Handle("GET /api/items/{itemId}/comments", optionalAuth(http.HandlerFunc(commentHandler.List)))
	mux.Handle("POST /api/items/{itemId}/comments", requireAuth(http.HandlerFunc(commentHandler.Post)))
	mux.Handle("DELETE /api/comments/{commentId}", requireAuth(http.HandlerFunc(commentHandler.Delete)))
	mux.Handle("POST /api/comments/{commentId}/report", requireAuth(http.HandlerFunc(commentHandler.Report)))
	mux.Handle("PUT /api/comments/{commentId}/like", requireAuth(http.HandlerFunc(commentHandler.Like)))
	mux.Handle("DELETE /api/comments/{commentId}/like", requireAuth(http.HandlerFunc(commentHandler.Unlike)))
	mux.Handle("GET /api/notifications", requireAuth(http.HandlerFunc(notificationHandler.List)))
	mux.Handle("GET /api/notifications/unread-count", requireAuth(http.HandlerFunc(notificationHandler.UnreadCount)))
	mux.Handle("POST /api/notifications/read", requireAuth(http.HandlerFunc(notificationHandler.MarkRead)))
	mux.Handle("POST /api/ai/listing-drafts/photos", requireAuth(http.HandlerFunc(aiHandler.DraftFromPhotos)))
	mux.Handle("POST /api/ai/listing-drafts/video", requireAuth(http.HandlerFunc(aiHandler.DraftFromVideo)))
	mux.Handle("POST /api/ai/official-info", requireAuth(http.HandlerFunc(officialInfoHandler.Find)))
	mux.Handle("POST /api/ai/reference-price", requireAuth(http.HandlerFunc(referencePriceHandler.Find)))
	mux.Handle("GET /api/demand/rankings", optionalAuth(http.HandlerFunc(demandHandler.Rankings)))
	mux.Handle("GET /api/demand/index", optionalAuth(http.HandlerFunc(demandHandler.Index)))
	mux.Handle("GET /api/search/suggest", optionalAuth(http.HandlerFunc(demandHandler.Suggest)))
	mux.Handle("GET /api/demand/map", optionalAuth(http.HandlerFunc(demandHandler.DemandMap)))
	mux.Handle("GET /api/users/me/likely-items", requireAuth(http.HandlerFunc(demandHandler.LikelyItems)))
	mux.Handle("GET /api/users/me/demand-highlight", requireAuth(http.HandlerFunc(demandHandler.Highlight)))
	mux.Handle("GET /api/demand/seekers", requireAuth(http.HandlerFunc(demandHandler.Seekers)))
	mux.Handle("GET /api/demand/price-insight", requireAuth(http.HandlerFunc(demandHandler.PriceInsight)))
	mux.Handle("POST /api/users/me/watches", requireAuth(http.HandlerFunc(demandHandler.SaveWatch)))
	mux.Handle("GET /api/users/me/watches", requireAuth(http.HandlerFunc(demandHandler.ListWatches)))
	mux.Handle("GET /api/users/me/watches/{watchId}", requireAuth(http.HandlerFunc(demandHandler.GetWatch)))
	mux.Handle("DELETE /api/users/me/watches/{watchId}", requireAuth(http.HandlerFunc(demandHandler.DeleteWatch)))
	mux.Handle("GET /api/items/{itemId}/price-hint", requireAuth(http.HandlerFunc(demandHandler.PriceHint)))
	mux.Handle("POST /api/items/{itemId}/price-hint/dismiss", requireAuth(http.HandlerFunc(demandHandler.DismissPriceHint)))
	mux.Handle("GET /api/feed/from-my-searches", requireAuth(http.HandlerFunc(itemHandler.FromMySearches)))
	mux.Handle("POST /api/ai/normalize-search", requireAuth(http.HandlerFunc(normalizeHandler.Normalize)))
	mux.Handle("POST /api/ai/voice-search", requireAuth(http.HandlerFunc(voiceHandler.Search)))
	mux.Handle("GET /api/wanted-posts", optionalAuth(http.HandlerFunc(wantedHandler.List)))
	mux.Handle("POST /api/wanted-posts", requireAuth(http.HandlerFunc(wantedHandler.Create)))
	mux.Handle("POST /api/wanted-posts/{postId}/close", requireAuth(http.HandlerFunc(wantedHandler.Close)))
	mux.Handle("GET /api/users/me/wanted-posts", requireAuth(http.HandlerFunc(wantedHandler.ListMine)))
	mux.Handle("GET /api/home/pickups", optionalAuth(http.HandlerFunc(pickupHandler.Pickups)))
	mux.Handle("GET /api/items/{itemId}/promotion", requireAuth(http.HandlerFunc(pickupHandler.GetPromotion)))
	mux.Handle("PUT /api/items/{itemId}/promotion", requireAuth(http.HandlerFunc(pickupHandler.StartPromotion)))
	mux.Handle("DELETE /api/items/{itemId}/promotion", requireAuth(http.HandlerFunc(pickupHandler.StopPromotion)))
	mux.Handle("GET /api/users/me/purchased-items", requireAuth(http.HandlerFunc(itemHandler.ListPurchased)))
	mux.Handle("POST /api/items/{itemId}/relist", requireAuth(http.HandlerFunc(itemHandler.Relist)))
	// 需要のリアルタイム表示（WebSocket。認証は最初のメッセージのトークン。ゲストはトークンなしでも item 系の購読ができる）
	hub.UseListener(realtime.ListenPostgres(cfg.DatabaseURL, demand.NotifyChannel))
	mux.Handle("GET /api/ws", realtime.NewHandler(hub, verifier))
	// 内部ジョブ：Cloud Scheduler が決めたサービスアカウントの名前で付ける ID トークンを確かめる（api-design.md 4.12）
	requireJob := auth.RequireJobCaller(auth.JobAuthConfig{Audience: cfg.JobAudience, InvokerEmail: cfg.JobInvokerEmail, OnCloudRun: cfg.OnCloudRun}, nil)
	mux.Handle("POST /api/internal/jobs/refresh-demand", requireJob(http.HandlerFunc(demandHandler.RefreshSnapshot)))
	if localStore != nil {
		// 手元の開発用（STORAGE_BACKEND=local）だけ：Cloud Storage の代わりに、このサーバーがファイルを受け取って配る。
		// 書き込みは署名つき URL（usecase が発行したもの）でしか通らない
		mux.HandleFunc("PUT /api/dev-media/{key...}", localStore.HandlePut)
		mux.HandleFunc("GET /api/dev-media/{key...}", localStore.HandleGet)
	}

	defer hub.Close()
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

// openGemini は Vertex AI の Gemini につなぐ。GOOGLE_CLOUD_PROJECT がなければ nil（AI を使わない）。
// 認証は Application Default Credentials（手元なら `gcloud auth application-default login`）。
func openGemini(ctx context.Context, cfg config.Config) (gemini.Generator, error) {
	if cfg.GoogleCloudProject == "" {
		slog.Warn("GOOGLE_CLOUD_PROJECT is not set; AI drafts are disabled (POST /api/ai/... returns 502)")
		return nil, nil
	}
	g, err := gemini.New(ctx, cfg.GoogleCloudProject, cfg.GoogleCloudLocation, cfg.GeminiFallbackLocation, cfg.GeminiModel)
	if err != nil {
		return nil, err
	}
	slog.Info("using gemini", "model", cfg.GeminiModel, "location", cfg.GoogleCloudLocation, "fallbackLocation", cfg.GeminiFallbackLocation)
	return g, nil
}

// openStorage は設定に合わせて写真・動画の置き場所を作る。local のときは、ルーティングに使うため *storage.Local も返す。
func openStorage(ctx context.Context, cfg config.Config) (storage.Storage, *storage.Local, error) {
	if cfg.StorageBackend == config.StorageGCS {
		// ※ 本物の Cloud Storage ではまだ動かしていない（platform/storage/gcs.go の注意を参照）
		g, err := storage.NewGCS(ctx, cfg.GCSBucket)
		if err != nil {
			return nil, nil, err
		}
		return g, nil, nil
	}
	l, err := storage.NewLocal(cfg.LocalMediaDir, cfg.PublicBaseURL)
	if err != nil {
		return nil, nil, err
	}
	slog.Info("using local media storage", "dir", cfg.LocalMediaDir)
	return l, l, nil
}
