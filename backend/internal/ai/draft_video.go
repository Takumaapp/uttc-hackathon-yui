package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// しゃべるだけ出品（POST /api/ai/listing-drafts/video。api-design.md 4.11）。
//
// 出品者が話しながら撮った動画から、写真の下書きと同じ形の下書きを作る。映像に加えて「話した内容」
// （サイズ感・傷や汚れ・いつ買ったか など）も下書きに入れる。話していないこと・映っていないことは作らない。
//
//   - Gemini はリクエストの中で呼び、終わってから下書きを返す（数十秒かかることがある。画面は「解析中」を出して待つ）。
//     応答を返したあと裏（goroutine）で動かすと、Cloud Run は応答のあと CPU をほぼ止めるので途中で切れる
//     （DM の AI 回答で起きたこと。internal/dm/ai.go・PR #15）。そのため受け付けだけして後で取りに来る形（非同期）にはしない。
//   - 動画は本番（Cloud Storage）なら gs:// の場所のまま Gemini に渡す（Go はダウンロードしない）。
//     手元（STORAGE_BACKEND=local）は Gemini が手元のファイルを読めないので、小さな動画（20MB まで）だけ中身を渡す。

// promptVersionVideo は動画の下書きのプロンプトの版（ai_jobs.prompt_version）。
const promptVersionVideo = "listing_draft_video_v3"

const (
	videoRateLimitPerHour = 10                // 1 人 1 時間あたりの動画の下書きの回数（写真より重いので少なめ）
	videoDraftTimeout     = 120 * time.Second // 動画の下書き全体の上限（Cloud Run のリクエストの上限 300 秒より十分短く）
	videoGeminiTimeout    = 110 * time.Second // Gemini の 1 回の呼び出しの上限（全体の上限の中に収める）
	maxInlineVideoBytes   = 20 << 20          // 手元で中身を渡すときの上限（Gemini に直接送れる大きさの目安）
	maxTranscriptLength   = 2000              // 聞き取った話の内容の上限（文字）
)

// VideoDraftResult は POST /api/ai/listing-drafts/video のレスポンス。
type VideoDraftResult struct {
	JobID      uuid.UUID `json:"jobId"`
	Status     string    `json:"status"` // いつも succeeded（失敗はエラーで返す）
	Draft      Draft     `json:"draft"`
	Transcript string    `json:"transcript"` // 動画で話していた内容（AI の聞き取り。話していなければ ""）
	MediaID    uuid.UUID `json:"mediaId"`
}

// gsLocator は gs:// の住所を作れる置き場所（本番の storage.GCS が満たす。手元の Local は満たさない）。
type gsLocator interface {
	GSURI(key string) string
}

// videoOutput は Gemini に返してもらう JSON（写真の下書きの項目 ＋ 聞き取った内容）。
type videoOutput struct {
	aiOutput
	Transcript string `json:"transcript"`
}

// videoDraftSchema は写真の下書きのスキーマに「transcript」を足したもの。
func videoDraftSchema(m item.Masters) map[string]any {
	s := draftSchema(m)
	props := maps.Clone(s["properties"].(map[string]any))
	props["description"] = map[string]any{"type": "string",
		"description": "商品の説明。【商品の特徴】【サイズ・素材】【実寸】【状態】【出品者のコメント】【おすすめの着こなし】の順。300〜800文字が目安、1000文字以内"}
	props["transcript"] = map[string]any{"type": "string",
		"description": "動画で出品者が話した内容の聞き取り（話した言葉のまま、日本語で。話していなければ空文字）"}
	s["properties"] = props
	s["required"] = append(append([]string{}, s["required"].([]string)...), "transcript")
	return s
}

// systemPromptVideo は動画から下書きを作るときの Gemini の役割とルール（写真の systemPrompt と同じ書き方のきまり）。
const systemPromptVideo = `あなたは日本のフリマアプリ（メルカリのようなアプリ）で、服や靴の出品を手伝うアシスタントです。
出品者が商品を映しながら話した動画を見て・聞いて、出品フォームの下書きを作ります。出品者はあとで内容を確認・修正します。

使ってよい情報は 2 つだけです：
- 映像で見えること（形・色・デザイン・タグの文字・傷や汚れ）
- 出品者が動画の中で話したこと（サイズ感・着用回数・購入時期・傷や汚れ・自分の身長で着たときの感じ など）

守ること：
- 映像にも話にもないことは作らない。ブランド・サイズ・素材・購入時期・着用回数などを推測で書かない。
- 話した内容は出品者本人の申告として扱い、説明文では「（出品者より）」のように話した内容だとわかる書き方にする。聞き取れなかった部分は使わない。
- 話した内容と映像が食い違うときは、映像で確かめられることを優先し、食い違いは自信を low にする。
- ブランドは、タグ・ロゴで名前がはっきり読めるか、出品者がはっきり言ったときだけ書き、その根拠を brandEvidence に書く（例：「左胸のロゴ」「出品者の発言」）。根拠がなければ brand も brandEvidence も空文字にし、デザインから推測して書かない。
- サイズ表記は、タグで読めるか、出品者が言ったときだけ書く（例：M、L、26.5cm、38）。それ以外は空文字。話しただけで映像で確かめられないときは、自信を medium にする。
- 素材は、タグの品質表示が読めるか出品者が言えばそれに従う。どちらもなければ見た目から一番近いものを選び、自信を low にする。まったくわからなければ unknown。
- 色は一番広い面積の色を選ぶ。柄物・配色がはっきり複数ある物は multi にし、containedColorCodes に含まれる色を入れる。ボルドー→red、キャメル→brown のように近い色にまとめる。
- 傷・汚れ・毛玉・色あせなど、映像で見える点と、出品者が話した気になる点は、説明文に正直に書く。見えないのに「傷なし」と言い切らない。
- 状態は映像と話から判断する。新品タグが付いている・出品者が「新品・未使用」と言ったなど確かな根拠がなければ 1（新品・未使用）にしない。
- タイトルはメルカリでよくある自然な日本語にする（例：「ブランド名 商品の種類 色 サイズ」の順。わからない部分は省く）。40文字以内。絵文字や【】の多用はしない。
- 説明は、次の見出しの順に、買い手が知りたいことを具体的に書く（全体で 300〜800 文字が目安）。見出しは【】で囲み、見出しのあとは改行する。
  【商品の特徴】2〜3 文。服の種類と、映像で見えるデザインの特徴を具体的に書く（襟・ボタン・ポケット・フード・シルエット・丈 など）。
  【サイズ・素材】「・」で始まる行。タグで読めたものは「（タグより）」、話したものは「（出品者より）」と付ける。わからないものは行ごと書かない。合う身長の目安を推定したら「・サイズ感の目安：身長 165〜175cm くらい」と書く。
  【実寸】出品者が話した実寸があれば、その数字だけを書く。話していなければ、この見出しも項目も書かない。「着丈：　cm」のように数字のない空欄は、そのまま出品されてしまうので絶対に書かない。数字を作らない。
  【状態】まず状態のランク名を書き、次に映像で確かめた点と、出品者が話した点を「・」の行で書く。気になる点は場所と程度を具体的に。
  【出品者のコメント】出品者が話した内容のうち、買い手に役立つこと（購入時期・着用回数・着たときのサイズ感・手放す理由など）を 1〜3 文で。話していなければこの見出しごと書かない。
  【おすすめの着こなし】1〜2 文。合う季節やシーン、合わせやすいアイテムを一般的に提案する。
  最後に「動画で状態をご確認ください。」で締める。
  誇張した宣伝文句（「激レア」「大人気」など）は使わない。「不明」とも書かない。
- 説明文・着こなしの提案は、決めた項目（genderTarget・materialCode・色・カテゴリ）と食い違わないようにする（メンズに女性向けの着こなしを提案しない等）。素材が確かでないときは、素材タグと説明文を同じ言い方にそろえ、「レザー」と言い切らず「レザー調」などと書く。
- 合う身長の目安は、出品者が「身長 170cm の自分でちょうど」のように話していればそれを一番の根拠にする（例：前後 5cm）。なければ服の種類・サイズ表記・丈から大まかに推定する。靴や推定できない物は 0。
- 価格の目安は、日本の中古フリマでの相場を大まかに。出品者が希望の価格を言ったらそれを使う。わからなければ 0。
- transcript には、出品者が話した言葉を聞き取ったまま書く（話していなければ空文字）。
- 自信（confidence）は正直に。推測で決めた項目は low にする。` + safetyPrompt

// buildVideoPrompt は動画のあとに渡す指示（マスタの選択肢を含む）を作る。
func buildVideoPrompt(m item.Masters, durationSec *int) string {
	var b strings.Builder
	if durationSec != nil {
		fmt.Fprintf(&b, "商品の動画（約%d秒）があります。", *durationSec)
	} else {
		b.WriteString("商品の動画があります。")
	}
	b.WriteString("映像と、出品者が話している声の両方を使って、次の選択肢から選び、決められた JSON の形で下書きを返してください。\n\n")
	writeChoices(&b, m)
	return b.String()
}

// parseVideoDraft は Gemini の答えを読み、写真と同じルールで下書きにする。聞き取った内容も返す。
func parseVideoDraft(raw string, m item.Masters, hint *DraftHint) (Draft, string, error) {
	var out videoOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Draft{}, "", fmt.Errorf("parse gemini json: %w", err)
	}
	d := validateDraft(out.aiOutput, m)
	applyHint(&d, hint) // 写真と同じ（プロフィール由来のゆるいヒントは、AI が high と言っていなければ直す）
	return d, cleanText(out.Transcript, maxTranscriptLength, true), nil
}

// DraftFromVideo は動画から出品の下書きを作る（POST /api/ai/listing-drafts/video）。
//
// hint は任意（プロフィール由来のゆるいヒント。DraftHint.Soft）。
//
//  1. 動画の ID を確かめる（自分の・アップロード済みの・動画）
//  2. 使いすぎ防止（1 人 1 時間 10 回まで）
//  3. ai_jobs に「実行中」で記録してから Gemini を呼ぶ（最大 120 秒。リクエストの中で待つ）
//  4. 答えをマスタと照らして下書きにし、ai_jobs に結果を書く
func (u *Usecase) DraftFromVideo(ctx context.Context, uid, rawMediaID string, hint *DraftHint) (VideoDraftResult, error) {
	hint = hint.normalize()
	if strings.TrimSpace(rawMediaID) == "" {
		return VideoDraftResult{}, &ValidationError{Fields: map[string]string{"mediaId": "required"}}
	}
	mediaID, err := uuid.Parse(rawMediaID)
	if err != nil {
		return VideoDraftResult{}, &ValidationError{Fields: map[string]string{"mediaId": "invalid"}}
	}
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return VideoDraftResult{}, err
	}
	found, err := u.catalog.MediaByIDs(ctx, []uuid.UUID{mediaID})
	if err != nil {
		return VideoDraftResult{}, fmt.Errorf("find media: %w", err)
	}
	if len(found) == 0 || found[0].OwnerID != userID {
		return VideoDraftResult{}, ErrForbidden // 他人の・ない動画は同じ 403（あるかどうかを教えない）
	}
	video := found[0]
	switch {
	case video.Type != item.MediaVideo:
		return VideoDraftResult{}, &ValidationError{Fields: map[string]string{"mediaId": "video_only"}}
	case !video.IsUploaded():
		return VideoDraftResult{}, &ValidationError{Fields: map[string]string{"mediaId": "not_uploaded"}}
	}

	n, err := u.repo.CountRecentJobs(ctx, userID, JobListingDraftVideo, u.now().Add(-time.Hour))
	if err != nil {
		return VideoDraftResult{}, fmt.Errorf("count recent ai jobs: %w", err)
	}
	if n >= videoRateLimitPerHour {
		return VideoDraftResult{}, ErrVideoRateLimited
	}

	if u.gen == nil {
		slog.Warn("video draft requested but Gemini is not configured (GOOGLE_CLOUD_PROJECT is empty)")
		return VideoDraftResult{}, ErrUnavailable
	}
	masters, err := u.catalog.Masters(ctx)
	if err != nil {
		return VideoDraftResult{}, fmt.Errorf("load masters: %w", err)
	}

	req := gemini.Request{
		System:  systemPromptVideo,
		Prompt:  buildVideoPrompt(masters, video.DurationSec),
		Schema:  videoDraftSchema(masters),
		Timeout: videoGeminiTimeout,
	}
	via := "gs_uri"
	if loc, ok := u.store.(gsLocator); ok {
		// 本番：Vertex AI に Cloud Storage から直接読んでもらう（Go はダウンロードしない）
		req.Files = []gemini.File{{URI: loc.GSURI(video.StoragePath), MIMEType: video.ContentType}}
	} else {
		// 手元：Gemini は手元のファイルを読めないので、小さな動画だけ中身を渡す
		via = "inline"
		data, err := u.store.Read(ctx, video.StoragePath, maxInlineVideoBytes)
		if errors.Is(err, storage.ErrTooLarge) {
			slog.Warn("local video is too large to send to Gemini inline; use a video under 20MB on STORAGE_BACKEND=local",
				"mediaId", video.ID)
			return VideoDraftResult{}, ErrUnavailable
		}
		if err != nil {
			return VideoDraftResult{}, fmt.Errorf("read video %s: %w", video.ID, err)
		}
		req.Images = []gemini.Image{{MIMEType: video.ContentType, Data: data}}
	}

	input, _ := json.Marshal(map[string]any{ // 動画そのものは入れない（db-design.md 1.15）
		"mediaId":     video.ID,
		"storagePath": video.StoragePath,
		"contentType": video.ContentType,
		"durationSec": video.DurationSec,
		"via":         via,
	})

	ctx, cancel := context.WithTimeout(ctx, videoDraftTimeout)
	defer cancel()
	out, err := u.runDraft(ctx, draftCall{
		userID: userID, jobType: JobListingDraftVideo, promptVersion: promptVersionVideo, input: input, req: req,
		parse: func(raw string) (Draft, string, error) { return parseVideoDraft(raw, masters, hint) },
	})
	if err != nil {
		return VideoDraftResult{}, err
	}
	return VideoDraftResult{JobID: out.jobID, Status: StatusSucceeded, Draft: out.draft, Transcript: out.transcript,
		MediaID: video.ID}, nil
}
