package gemini

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/genai"
)

// Google 検索で調べてもらう呼び出し（Grounding with Google Search）。
//
// 構造化出力（JSON スキーマ）と一緒に使うと、gemini-3.5-flash では「どの文がどのページに基づくか」
// （groundingChunks・groundingSupports）が返ってこなかった（2026-10-30 に手元で確かめた。webSearchQueries と
// searchEntryPoint だけは返る）。根拠のページと結び付けられないと「確かめられた情報だけ出す」ができないので、
// ここでは JSON スキーマを使わず、ふつうの文章で答えてもらう。答えの形（1 行に 1 つの JSON など）は使う側が指示し、
// 読み取りも使う側が厳しく行う。

// SearchRequest は Google 検索つきの 1 回の呼び出しで渡すもの。
type SearchRequest struct {
	System string // システムの指示（役割・ルール・答えの形）
	Prompt string // ユーザーとしての指示
}

// SearchSource は根拠になったウェブページ（groundingChunks の web）。
type SearchSource struct {
	Title  string // ページの題名（Vertex ではドメイン名のことが多い）
	Domain string
	URL    string // Google が用意した転送用の URL（vertexaisearch.cloud.google.com/grounding-api-redirect/...）
}

// SearchSupport は「答えのこの部分は、このページに基づく」という対応（groundingSupports）。
// Start・End は SearchResult.Text の中のバイトの位置（Gemini の segment と同じ数え方）。
type SearchSupport struct {
	Start, End    int
	Text          string
	SourceIndexes []int // SearchResult.Sources の何番目か
}

// SearchResult は Google 検索つきの答え。
type SearchResult struct {
	Text     string          // 答えの文章（考えた途中の文は除く）
	Sources  []SearchSource  // 根拠のページ
	Supports []SearchSupport // 答えの部分とページの対応
	Queries  []string        // Gemini が実際に検索した言葉（webSearchQueries）
	// SuggestionsHTML は Google 検索の候補（searchEntryPoint.renderedContent）。
	// 根拠つきの答えを見せるときは、Google の決まりで必ずこれも見せる（中身を変えずに）。
	SuggestionsHTML string
	ModelVersion    string
	InputTokens     int
	OutputTokens    int
}

// Searcher は「Google 検索で調べて答えてもらう」もの。本物は *Client、テストでは偽物。
type Searcher interface {
	SearchWeb(ctx context.Context, req SearchRequest) (SearchResult, error)
	Model() string
}

// searchAttemptTimeout は検索つきの 1 回の上限。検索してから答えるので、ふつうの呼び出し（30 秒）より少し長くする。
const searchAttemptTimeout = 45 * time.Second

// SearchWeb は Google 検索を道具として渡して答えてもらう。一時的な失敗なら 1 回だけやり直す（GenerateJSON と同じ）。
func (c *Client) SearchWeb(ctx context.Context, req SearchRequest) (SearchResult, error) {
	contents, config := buildSearchCall(req)
	timeout := c.searchTimeout
	if timeout == 0 { // テストで作った Client（timeout だけ決めてある）
		timeout = c.timeout
	}

	call := func() (*genai.GenerateContentResponse, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		res, err := c.generate(ctx, c.model, contents, config)
		if err != nil {
			return nil, fmt.Errorf("gemini search (%s): %w", c.model, err)
		}
		return res, nil
	}
	res, err := call()
	if err != nil && isTransient(err) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return SearchResult{}, ctx.Err()
		case <-time.After(c.wait):
		}
		res, err = call()
	}
	if err != nil {
		return SearchResult{}, err
	}
	return parseSearchResponse(res)
}

// buildSearchCall は SearchRequest を genai の形にする。道具は Google 検索だけ。
func buildSearchCall(req SearchRequest) ([]*genai.Content, *genai.GenerateContentConfig) {
	config := &genai.GenerateContentConfig{
		Tools: []*genai.Tool{{GoogleSearch: &genai.GoogleSearch{}}},
		// 温度は決めない（Gemini 3 は既定の 1.0 がすすめられていて、下げると検索の使い方がおかしくなることがあるため）。
		// 調べて書き写すだけなので、深く考えさせない
		ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelLow},
	}
	if req.System != "" {
		config.SystemInstruction = genai.NewContentFromText(req.System, genai.RoleUser)
	}
	return []*genai.Content{genai.NewContentFromText(req.Prompt, genai.RoleUser)}, config
}

// parseSearchResponse は答えの文章と、根拠のページ・対応・検索の言葉・検索の候補を取り出す。
func parseSearchResponse(res *genai.GenerateContentResponse) (SearchResult, error) {
	if res == nil || len(res.Candidates) == 0 || res.Candidates[0].Content == nil {
		reason := ""
		if res != nil && len(res.Candidates) > 0 {
			reason = string(res.Candidates[0].FinishReason)
		} else if res != nil && res.PromptFeedback != nil {
			reason = string(res.PromptFeedback.BlockReason)
		}
		return SearchResult{}, fmt.Errorf("%w (reason=%q)", ErrEmptyResponse, reason)
	}
	cand := res.Candidates[0]

	// 文章をつなげる。segment の位置は「何番目の part の何バイト目」なので、part ごとの始まりを覚えておく
	var b strings.Builder
	partStart := make([]int, len(cand.Content.Parts))
	partUsed := make([]bool, len(cand.Content.Parts))
	for i, p := range cand.Content.Parts {
		partStart[i] = b.Len()
		if p == nil || p.Thought || p.Text == "" {
			continue
		}
		partUsed[i] = true
		b.WriteString(p.Text)
	}
	out := SearchResult{Text: b.String(), ModelVersion: res.ModelVersion}
	if strings.TrimSpace(out.Text) == "" {
		return SearchResult{}, fmt.Errorf("%w (reason=%q)", ErrEmptyResponse, string(cand.FinishReason))
	}
	if u := res.UsageMetadata; u != nil {
		out.InputTokens = int(u.PromptTokenCount + u.ToolUsePromptTokenCount)
		out.OutputTokens = int(u.CandidatesTokenCount + u.ThoughtsTokenCount)
	}

	gm := cand.GroundingMetadata
	if gm == nil {
		return out, nil // 検索しなかった（根拠なし）。使う側で「根拠のない答え」として捨てる
	}
	out.Queries = append(out.Queries, gm.WebSearchQueries...)
	if gm.SearchEntryPoint != nil {
		out.SuggestionsHTML = gm.SearchEntryPoint.RenderedContent
	}
	// 根拠のページ。web 以外（地図など）や URL のないものは、番号をそろえるために空のまま入れておく
	for _, ch := range gm.GroundingChunks {
		var s SearchSource
		if ch != nil && ch.Web != nil {
			s = SearchSource{Title: ch.Web.Title, Domain: ch.Web.Domain, URL: ch.Web.URI}
		}
		out.Sources = append(out.Sources, s)
	}
	for _, sp := range gm.GroundingSupports {
		if sp == nil || sp.Segment == nil {
			continue
		}
		seg := sp.Segment
		pi := int(seg.PartIndex)
		if pi < 0 || pi >= len(partStart) || !partUsed[pi] {
			continue
		}
		start, end := partStart[pi]+int(seg.StartIndex), partStart[pi]+int(seg.EndIndex)
		if start < 0 || end > len(out.Text) || start >= end {
			continue
		}
		var idx []int
		for _, i := range sp.GroundingChunkIndices {
			if int(i) >= 0 && int(i) < len(out.Sources) {
				idx = append(idx, int(i))
			}
		}
		if len(idx) == 0 {
			continue
		}
		out.Supports = append(out.Supports, SearchSupport{Start: start, End: end, Text: seg.Text, SourceIndexes: idx})
	}
	return out, nil
}
