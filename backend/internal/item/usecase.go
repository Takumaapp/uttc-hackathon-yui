package item

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
type Repository interface {
	// Search は条件に合う商品を最大 p.Limit 件と、条件に合う全体の件数を返す。
	Search(ctx context.Context, p SearchParams) (items []Summary, total int, err error)
	// VideoFeed は動画フィード（出品中・動画つき）を、見ている人に合う順 → 新しい順に最大 p.Limit 件返す。
	VideoFeed(ctx context.Context, p FeedParams) ([]feedRow, error)
	// Masters はカテゴリ・色・素材のマスタを並び順どおりに返す。
	Masters(ctx context.Context) (Masters, error)

	// CreateMedia は pending のメディアの行を作る。
	CreateMedia(ctx context.Context, media []Media) error
	// MediaByIDs は指定した ID のメディアを返す（ない ID は結果に入らない）。
	MediaByIDs(ctx context.Context, ids []uuid.UUID) ([]Media, error)
	// MarkMediaUploaded はメディアを uploaded にして、大きさを実際の値に直す。
	MarkMediaUploaded(ctx context.Context, id uuid.UUID, sizeBytes int64) (Media, error)

	// CreateItem は商品を作り、mediaIDs をこの順番で紐づける（1 つのトランザクション）。
	// 紐づけられないメディアがあれば何も作らず ErrMediaChanged。
	CreateItem(ctx context.Context, sellerID uuid.UUID, f ItemFields, mediaIDs []uuid.UUID) (uuid.UUID, error)
	// GetItem は商品 1 件を返す（非表示・スタンバイも含む。見せてよいかは usecase が決める）。なければ ErrNotFound。
	// viewerID は「いいね済みか」を見るため（未ログインなら nil）。
	GetItem(ctx context.Context, id uuid.UUID, viewerID *uuid.UUID) (ItemRecord, error)
	// UpdateItem は商品の中身を f に書きかえる。mediaIDs が nil でなければ、写真・動画をこの並びに入れかえる。
	// 紐づけられないメディアがあれば何も変えず ErrMediaChanged。
	UpdateItem(ctx context.Context, id, sellerID uuid.UUID, f ItemFields, mediaIDs []uuid.UUID) error
	// ItemHistory は商品に取引・DM があるかを返す。
	ItemHistory(ctx context.Context, id uuid.UUID) (ItemHistory, error)
	// DeleteItem は商品を行ごと消す。
	DeleteItem(ctx context.Context, id uuid.UUID) error
	// HideItem は商品を非表示にする（出品中ならスタンバイに戻す）。
	HideItem(ctx context.Context, id uuid.UUID) error
	// ListSellerItems は出品者の商品（非表示を除く）を作った順に最大 limit 件返す。status が nil なら全部。
	ListSellerItems(ctx context.Context, sellerID uuid.UUID, status *string, cursor *Cursor, limit int) ([]MySummary, error)
	// ListFromMySearches は「あなたの検索から生まれた新着」を新しい順に最大 limit 件返す。
	ListFromMySearches(ctx context.Context, userID uuid.UUID, limit int) ([]Summary, error)

	// ReactionTarget は、いいね・保存の前に商品の持ち主・状態・ジャンルを読む。なければ ErrNotFound。
	ReactionTarget(ctx context.Context, id uuid.UUID) (ReactionTarget, error)
	// AddLike・AddSave は、新しく入れたら true（すでにあれば false。何度呼んでも 1 回分）。
	AddLike(ctx context.Context, userID, itemID uuid.UUID) (bool, error)
	RemoveLike(ctx context.Context, userID, itemID uuid.UUID) error
	CountLikes(ctx context.Context, itemID uuid.UUID) (int, error)
	AddSave(ctx context.Context, userID, itemID uuid.UUID) (bool, error)
	RemoveSave(ctx context.Context, userID, itemID uuid.UUID) error
	// TouchView は「この人がこの商品を見た」を記録し、今日（日本時間）はじめてなら true。
	TouchView(ctx context.Context, itemID, userID uuid.UUID) (newToday bool, err error)
	// AddFeedView は動画フィードで見たことを記録する（閲覧数だけ。すでに見ていれば何もしない）。
	AddFeedView(ctx context.Context, itemID, userID uuid.UUID) error
	// ListReacted は、いいね（kind = like）・保存（kind = save）した商品を押した順に最大 limit 件返す。
	ListReacted(ctx context.Context, kind string, userID uuid.UUID, cursor *Cursor, limit int) ([]Summary, error)
	// ListCoViewed は「この商品を見た人は、こんな商品も見ています」を、一緒に見た人の多い順に最大 limit 件返す
	// （一緒に見た人が minCoViewers 人未満の商品は返さない）。viewerID は見ている本人（その人の行動・商品を除く。未ログインなら nil）。
	ListCoViewed(ctx context.Context, itemID uuid.UUID, viewerID *uuid.UUID, minCoViewers, limit int) ([]Summary, error)
	// ListSimilar は「似た商品」を点数の高い順 → 新しい順に最大 limit 件返す（見ている本人の商品は除く）。
	ListSimilar(ctx context.Context, itemID uuid.UUID, viewerID *uuid.UUID, limit int) ([]Summary, error)
}

// UserDirectory は「Firebase の uid → アプリのユーザー ID（users.id）」を調べるもの。
// users テーブルの持ち主は user モジュールなので、item は使う分だけこの小さなインターフェースで頼む
// （architecture.md「モジュール同士のきまり」2）。main.go で user の usecase を渡す。
type UserDirectory interface {
	// UserIDByFirebaseUID は uid の人のユーザー ID を返す。まだ登録していなければ found = false。
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// AIJobs は「この AI ジョブは、この人が出品に使ってよい下書きか」を確かめるもの。
// ai_jobs の持ち主は ai モジュールなので、item はこの小さなインターフェースで頼む（main.go で ai のものを渡す）。
type AIJobs interface {
	// ListingDraftUsable は jobID が「userID 本人の・成功した・出品の下書き」のジョブなら true。ない ID も false。
	ListingDraftUsable(ctx context.Context, userID, jobID uuid.UUID) (bool, error)
	// ReferencePriceFor は jobID が「userID 本人の・成功した・参考価格のジョブ」で、価格があるなら、その答えを返す（なければ found = false）。
	ReferencePriceFor(ctx context.Context, userID, jobID uuid.UUID) (ref ReferencePrice, found bool, err error)
	// ListingBlocked は jobID が「userID 本人の・成功した下書き」で、AI の安全チェックが block（出品禁止物）なら true。note は AI の説明。
	ListingBlocked(ctx context.Context, userID, jobID uuid.UUID) (blocked bool, note string, err error)
}

type Usecase struct {
	repo   Repository
	users  UserDirectory
	store  storage.Storage
	aiJobs AIJobs

	// 需要まわり（UseDemand で渡す。nil なら使わない：需要ログを書かない・キーワードはそのまま部分一致）
	demand DemandDeps
	// notifier は値下げの通知に使う（UseNotifier で渡す。nil なら通知しない）
	notifier Notifier
	// wanted は新しく出品したときに探してますの書き手へ知らせる（UseWanted で渡す。nil なら知らせない）
	wanted WantedMatcher
	now    func() time.Time

	// マスタはマイグレーションでしか変わらないので、最初に 1 回読んだら覚えておく（変えたらサーバーを再起動する）
	mastersMu sync.Mutex
	masters   *Masters
}

func NewUsecase(repo Repository, users UserDirectory, store storage.Storage, aiJobs AIJobs) *Usecase {
	return &Usecase{repo: repo, users: users, store: store, aiJobs: aiJobs,
		now: time.Now}
}

// MediaByIDs は写真・動画の行をそのまま返す（ない ID は結果に入らない）。
// ai モジュールが「下書きに使う写真が本人の・アップロード済みの写真か」を確かめるために使う
// （item_media の持ち主は item なので、ai は直接 SQL で読まない）。
func (u *Usecase) MediaByIDs(ctx context.Context, ids []uuid.UUID) ([]Media, error) {
	return u.repo.MediaByIDs(ctx, ids)
}

// Search は商品を検索する（GET /api/items）。uid は未ログインなら ""。
//
//  1. キーワード（q）を正規化し、読み取れたカテゴリ・色・素材・身長・対象を、画面で選んでいない項目だけ絞り込みに足す
//     （残りの言葉はタイトル・ブランドの部分一致）。正規化に失敗しても、キーワードの部分一致で検索を続ける
//  2. おすすめ順なら、見ている人の身長・好みを使う
//  3. 1 ページ目で何か条件があれば、応答のあとに需要ログ（filtered_search / zero_result）を 1 行記録する
func (u *Usecase) Search(ctx context.Context, uid string, p SearchParams) (SearchResult, error) {
	viewerID, err := u.optionalUserID(ctx, uid)
	if err != nil {
		return SearchResult{}, err
	}
	p.ViewerID = viewerID
	if p.Cursor != nil && p.Cursor.AsOf != nil {
		p.AsOf = *p.Cursor.AsOf
	} else {
		p.AsOf = u.now().UTC()
	}

	// 需要ログには「画面で選んだ条件 ＋ キーワードから読み取った条件」を書くので、正規化の前の条件も残しておく
	hasCondition := p.hasCondition()
	normalized := u.applyKeyword(ctx, viewerID, &p)

	if p.Sort == SortRec && viewerID != nil {
		if err := u.fillViewerBody(ctx, *viewerID, &p); err != nil {
			return SearchResult{}, err
		}
	}

	// 1 件だけ多く取り、それがあれば「次のページがある」とわかる
	fetch := p
	fetch.Limit = p.Limit + 1
	items, total, err := u.repo.Search(ctx, fetch)
	if err != nil {
		return SearchResult{}, fmt.Errorf("search items: %w", err)
	}

	var nextCursor *string
	if len(items) > p.Limit {
		items = items[:p.Limit]
		c := EncodeCursor(cursorAfter(p.Sort, items[len(items)-1], p.AsOf))
		nextCursor = &c
	}

	// 需要ログ（api-design.md 3 章）：ログイン中・何か条件がある・1 ページ目（cursor なし）のときだけ。
	// 検索を遅くしないよう、応答のあとに記録する（失敗してもログに出すだけ）
	recorded := false
	if viewerID != nil && hasCondition && p.Cursor == nil {
		recorded = u.recordSearch(ctx, searchEventOf(*viewerID, p, total))
	}

	photoFirst(items) // 次のページのカーソルは並べ替える前の最後の商品で作ってある（ページの中だけを入れ替える）
	for i := range items {
		items[i].ThumbnailURL = u.publicURL(items[i].ThumbnailPath)
	}
	u.addSeekerLabelsFor(ctx, items, viewerID) // 探している人（どの並び順でも。1 回の SQL。見ている人の行動は外す）
	if items == nil {
		items = []Summary{} // JSON で null ではなく [] を返すため
	}
	return SearchResult{Items: items, NextCursor: nextCursor, TotalApprox: total, Normalized: normalized, DemandRecorded: recorded}, nil
}

// photoFirst は、今の順番を保ったまま、写真のある商品を先に、写真のない商品を後ろに回す（ホットの pickup と同じ考え方）。
func photoFirst(items []Summary) {
	slices.SortStableFunc(items, func(a, b Summary) int {
		if ha, hb := a.ThumbnailPath != "", b.ThumbnailPath != ""; ha != hb {
			if ha {
				return -1
			}
			return 1
		}
		return 0
	})
}

// publicURL は保存場所を表示用の URL にする。空なら nil（写真がない）。
func (u *Usecase) publicURL(path string) *string {
	if path == "" {
		return nil
	}
	url := u.store.PublicURL(path)
	return &url
}

// =========================================================
// マスタ
// =========================================================

// Masters はカテゴリ・色・素材を返す（覚えておいたものがあればそれを返す）。
func (u *Usecase) Masters(ctx context.Context) (Masters, error) {
	u.mastersMu.Lock()
	defer u.mastersMu.Unlock()
	if u.masters != nil {
		return *u.masters, nil
	}
	m, err := u.repo.Masters(ctx)
	if err != nil {
		return Masters{}, fmt.Errorf("load masters: %w", err)
	}
	u.masters = &m
	return m, nil
}

// CategoryTree は親カテゴリの下に子カテゴリを入れた形にする（GET /api/categories）。
func CategoryTree(flat []Category) []Category {
	var tree []Category
	index := map[string]int{}
	for _, c := range flat {
		if c.ParentCode == nil {
			index[c.Code] = len(tree)
			tree = append(tree, c)
		}
	}
	for _, c := range flat {
		if c.ParentCode != nil {
			if i, ok := index[*c.ParentCode]; ok {
				tree[i].Children = append(tree[i].Children, c)
			}
		}
	}
	return tree
}

// =========================================================
// メディア（api-design.md 4.3）
// =========================================================

// RequestUploads は写真・動画を送るための URL を発行する（POST /api/media/upload-urls）。
// item_media に pending の行を作ってから、15 分だけ有効な書き込み用 URL を返す。
func (u *Usecase) RequestUploads(ctx context.Context, uid string, files []UploadFile) ([]Upload, error) {
	if errs := validateUploadFiles(files); len(errs) > 0 {
		return nil, &ValidationError{Fields: errs}
	}
	ownerID, err := u.userID(ctx, uid)
	if err != nil {
		return nil, err
	}

	// TODO(使いすぎ防止): 1 人が URL を大量に発行できないよう、1 時間あたりの上限を決める。
	// 紐づかなかった pending の行は、掃除のジョブ（api-design.md 4.12）が 24 時間後に消す。
	media := make([]Media, len(files))
	for i, f := range files {
		id := uuid.New()
		media[i] = Media{
			ID:           id,
			OwnerID:      ownerID,
			Type:         f.MediaType,
			StoragePath:  fmt.Sprintf("media/%s/%s.%s", ownerID, id, contentTypeExt[f.MediaType][f.ContentType]),
			ContentType:  f.ContentType,
			SizeBytes:    f.SizeBytes,
			UploadStatus: uploadStatusPending,
			DurationSec:  f.DurationSec,
		}
	}
	if err := u.repo.CreateMedia(ctx, media); err != nil {
		return nil, fmt.Errorf("create media rows: %w", err)
	}

	uploads := make([]Upload, len(media))
	for i, m := range media {
		target, err := u.store.UploadURL(ctx, m.StoragePath, m.ContentType, maxBytesFor(m.Type), uploadURLTTL)
		if err != nil {
			return nil, fmt.Errorf("issue upload url: %w", err)
		}
		uploads[i] = Upload{
			MediaID:   m.ID,
			Method:    uploadMethod,
			UploadURL: target.URL,
			Headers:   target.Headers,
			ExpiresAt: target.ExpiresAt,
		}
	}
	return uploads, nil
}

// validateUploadFiles は「写真は jpeg/png/webp で 10MB まで・1 回 10 枚まで、動画は mp4/quicktime/webm で
// 100MB・180 秒まで・1 回 1 本」を確かめる。項目名は files[0].contentType のように何番目かをつける。
func validateUploadFiles(files []UploadFile) map[string]string {
	errs := map[string]string{}
	if len(files) == 0 {
		errs["files"] = "required"
		return errs
	}
	photos, videos := 0, 0
	for i, f := range files {
		key := func(name string) string { return fmt.Sprintf("files[%d].%s", i, name) }
		types, ok := contentTypeExt[f.MediaType]
		if !ok {
			errs[key("mediaType")] = "invalid"
			continue
		}
		if f.MediaType == MediaPhoto {
			photos++
		} else {
			videos++
		}
		if _, ok := types[f.ContentType]; !ok {
			errs[key("contentType")] = "invalid"
		}
		switch {
		case f.SizeBytes <= 0:
			errs[key("sizeBytes")] = "required"
		case f.SizeBytes > maxBytesFor(f.MediaType):
			errs[key("sizeBytes")] = "too_large"
		}
		switch {
		case f.MediaType == MediaPhoto && f.DurationSec != nil:
			errs[key("durationSec")] = "not_allowed"
		case f.MediaType == MediaVideo && f.DurationSec == nil:
			errs[key("durationSec")] = "required"
		case f.MediaType == MediaVideo && (*f.DurationSec < 1 || *f.DurationSec > maxVideoSeconds):
			errs[key("durationSec")] = "out_of_range"
		}
	}
	switch {
	case photos > maxPhotosPerUpload:
		errs["files"] = "too_many_photos"
	case videos > maxVideosPerUpload:
		errs["files"] = "too_many_videos"
	}
	return errs
}

func maxBytesFor(mediaType string) int64 {
	if mediaType == MediaVideo {
		return maxVideoBytes
	}
	return maxPhotoBytes
}

// CompleteUpload は「送り終わった」を受けて、本当にファイルがあるかを確かめる（POST /api/media/{mediaId}/complete）。
// 他人のメディア・ないメディアは ErrNotFound。ファイルがまだなければ 409 UPLOAD_NOT_FOUND。
// 何度呼んでも安全（すでに uploaded ならそのまま返す）。
func (u *Usecase) CompleteUpload(ctx context.Context, uid, mediaID string) (MediaView, error) {
	id, err := uuid.Parse(mediaID)
	if err != nil {
		return MediaView{}, ErrNotFound
	}
	ownerID, err := u.userID(ctx, uid)
	if err != nil {
		return MediaView{}, err
	}
	found, err := u.repo.MediaByIDs(ctx, []uuid.UUID{id})
	if err != nil {
		return MediaView{}, fmt.Errorf("find media: %w", err)
	}
	if len(found) == 0 || found[0].OwnerID != ownerID {
		return MediaView{}, ErrNotFound
	}
	m := found[0]
	if m.UploadStatus == uploadStatusUploaded {
		return u.mediaView(m), nil
	}

	info, err := u.store.Stat(ctx, m.StoragePath)
	if errors.Is(err, storage.ErrNotFound) {
		return MediaView{}, &ConflictError{Code: "UPLOAD_NOT_FOUND", Message: "ファイルがまだ届いていません。もう一度アップロードしてください"}
	}
	if err != nil {
		return MediaView{}, fmt.Errorf("stat uploaded file: %w", err)
	}
	// 署名付き URL（GCS）は大きさを制限していないので、ここで確かめる
	// TODO(掃除): 大きすぎたファイルは pending のまま残るので、掃除のジョブが 24 時間後にファイルごと消す
	if info.Size <= 0 || info.Size > maxBytesFor(m.Type) {
		return MediaView{}, &ValidationError{Fields: map[string]string{"file": "too_large"}}
	}

	updated, err := u.repo.MarkMediaUploaded(ctx, m.ID, info.Size)
	if err != nil {
		return MediaView{}, fmt.Errorf("mark media uploaded: %w", err)
	}
	return u.mediaView(updated), nil
}

func (u *Usecase) mediaView(m Media) MediaView {
	return MediaView{ID: m.ID, Type: m.Type, URL: u.store.PublicURL(m.StoragePath), UploadStatus: m.UploadStatus}
}

// =========================================================
// 商品の出品・詳細・編集・削除（api-design.md 4.4）
// =========================================================

// CreateItem は出品・スタンバイ登録をする（POST /api/items）。
func (u *Usecase) CreateItem(ctx context.Context, uid string, in ItemInput) (Detail, error) {
	sellerID, err := u.userID(ctx, uid)
	if err != nil {
		return Detail{}, err
	}
	masters, err := u.Masters(ctx)
	if err != nil {
		return Detail{}, err
	}

	errs := map[string]string{}
	f := fieldsFromInput(in, errs)
	mediaIDs := parseMediaIDs(in.MediaIDs, errs)
	var aiJobID *uuid.UUID
	if in.AIJobID != nil {
		if id, err := uuid.Parse(*in.AIJobID); err != nil {
			errs["aiJobId"] = "invalid"
		} else {
			aiJobID = &id
		}
	}
	var refJobID *uuid.UUID
	if in.ReferencePriceJobID != nil {
		if id, err := uuid.Parse(*in.ReferencePriceJobID); err != nil {
			errs["referencePriceJobId"] = "invalid"
		} else {
			refJobID = &id
		}
	}
	validateFields(&f, masters, errs)
	if len(errs) > 0 {
		return Detail{}, &ValidationError{Fields: errs}
	}

	media, err := u.checkMedia(ctx, sellerID, uuid.Nil, mediaIDs)
	if err != nil {
		return Detail{}, err
	}
	if err := checkMediaCounts(f.Status, media); err != nil {
		return Detail{}, err
	}

	// AI の下書きを使ったなら、そのジョブが本人の・成功した下書きかを確かめて items.source_ai_job_id に入れる。
	// 他人のジョブ・ない ID・失敗したジョブは、存在を教えないように同じ 400（aiJobId: invalid）にする。
	if aiJobID != nil {
		ok, err := u.aiJobs.ListingDraftUsable(ctx, sellerID, *aiJobID)
		if err != nil {
			return Detail{}, fmt.Errorf("check ai job: %w", err)
		}
		if !ok {
			return Detail{}, &ValidationError{Fields: map[string]string{"aiJobId": "invalid"}}
		}
		// AI の安全チェックが block（使用済みの下着・武器・偽物など）の下書きから出品しようとしたら 422 で止める。
		// 画面でも出品ボタンを止めるが、画面を通らずに API を直接呼ばれても出品されないよう、サーバーでも確かめる
		blocked, note, err := u.aiJobs.ListingBlocked(ctx, sellerID, *aiJobID)
		if err != nil {
			return Detail{}, fmt.Errorf("check ai safety: %w", err)
		}
		if blocked {
			slog.Info("listing blocked by ai safety", "sellerId", sellerID, "aiJobId", *aiJobID)
			return Detail{}, &ProhibitedError{Note: note}
		}
		f.SourceAIJobID = aiJobID
	}

	// 新品参考価格：画面から送られた値ではなく、本人の成功した参考価格のジョブの記録から読む。
	// 使えない ID（他人の・ない・失敗・価格なし）は、出品を止めずに「参考価格なし」で保存する
	// （AI の補助は出品の邪魔をしない。画面の表示と食い違わないよう、参考価格のジョブ ID の形が壊れているときだけ 400）
	if refJobID != nil {
		ref, ok, err := u.aiJobs.ReferencePriceFor(ctx, sellerID, *refJobID)
		if err != nil {
			slog.Warn("reference price lookup failed", "err", err)
		} else if ok {
			f.Reference = &ref
		}
	}

	itemID, err := u.repo.CreateItem(ctx, sellerID, f, mediaIDs)
	if errors.Is(err, ErrMediaChanged) {
		return Detail{}, errMediaAlreadyAttached
	}
	if err != nil {
		return Detail{}, fmt.Errorf("create item: %w", err)
	}

	// TODO(通知): 出品（listed）したら、通知オンの保存条件（saved_searches.notify_enabled）と照合して
	// saved_search_match 通知を出す（api-design.md 4.4。非同期でもよい）。notification モジュールができたら呼ぶ。

	// 出品したら、条件の合う「探してます」の書き手に知らせる（このリクエストの中で。wanted.go）
	u.notifyWanted(ctx, itemID, sellerID, f)

	return u.detail(ctx, itemID, &sellerID)
}

// GetItem は商品詳細を返す（GET /api/items/{itemId}）。uid は未ログインなら ""。
// スタンバイ品・停止中の商品は出品者本人にしか見えない（他人には 404）。非表示にした商品は誰にも見えない。
func (u *Usecase) GetItem(ctx context.Context, uid, itemID string) (Detail, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return Detail{}, ErrNotFound
	}
	var viewerID *uuid.UUID
	if uid != "" {
		// まだ登録していない人は「未ログイン」と同じに扱う（商品を見るだけなら登録はいらない）
		v, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
		if err != nil {
			return Detail{}, fmt.Errorf("find viewer: %w", err)
		}
		if found {
			viewerID = &v
		}
	}

	d, err := u.detail(ctx, id, viewerID)
	if err != nil {
		return Detail{}, err
	}

	// 閲覧（api-design.md 3 章）：ログイン中で他人の商品なら、閲覧数（同じ人は 1 回）を数え、
	// その日はじめてなら需要ログに view（重み 1）を書く（応答の前に書く。demand.go の record）
	if viewerID != nil && !d.IsMine {
		u.recordView(ctx, *viewerID, id)
	}

	return d, nil
}

// detail は商品を読み、見せてよいかを確かめてから Detail にする。
func (u *Usecase) detail(ctx context.Context, id uuid.UUID, viewerID *uuid.UUID) (Detail, error) {
	rec, err := u.repo.GetItem(ctx, id, viewerID)
	if err != nil {
		return Detail{}, err
	}
	isMine := viewerID != nil && *viewerID == rec.SellerID
	if !visibleTo(rec, isMine) {
		return Detail{}, ErrNotFound
	}

	d := rec.Detail
	d.IsMine = isMine
	if !isMine {
		d.PriceNegotiationMin = nil // 「〇円まで」の下限は出品者本人にだけ見せる
	} else if d.Status == StatusListed {
		// 編集画面の「値下げすると、いいね・保存した ○人にお知らせが届きます」（出品者本人・出品中だけ）
		d.PriceDropAudienceLabel = u.priceDropAudienceLabel(ctx, d.ID, rec.SellerID)
	}
	d.DemandPeopleLabel = u.seekerLabelsFor(ctx, []uuid.UUID{d.ID}, viewerID)[d.ID] // 見ている人の行動は外す（出品者は SQL が外す）
	d.Media = make([]DetailMedia, 0, len(rec.Media))
	for _, m := range rec.Media {
		dm := DetailMedia{ID: m.ID, Type: m.Type, URL: u.store.PublicURL(m.StoragePath), DurationSec: m.DurationSec, Position: m.Position}
		if m.ThumbnailPath != nil {
			dm.ThumbnailURL = u.publicURL(*m.ThumbnailPath)
		}
		d.Media = append(d.Media, dm)
	}
	return d, nil
}

// visibleTo は、その人に商品を見せてよいか。
func visibleTo(rec ItemRecord, isMine bool) bool {
	if rec.Hidden {
		return false
	}
	switch rec.Detail.Status {
	case StatusListed, StatusSold:
		return true
	default: // standby・suspended は本人だけ
		return isMine
	}
}

// UpdateItem は商品を編集する（PATCH /api/items/{itemId}）。送った項目だけ変わる。
// status は standby ⇄ listed だけ変えられる（listed → standby が「出品の取り下げ」）。
func (u *Usecase) UpdateItem(ctx context.Context, uid, itemID string, in ItemInput) (Detail, error) {
	sellerID, rec, err := u.ownItem(ctx, uid, itemID)
	if err != nil {
		return Detail{}, err
	}
	if rec.Detail.Status != StatusStandby && rec.Detail.Status != StatusListed {
		return Detail{}, &ConflictError{Code: "ITEM_NOT_EDITABLE", Message: "売り切れ・停止中の商品は編集できません"}
	}
	masters, err := u.Masters(ctx)
	if err != nil {
		return Detail{}, err
	}

	errs := map[string]string{}
	f := mergeInput(fieldsFromRecord(rec), in, errs)
	var mediaIDs []uuid.UUID
	if in.MediaIDs != nil {
		mediaIDs = parseMediaIDs(in.MediaIDs, errs)
		if mediaIDs == nil {
			mediaIDs = []uuid.UUID{} // 「全部はずす」（nil は「変えない」の意味なので区別する）
		}
	}
	if in.AIJobID != nil {
		errs["aiJobId"] = "not_allowed" // AI の下書きは出品のときだけ使う
	}
	validateFields(&f, masters, errs)
	if len(errs) > 0 {
		return Detail{}, &ValidationError{Fields: errs}
	}

	// 写真の枚数は「入れかえ後」で数える。送られていなければ、いまの写真で数える
	var media []Media
	if mediaIDs != nil {
		if media, err = u.checkMedia(ctx, sellerID, rec.Detail.ID, mediaIDs); err != nil {
			return Detail{}, err
		}
	} else {
		for _, m := range rec.Media {
			media = append(media, Media{ID: m.ID, Type: m.Type})
		}
	}
	if err := checkMediaCounts(f.Status, media); err != nil {
		return Detail{}, err
	}

	// ワンタップ再出品の下書きを出品するとき：同じ買った服からの別の再出品が出品中・売り切れなら止める（relist.go）
	if rec.Detail.Status == StatusStandby && f.Status == StatusListed {
		if err := u.checkRelistPublish(ctx, rec.Detail.ID, sellerID); err != nil {
			return Detail{}, err
		}
	}

	err = u.repo.UpdateItem(ctx, rec.Detail.ID, sellerID, f, mediaIDs)
	if errors.Is(err, ErrMediaChanged) {
		return Detail{}, errMediaAlreadyAttached
	}
	if err != nil {
		return Detail{}, fmt.Errorf("update item: %w", err)
	}

	// 出品中のまま値下げしたら、いいね・保存した人に知らせる（同じ商品・同じ新しい価格は 1 人 1 件まで）。
	// 返事の前に、このリクエストの中で入れる（price.go の notifyPriceDrop）
	if shouldNotifyPriceDrop(rec.Detail.Status, f.Status, rec.Detail.Price, f.Price) {
		u.notifyPriceDrop(ctx, rec.Detail.ID, sellerID, f.Title, *rec.Detail.Price, *f.Price)
	}

	// TODO(通知): standby → listed のときも、POST /items と同じく saved_search_match 通知を出す。

	// standby → listed（新しく出品した）なら、条件の合う「探してます」の書き手に知らせる
	if rec.Detail.Status == StatusStandby && f.Status == StatusListed {
		u.notifyWanted(ctx, rec.Detail.ID, sellerID, f)
	}

	return u.detail(ctx, rec.Detail.ID, &sellerID)
}

// DeleteItem は商品を消す（DELETE /api/items/{itemId}）。
// 取引・DM の履歴がある商品は消さずに非表示にする（requirements.md「出品の取り下げ」）。
// 取引が終わっていない商品は消せない（409 ITEM_IN_TRANSACTION）。
func (u *Usecase) DeleteItem(ctx context.Context, uid, itemID string) error {
	_, rec, err := u.ownItem(ctx, uid, itemID)
	if err != nil {
		return err
	}
	h, err := u.repo.ItemHistory(ctx, rec.Detail.ID)
	if err != nil {
		return fmt.Errorf("item history: %w", err)
	}
	switch {
	case h.HasActiveTransaction:
		return &ConflictError{Code: "ITEM_IN_TRANSACTION", Message: "取引中の商品は削除できません。取引が終わってから削除してください"}
	case h.HasTransaction || h.HasDM:
		if err := u.repo.HideItem(ctx, rec.Detail.ID); err != nil {
			return fmt.Errorf("hide item: %w", err)
		}
	default:
		// TODO(掃除): 写真・動画のファイル（Cloud Storage）はまだ消していない。掃除のジョブで、
		// item_media の行がなくなったファイルを消す（api-design.md 4.12）。
		if err := u.repo.DeleteItem(ctx, rec.Detail.ID); err != nil {
			return fmt.Errorf("delete item: %w", err)
		}
	}
	return nil
}

// ListMyItems は自分の出品を返す（GET /api/users/me/items）。status が nil なら全部（非表示を除く）。
func (u *Usecase) ListMyItems(ctx context.Context, uid string, status *string, cursor *Cursor, limit int) (MyItemsResult, error) {
	sellerID, err := u.userID(ctx, uid)
	if err != nil {
		return MyItemsResult{}, err
	}
	items, err := u.repo.ListSellerItems(ctx, sellerID, status, cursor, limit+1)
	if err != nil {
		return MyItemsResult{}, fmt.Errorf("list my items: %w", err)
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		c := EncodeCursor(Cursor{Sort: sortMine, ListedAt: last.CreatedAt, ID: last.ID})
		next = &c
	}
	ids := make([]uuid.UUID, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	labels := u.seekerLabels(ctx, ids) // 探している人（自分の商品でも 3 人未満は「少数」）
	for i := range items {
		items[i].ThumbnailURL = u.publicURL(items[i].ThumbnailPath)
		items[i].DemandPeopleLabel = labels[items[i].ID]
	}
	if items == nil {
		items = []MySummary{}
	}
	return MyItemsResult{Items: items, NextCursor: next}, nil
}

// ownItem は「自分の商品」を読む。ない・非表示なら ErrNotFound。
// 他人の商品なら ErrForbidden。ただし他人のスタンバイ品は、存在を隠すために ErrNotFound にする。
func (u *Usecase) ownItem(ctx context.Context, uid, itemID string) (uuid.UUID, ItemRecord, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return uuid.Nil, ItemRecord{}, ErrNotFound
	}
	me, err := u.userID(ctx, uid)
	if err != nil {
		return uuid.Nil, ItemRecord{}, err
	}
	rec, err := u.repo.GetItem(ctx, id, &me)
	if err != nil {
		return uuid.Nil, ItemRecord{}, err
	}
	isMine := rec.SellerID == me
	if !visibleTo(rec, isMine) {
		return uuid.Nil, ItemRecord{}, ErrNotFound
	}
	if !isMine {
		return uuid.Nil, ItemRecord{}, ErrForbidden
	}
	return me, rec, nil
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

var errMediaAlreadyAttached = &ConflictError{Code: "MEDIA_ALREADY_ATTACHED", Message: "この写真・動画はすでに別の商品に使われています"}

// checkMedia は、商品に紐づけたいメディアが「自分の・アップロード済みの・ほかの商品に使われていない」ものかを確かめる。
// itemID は編集中の商品（その商品にすでに紐づいているものは OK）。新しく作るときは uuid.Nil。
func (u *Usecase) checkMedia(ctx context.Context, ownerID, itemID uuid.UUID, ids []uuid.UUID) ([]Media, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	found, err := u.repo.MediaByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("find media: %w", err)
	}
	byID := map[uuid.UUID]Media{}
	for _, m := range found {
		byID[m.ID] = m
	}

	media := make([]Media, 0, len(ids))
	for _, id := range ids {
		m, ok := byID[id]
		// ない ID も「他人のもの」と同じ 403 にする（他人のメディアがあるかどうかを教えないため）
		if !ok || m.OwnerID != ownerID {
			return nil, ErrForbidden
		}
		if m.UploadStatus != uploadStatusUploaded {
			return nil, &ConflictError{Code: "MEDIA_NOT_UPLOADED", Message: "アップロードが終わっていない写真・動画があります"}
		}
		if m.ItemID != nil && *m.ItemID != itemID {
			return nil, errMediaAlreadyAttached
		}
		media = append(media, m)
	}
	return media, nil
}

// checkMediaCounts は写真・動画の数を確かめる：写真は 10 枚まで・動画は 1 本まで・出品なら写真が 1 枚以上。
func checkMediaCounts(status string, media []Media) error {
	photos, videos := 0, 0
	for _, m := range media {
		if m.Type == MediaVideo {
			videos++
		} else {
			photos++
		}
	}
	switch {
	case photos > maxPhotosPerItem:
		return &ValidationError{Fields: map[string]string{"mediaIds": "too_many_photos"}}
	case videos > maxVideosPerItem:
		return &ValidationError{Fields: map[string]string{"mediaIds": "too_many_videos"}}
	case status == StatusListed && photos == 0:
		return &ValidationError{Fields: map[string]string{"mediaIds": "photo_required"}}
	}
	return nil
}

// parseMediaIDs は mediaIds を UUID にする。形が違う・同じものが 2 回ある・多すぎるときは errs に書く。
func parseMediaIDs(raw *[]string, errs map[string]string) []uuid.UUID {
	if raw == nil || len(*raw) == 0 {
		return nil
	}
	if len(*raw) > maxMediaIDsPerItemEdit {
		errs["mediaIds"] = "too_many"
		return nil
	}
	ids := make([]uuid.UUID, 0, len(*raw))
	for _, s := range *raw {
		id, err := uuid.Parse(s)
		if err != nil {
			errs["mediaIds"] = "invalid"
			return nil
		}
		if slices.Contains(ids, id) {
			errs["mediaIds"] = "duplicate"
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

// fieldsFromInput は POST の入力を ItemFields にする（必須の項目がなければ errs に書く）。
func fieldsFromInput(in ItemInput, errs map[string]string) ItemFields {
	require := func(name string, ok bool) {
		if !ok {
			errs[name] = "required"
		}
	}
	require("status", in.Status != nil)
	require("title", in.Title != nil)
	require("categoryCode", in.CategoryCode != nil)
	require("condition", in.Condition != nil)
	return mergeInput(ItemFields{GenderTarget: "unisex", PriceNegotiation: NegotiationOK}, in, errs) // 対象を選ばなければ男女兼用
}

// fieldsFromRecord はいまの商品の中身を ItemFields にする（PATCH で送られた項目だけを上書きするため）。
func fieldsFromRecord(rec ItemRecord) ItemFields {
	d := rec.Detail
	f := ItemFields{
		Status:              d.Status,
		Title:               d.Title,
		Description:         d.Description,
		CategoryCode:        d.Category.Code,
		Brand:               d.Brand,
		SizeLabel:           d.SizeLabel,
		Condition:           d.Condition,
		Price:               d.Price,
		ShippingMethod:      d.ShippingMethod,
		GenderTarget:        d.GenderTarget,
		FitHeight:           d.FitHeight,
		PriceNegotiation:    d.PriceNegotiation,
		PriceNegotiationMin: d.PriceNegotiationMin,
	}
	if d.Color != nil {
		f.ColorCode = &d.Color.Code
	}
	if d.Material != nil {
		f.MaterialCode = &d.Material.Code
	}
	return f
}

// mergeInput は送られた項目だけ f を上書きする。文字は前後の空白を取る。
// brand・sizeLabel は空にすると「なし（NULL）」になる。
func mergeInput(f ItemFields, in ItemInput, errs map[string]string) ItemFields {
	if in.Status != nil {
		f.Status = *in.Status
	}
	if in.Title != nil {
		f.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		f.Description = strings.TrimSpace(*in.Description)
	}
	if in.CategoryCode != nil {
		f.CategoryCode = *in.CategoryCode
	}
	if in.ColorCode != nil {
		f.ColorCode = in.ColorCode
	}
	if in.MaterialCode != nil {
		f.MaterialCode = in.MaterialCode
	}
	if in.Brand != nil {
		f.Brand = emptyToNil(*in.Brand)
	}
	if in.SizeLabel != nil {
		f.SizeLabel = emptyToNil(*in.SizeLabel)
	}
	if in.Condition != nil {
		f.Condition = *in.Condition
	}
	if in.Price != nil {
		f.Price = in.Price
	}
	if in.ShippingMethod != nil {
		f.ShippingMethod = in.ShippingMethod
	}
	if in.GenderTarget != nil {
		f.GenderTarget = *in.GenderTarget
	}
	// 値下げ交渉：設定を送ったら下限も一緒に置きかえる（下限だけ送ったら下限だけ変える）
	if in.PriceNegotiation != nil {
		f.PriceNegotiation = *in.PriceNegotiation
		f.PriceNegotiationMin = in.PriceNegotiationMin
	} else if in.PriceNegotiationMin != nil {
		f.PriceNegotiationMin = in.PriceNegotiationMin
	}
	if fh := in.FitHeight; fh != nil {
		if fh.Min == nil || fh.Max == nil {
			errs["fitHeight"] = "min_and_max_required"
		} else {
			source := "seller" // 出品者が入力した（AI の推定をそのまま使ったときは画面が "ai" を送る）
			if fh.Source != nil {
				source = *fh.Source
			}
			f.FitHeight = &FitHeight{Min: *fh.Min, Max: *fh.Max, Source: source}
		}
	}
	return f
}

func emptyToNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// validateFields は商品の中身がルールに合うかを確かめる（POST と PATCH の両方で、上書きしたあとの全体を確かめる）。
func validateFields(f *ItemFields, m Masters, errs map[string]string) {
	if _, ok := errs["status"]; !ok && f.Status != StatusListed && f.Status != StatusStandby {
		errs["status"] = "invalid" // 作る・変えるときに選べるのは listed（出品）と standby（スタンバイ）だけ
	}
	if _, ok := errs["title"]; !ok {
		checkText("title", f.Title, 1, maxTitleLength, false, errs)
	}
	checkText("description", f.Description, 0, maxDescriptionLength, true, errs)
	if f.Brand != nil {
		checkText("brand", *f.Brand, 1, maxBrandLength, false, errs)
	}
	if f.SizeLabel != nil {
		checkText("sizeLabel", *f.SizeLabel, 1, maxSizeLabelLength, false, errs)
	}

	if _, ok := errs["categoryCode"]; !ok {
		// 需要は子カテゴリの粒度で集計するので、出品は子カテゴリ（ジャケットなど）だけ選べる
		if !slices.ContainsFunc(m.Categories, func(c Category) bool { return c.Code == f.CategoryCode && c.ParentCode != nil }) {
			errs["categoryCode"] = "invalid"
		}
	}
	if f.ColorCode != nil && !slices.ContainsFunc(m.Colors, func(c ColorRef) bool { return c.Code == *f.ColorCode }) {
		errs["colorCode"] = "invalid"
	}
	if f.MaterialCode != nil && !slices.ContainsFunc(m.Materials, func(c CodeName) bool { return c.Code == *f.MaterialCode }) {
		errs["materialCode"] = "invalid"
	}
	if _, ok := errs["condition"]; !ok && (f.Condition < 1 || f.Condition > 6) {
		errs["condition"] = "out_of_range"
	}

	switch {
	case f.Price != nil && (*f.Price < minPrice || *f.Price > maxPrice):
		errs["price"] = "out_of_range"
	case f.Price == nil && f.Status == StatusListed:
		errs["price"] = "required" // 出品するなら価格が必要（スタンバイは未定でよい）
	}
	switch {
	case f.ShippingMethod != nil && !slices.Contains(shippingMethods, *f.ShippingMethod):
		errs["shippingMethod"] = "invalid"
	case f.ShippingMethod == nil && f.Status == StatusListed:
		errs["shippingMethod"] = "required"
	}
	if !slices.Contains(genderTargets, f.GenderTarget) {
		errs["genderTarget"] = "invalid"
	}
	checkNegotiation(f, errs)

	if fh := f.FitHeight; fh != nil {
		switch {
		case fh.Min < minFitHeight || fh.Min > maxFitHeight || fh.Max < minFitHeight || fh.Max > maxFitHeight:
			errs["fitHeight"] = "out_of_range"
		case fh.Min > fh.Max:
			errs["fitHeight"] = "min_greater_than_max"
		case !slices.Contains(fitSources, fh.Source):
			errs["fitHeight"] = "invalid_source"
		}
	}
}

// checkText は文字の長さ（min〜max 文字）と、使えない文字がないかを確かめる。
// multiline なら改行とタブだけは許す（説明文）。
func checkText(name, s string, min, max int, multiline bool, errs map[string]string) {
	n := utf8.RuneCountInString(s)
	switch {
	case !utf8.ValidString(s):
		errs[name] = "invalid_encoding"
	case n < min:
		errs[name] = "required"
	case n > max:
		errs[name] = "too_long"
	case strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t' || r == '\r'))
	}):
		errs[name] = "invalid"
	}
}
