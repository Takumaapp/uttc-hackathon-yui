package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// Repository は usecase が DB（ai_jobs）に頼むこと。テストでは偽物に差し替える。
type Repository interface {
	// CreateJob は「実行中」のジョブを 1 行作り、その ID を返す。
	CreateJob(ctx context.Context, j JobStart) (uuid.UUID, error)
	// FinishJob はジョブの結果を書く。
	FinishJob(ctx context.Context, j JobFinish) error
	// CountRecentJobs は userID の人が、jobType のジョブを since 以降に何回頼んだか。
	CountRecentJobs(ctx context.Context, userID uuid.UUID, jobType string, since time.Time) (int, error)
	// GetJob はジョブを返す。なければ found = false。
	GetJob(ctx context.Context, id uuid.UUID) (job Job, found bool, err error)
}

// UserDirectory は「Firebase の uid → ユーザー ID」を調べるもの（user モジュールが満たす）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Catalog は item モジュールに頼むこと（マスタと、写真の行）。
// item_media・マスタの持ち主は item なので、ai は SQL で直接読まずにこのインターフェースで頼む
// （architecture.md「モジュール同士のきまり」。依存の向きは ai → item の一方通行）。
type Catalog interface {
	Masters(ctx context.Context) (item.Masters, error)
	MediaByIDs(ctx context.Context, ids []uuid.UUID) ([]item.Media, error)
}

// ObjectReader は写真の中身を読むもの（platform/storage が満たす）。
type ObjectReader interface {
	Read(ctx context.Context, key string, maxBytes int64) ([]byte, error)
}

// 写真の下書きの時間の決まり。Gemini は 1 回 22 秒で見切り、別のリージョンでやり直す（22 + 待ち 1 + 22 = 45 秒）。
// ふつうは 3 秒前後だが、本番の記録（2026-11、成功 40 回）では 1 割ほどが 15〜17 秒かかっていたので、15 秒では成功するはずの下書きまで切ってしまう。
// 全体の上限はそれより少し長い 47 秒にして、DB・写真の読み込みを足しても最悪 50 秒ほどに収める。
const (
	photoGeminiTimeout = 22 * time.Second
	photoDraftTimeout  = 47 * time.Second
)

type Usecase struct {
	repo    Repository
	users   UserDirectory
	catalog Catalog
	store   ObjectReader
	gen     gemini.Generator // nil なら AI を使えない設定（GOOGLE_CLOUD_PROJECT がない）。下書きは 502 になる
	now     func() time.Time
}

func NewUsecase(repo Repository, users UserDirectory, catalog Catalog, store ObjectReader, gen gemini.Generator) *Usecase {
	return &Usecase{repo: repo, users: users, catalog: catalog, store: store, gen: gen, now: time.Now}
}

// DraftFromPhotos は写真から出品の下書きを作る（POST /api/ai/listing-drafts/photos）。
//
//  1. 写真の ID を確かめる（1〜10 枚・自分の・アップロード済みの・写真だけ）
//  2. 使いすぎ防止（1 人 1 時間 30 回まで）
//  3. 先頭の 4 枚を読み、ai_jobs に「実行中」で記録してから Gemini を呼ぶ
//  4. 答えをマスタと照らして下書きにし、ai_jobs に結果（トークン数・かかった時間も）を書く
func (u *Usecase) DraftFromPhotos(ctx context.Context, uid string, rawIDs []string, hint *DraftHint) (DraftResult, error) {
	hint = hint.normalize()
	ids, err := parseDraftMediaIDs(rawIDs)
	if err != nil {
		return DraftResult{}, err
	}
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return DraftResult{}, err
	}
	media, err := u.checkPhotos(ctx, userID, ids)
	if err != nil {
		return DraftResult{}, err
	}

	n, err := u.repo.CountRecentJobs(ctx, userID, JobListingDraftPhoto, u.now().Add(-time.Hour))
	if err != nil {
		return DraftResult{}, fmt.Errorf("count recent ai jobs: %w", err)
	}
	if n >= rateLimitPerHour {
		return DraftResult{}, ErrRateLimited
	}

	if u.gen == nil {
		slog.Warn("ai draft requested but Gemini is not configured (GOOGLE_CLOUD_PROJECT is empty)")
		return DraftResult{}, ErrUnavailable
	}
	masters, err := u.catalog.Masters(ctx)
	if err != nil {
		return DraftResult{}, fmt.Errorf("load masters: %w", err)
	}

	used := media[:min(len(media), maxDraftPhotosUsed)]
	images := make([]gemini.Image, 0, len(used))
	usedIDs := make([]uuid.UUID, 0, len(used))
	for _, m := range used {
		data, err := u.store.Read(ctx, m.StoragePath, maxPhotoBytes)
		if err != nil {
			// complete のときにファイルがあることは確かめているので、ここで読めないのはサーバー側の問題
			return DraftResult{}, fmt.Errorf("read photo %s: %w", m.ID, err)
		}
		images = append(images, gemini.Image{MIMEType: m.ContentType, Data: data})
		usedIDs = append(usedIDs, m.ID)
	}

	input, _ := json.Marshal(map[string]any{ // 画像そのものは入れない（db-design.md 1.15）
		"mediaIds":     ids,
		"usedMediaIds": usedIDs,
		"storagePaths": pathsOf(used),
		"hint":         hint,
	})
	ctx, cancel := context.WithTimeout(ctx, photoDraftTimeout)
	defer cancel()
	out, err := u.runDraft(ctx, draftCall{
		userID: userID, jobType: JobListingDraftPhoto, promptVersion: promptVersion, input: input,
		req: gemini.Request{
			System:  systemPrompt,
			Prompt:  buildPrompt(masters, len(images), hint),
			Images:  images,
			Schema:  draftSchema(masters),
			Timeout: photoGeminiTimeout,
		},
		parse: func(raw string) (Draft, string, error) {
			d, err := parseDraft(raw, masters, hint)
			return d, "", err
		},
	})
	if err != nil {
		return DraftResult{}, err
	}
	return DraftResult{JobID: out.jobID, Draft: out.draft, UsedMediaIDs: usedIDs}, nil
}

// draftCall は下書き 1 回分の Gemini の呼び出し（写真・動画で同じ記録のしかたにするため）。
type draftCall struct {
	userID        uuid.UUID
	jobType       string // JobListingDraftPhoto / JobListingDraftVideo
	promptVersion string
	input         []byte // ai_jobs.input（画像・動画そのものは入れない）
	req           gemini.Request
	// parse は Gemini の答えを下書きにする。2 つ目は聞き取った話の内容（動画だけ。写真は ""）
	parse func(raw string) (Draft, string, error)
}

type draftOutcome struct {
	jobID      uuid.UUID
	draft      Draft
	transcript string
}

// runDraft は ai_jobs に「実行中」で記録してから Gemini を呼び、結果（トークン数・かかった時間も）を書く。
// Gemini の失敗・読めない答えは ErrUnavailable（→ 502）。どちらの場合も ai_jobs に記録が残る。
// 応答を返す前（リクエストの中）で最後まで行う。Cloud Run は応答のあと CPU をほぼ止めるので、裏（goroutine）では動かさない。
func (u *Usecase) runDraft(ctx context.Context, c draftCall) (draftOutcome, error) {
	jobID, err := u.repo.CreateJob(ctx, JobStart{UserID: c.userID, JobType: c.jobType, Model: u.gen.Model(),
		PromptVersion: c.promptVersion, Input: c.input})
	if err != nil {
		return draftOutcome{}, fmt.Errorf("create ai job: %w", err)
	}

	start := u.now()
	res, genErr := u.gen.GenerateJSON(ctx, c.req)
	latency := int(u.now().Sub(start).Milliseconds())

	var (
		draft      Draft
		transcript string
	)
	if genErr == nil {
		draft, transcript, genErr = c.parse(res.JSON)
	}

	finish := JobFinish{ID: jobID, LatencyMs: latency}
	if res.InputTokens > 0 || res.OutputTokens > 0 {
		finish.InputTokens, finish.OutputTokens = &res.InputTokens, &res.OutputTokens
	}
	if genErr != nil {
		msg := genErr.Error()
		finish.Status, finish.ErrorMessage = StatusFailed, &msg
		if res.JSON != "" {
			finish.Output, _ = json.Marshal(map[string]any{"raw": res.JSON}) // 読めなかった答えも、原因を調べるために残す
		}
		// 記録に失敗しても、利用者には Gemini の失敗として返す（記録の失敗はログに出す）。
		// 時間切れでリクエストの ctx が切れていても書けるように、切れない ctx を使う
		if err := u.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
			slog.Error("finish ai job", "jobId", jobID, "err", err)
		}
		slog.Warn("ai draft failed", "jobId", jobID, "jobType", c.jobType, "latencyMs", latency, "err", genErr)
		return draftOutcome{}, fmt.Errorf("%w: %v", ErrUnavailable, genErr)
	}

	finish.Status = StatusSucceeded
	output := map[string]any{
		"raw":          json.RawMessage(res.JSON), // Gemini の生の答え（プロンプトを直すときに比べる用）
		"draft":        draft,                     // マスタと照らしたあと（画面に返したもの）
		"modelVersion": res.ModelVersion,
	}
	if transcript != "" {
		output["transcript"] = transcript
	}
	finish.Output, _ = json.Marshal(output)
	if err := u.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		// 成功の記録がないと、出品のときに aiJobId を確かめられないので失敗にする
		return draftOutcome{}, fmt.Errorf("finish ai job: %w", err)
	}
	slog.Info("ai draft succeeded", "jobId", jobID, "jobType", c.jobType, "latencyMs", latency)
	return draftOutcome{jobID: jobID, draft: draft, transcript: transcript}, nil
}

// ListingDraftUsable は jobID が「userID 本人の・成功した・出品の下書き」のジョブか（item モジュールが出品のときに呼ぶ）。
func (u *Usecase) ListingDraftUsable(ctx context.Context, userID, jobID uuid.UUID) (bool, error) {
	return listingDraftUsable(ctx, u.repo, userID, jobID)
}

// JobChecker は ListingDraftUsable だけを持つ小さな部品。
// item の usecase を作るときに ai の usecase はまだない（ai は item を使う）ので、main.go ではこちらを item に渡す。
type JobChecker struct{ repo Repository }

func NewJobChecker(repo Repository) *JobChecker { return &JobChecker{repo: repo} }

func (c *JobChecker) ListingDraftUsable(ctx context.Context, userID, jobID uuid.UUID) (bool, error) {
	return listingDraftUsable(ctx, c.repo, userID, jobID)
}

func listingDraftUsable(ctx context.Context, repo Repository, userID, jobID uuid.UUID) (bool, error) {
	job, found, err := repo.GetJob(ctx, jobID)
	if err != nil {
		return false, err
	}
	return found && job.UserID != nil && *job.UserID == userID && job.Status == StatusSucceeded &&
		(job.JobType == JobListingDraftPhoto || job.JobType == JobListingDraftVideo), nil
}

// parseDraftMediaIDs は mediaIds を UUID にする（1〜10 個・形が正しい・重複なし）。
func parseDraftMediaIDs(raw []string) ([]uuid.UUID, error) {
	invalid := func(reason string) error { return &ValidationError{Fields: map[string]string{"mediaIds": reason}} }
	switch {
	case len(raw) == 0:
		return nil, invalid("photo_required")
	case len(raw) > maxDraftMediaIDs:
		return nil, invalid("too_many_photos")
	}
	ids := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, invalid("invalid")
		}
		if slices.Contains(ids, id) {
			return nil, invalid("duplicate")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// checkPhotos は写真が「自分の・アップロード済みの・写真（動画ではない）」かを確かめ、ids の順に返す。
// 他人の・ない ID は 403（他人のメディアがあるかを教えないため、どちらも同じ）。
func (u *Usecase) checkPhotos(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]item.Media, error) {
	found, err := u.catalog.MediaByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("find media: %w", err)
	}
	byID := map[uuid.UUID]item.Media{}
	for _, m := range found {
		byID[m.ID] = m
	}
	out := make([]item.Media, 0, len(ids))
	for _, id := range ids {
		m, ok := byID[id]
		switch {
		case !ok || m.OwnerID != userID:
			return nil, ErrForbidden
		case m.Type != item.MediaPhoto:
			return nil, &ValidationError{Fields: map[string]string{"mediaIds": "photo_only"}}
		case !m.IsUploaded():
			return nil, &ValidationError{Fields: map[string]string{"mediaIds": "not_uploaded"}}
		}
		out = append(out, m)
	}
	return out, nil
}

// userID はログイン中の人のユーザー ID を探す。まだ登録していなければ ErrNotRegistered。
func (u *Usecase) userID(ctx context.Context, uid string) (uuid.UUID, error) {
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return uuid.Nil, ErrNotRegistered
	}
	return id, nil
}

func pathsOf(media []item.Media) []string {
	out := make([]string, len(media))
	for i, m := range media {
		out[i] = m.StoragePath
	}
	return out
}
