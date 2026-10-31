// Package gemini は Vertex AI の Gemini を呼ぶ道具（docs/architecture.md）。
// 業務のことは知らない。「指示文と画像を渡して、決めた形（JSON スキーマ）の JSON を返してもらう」だけ。
// もう 1 つ、「Google 検索で調べて、根拠のページつきで答えてもらう」（SearchWeb。search.go）もある。
//
//   - 認証：Application Default Credentials（Cloud Run ならサービスアカウント、
//     手元なら `gcloud auth application-default login`）。鍵ファイルはいらない
//   - 1 回の呼び出しは 30 秒で打ち切る（attemptTimeout）。動画のように長くかかるものは Request.Timeout で延ばす
//   - 混み合っている・一時的な失敗（429・500・502・503・504）なら 1 回だけやり直す
//
// 使う側（ai モジュール）は Generator インターフェースだけを知っているので、テストでは偽物に差し替えられる。
package gemini

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/genai"
)

// 呼び出しの時間の決まり。
const (
	attemptTimeout = 30 * time.Second // 1 回の呼び出しの上限
	retryWait      = 1 * time.Second  // やり直す前に少し待つ
)

// Image は Gemini に中身（バイト）ごと渡すファイル 1 つ。ふつうは画像だが、手元の開発では小さな動画もこれで渡す。
type Image struct {
	MIMEType string // image/jpeg・video/mp4 など
	Data     []byte
}

// File は Cloud Storage に置いたファイル（動画など）を、gs://バケット/場所 のまま渡すもの。
// Go はダウンロードせず、Vertex AI が直接読む（大きな動画をサーバーのメモリに載せないため）。
type File struct {
	URI      string // gs://... の場所
	MIMEType string // video/mp4 など
}

// Request は 1 回の呼び出しで渡すもの。
type Request struct {
	System string         // システムの指示（役割・ルール）
	Prompt string         // ユーザーとしての指示
	Images []Image        // 画像（指示の前に並べる）
	Files  []File         // Cloud Storage のファイル（画像のあと・指示の前に並べる）
	Schema map[string]any // 返してほしい JSON の形（JSON Schema）。enum で選択肢を絞れる
	// Fast は「ほとんど考えさせず、すぐ答えてもらう」（キーワードの正規化のように、検索の途中で待たせたくない短い仕事用）
	Fast bool
	// Timeout は 1 回の呼び出しの上限。0 なら 30 秒（attemptTimeout）。動画の解析のように長くかかるものだけ延ばす
	Timeout time.Duration
}

// Result は Gemini の答え。
type Result struct {
	JSON         string // Schema の形の JSON（文字列のまま。読み取りと中身の確認は使う側が行う）
	ModelVersion string // 実際に答えたモデルの版（わかれば）
	InputTokens  int    // 渡したもの（画像・文字）のトークン数
	OutputTokens int    // 答え（考えた分も含む）のトークン数
}

// Generator は「JSON を作ってもらう」もの。本物は *Client、テストでは偽物。
type Generator interface {
	GenerateJSON(ctx context.Context, req Request) (Result, error)
	// Model は使っているモデルの名前（ai_jobs.model に記録する）。
	Model() string
}

// ErrEmptyResponse は Gemini が中身のない答えを返したこと（安全のため止められた、など）。
var ErrEmptyResponse = errors.New("gemini returned no content")

// generateFunc は genai の GenerateContent と同じ形。テストで差し替えるために変数にしている。
type generateFunc func(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error)

// Client は Vertex AI の Gemini を呼ぶ本物の Generator。
type Client struct {
	model         string
	generate      generateFunc
	timeout       time.Duration
	searchTimeout time.Duration // Google 検索つきの呼び出しの上限（search.go）
	wait          time.Duration
}

// New は Vertex AI につなぐクライアントを作る。project・location は GCP のプロジェクト ID とリージョン
// （環境変数 GOOGLE_CLOUD_PROJECT・GOOGLE_CLOUD_LOCATION）、model は GEMINI_MODEL。
func New(ctx context.Context, project, location, model string) (*Client, error) {
	if project == "" || location == "" || model == "" {
		return nil, errors.New("gemini: project, location and model are required")
	}
	c, err := genai.NewClient(ctx, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  project,
		Location: location,
	})
	if err != nil {
		return nil, fmt.Errorf("create genai client: %w", err)
	}
	return &Client{model: model, generate: c.Models.GenerateContent, timeout: attemptTimeout,
		searchTimeout: searchAttemptTimeout, wait: retryWait}, nil
}

func (c *Client) Model() string { return c.model }

// GenerateJSON は画像と指示を渡し、Schema の形の JSON を返してもらう。
// 一時的な失敗なら 1 回だけやり直す。こちらの 30 秒の打ち切りではやり直さない（さらに 30 秒待たせないため）。
func (c *Client) GenerateJSON(ctx context.Context, req Request) (Result, error) {
	contents, config := buildCall(req)

	timeout := c.timeout
	if req.Timeout > 0 {
		timeout = req.Timeout
	}
	res, err := c.attempt(ctx, contents, config, timeout)
	if err != nil && isTransient(err) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(c.wait):
		}
		res, err = c.attempt(ctx, contents, config, timeout)
	}
	if err != nil {
		return Result{}, err
	}
	return parseResponse(res)
}

// attempt は 1 回だけ呼ぶ（timeout で打ち切り。ふつうは 30 秒）。
func (c *Client) attempt(ctx context.Context, contents []*genai.Content, config *genai.GenerateContentConfig, timeout time.Duration) (*genai.GenerateContentResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := c.generate(ctx, c.model, contents, config)
	if err != nil {
		return nil, fmt.Errorf("gemini generate (%s): %w", c.model, err)
	}
	return res, nil
}

// buildCall は Request を genai の形にする。画像を先に、指示を後ろに置く（画像についての質問は、この順のほうが答えが安定する）。
func buildCall(req Request) ([]*genai.Content, *genai.GenerateContentConfig) {
	parts := make([]*genai.Part, 0, len(req.Images)+len(req.Files)+1)
	for _, img := range req.Images {
		parts = append(parts, genai.NewPartFromBytes(img.Data, img.MIMEType))
	}
	for _, f := range req.Files {
		parts = append(parts, genai.NewPartFromURI(f.URI, f.MIMEType))
	}
	parts = append(parts, genai.NewPartFromText(req.Prompt))

	temperature := float32(0.2) // 下書きなので、毎回ばらつかないよう低めにする
	config := &genai.GenerateContentConfig{
		Temperature:        &temperature,
		ResponseMIMEType:   "application/json",
		ResponseJsonSchema: req.Schema,
		// 写真を見て項目を埋めるだけなので、深く考えさせず速さを優先する
		ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelLow},
	}
	if req.Fast {
		config.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelMinimal}
	}
	if req.System != "" {
		config.SystemInstruction = genai.NewContentFromText(req.System, genai.RoleUser)
	}
	return []*genai.Content{genai.NewContentFromParts(parts, genai.RoleUser)}, config
}

// parseResponse は答えから JSON の文字列とトークン数を取り出す。
func parseResponse(res *genai.GenerateContentResponse) (Result, error) {
	if res == nil {
		return Result{}, ErrEmptyResponse
	}
	text := strings.TrimSpace(res.Text())
	if text == "" {
		reason := ""
		if len(res.Candidates) > 0 {
			reason = string(res.Candidates[0].FinishReason)
		} else if res.PromptFeedback != nil {
			reason = string(res.PromptFeedback.BlockReason)
		}
		return Result{}, fmt.Errorf("%w (reason=%q)", ErrEmptyResponse, reason)
	}
	out := Result{JSON: text, ModelVersion: res.ModelVersion}
	if u := res.UsageMetadata; u != nil {
		out.InputTokens = int(u.PromptTokenCount)
		// 考えた分（thoughts）も料金は「出力」として数えられるので足しておく
		out.OutputTokens = int(u.CandidatesTokenCount + u.ThoughtsTokenCount)
	}
	return out, nil
}

// isTransient は「少し待てば通るかもしれない」失敗か。
func isTransient(err error) bool {
	var apiErr genai.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case 429, 500, 502, 503, 504:
			return true
		}
		return false // 400（頼み方がおかしい）・403（権限がない）・404（モデルがない）などは、やり直しても同じ
	}
	// こちらの 30 秒の打ち切り（context.DeadlineExceeded）はやり直さない。
	// それ以外の通信の失敗（接続が切れた、など）は 1 回だけやり直す。
	return !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)
}
