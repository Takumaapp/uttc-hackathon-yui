package gemini

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/genai"
)

// okResponse は JSON とトークン数の入った、ふつうの答え。
func okResponse(text string) *genai.GenerateContentResponse {
	return &genai.GenerateContentResponse{
		Candidates:    []*genai.Candidate{{Content: genai.NewContentFromText(text, genai.RoleModel)}},
		ModelVersion:  "test-model-001",
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 1200, CandidatesTokenCount: 150, ThoughtsTokenCount: 50},
	}
}

// fakeClient は generate を偽物にした Client。呼ばれた回数を数え、決めた順に答えを返す。
func fakeClient(answers ...func() (*genai.GenerateContentResponse, error)) (*Client, *int) {
	calls := 0
	c := &Client{model: "test-model", timeout: time.Second, wait: time.Millisecond}
	c.generate = func(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		i := calls
		calls++
		if i >= len(answers) {
			return nil, errors.New("too many calls")
		}
		return answers[i]()
	}
	return c, &calls
}

func TestGenerateJSONParsesUsage(t *testing.T) {
	c, calls := fakeClient(func() (*genai.GenerateContentResponse, error) { return okResponse(` {"a":1} `), nil })
	res, err := c.GenerateJSON(context.Background(), Request{Prompt: "p", Images: []Image{{MIMEType: "image/jpeg", Data: []byte{1}}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON != `{"a":1}` || res.InputTokens != 1200 || res.OutputTokens != 200 || res.ModelVersion != "test-model-001" || *calls != 1 {
		t.Errorf("got %+v (calls=%d)", res, *calls)
	}
}

func TestGenerateJSONRetriesOnceOnTransientError(t *testing.T) {
	c, calls := fakeClient(
		func() (*genai.GenerateContentResponse, error) {
			return nil, genai.APIError{Code: 503, Status: "UNAVAILABLE"}
		},
		func() (*genai.GenerateContentResponse, error) { return okResponse(`{}`), nil },
	)
	if _, err := c.GenerateJSON(context.Background(), Request{Prompt: "p"}); err != nil {
		t.Fatalf("want success after retry: %v", err)
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2", *calls)
	}
}

func TestGenerateJSONGivesUpAfterSecondFailure(t *testing.T) {
	fail := func() (*genai.GenerateContentResponse, error) { return nil, genai.APIError{Code: 429} }
	c, calls := fakeClient(fail, fail)
	if _, err := c.GenerateJSON(context.Background(), Request{Prompt: "p"}); err == nil {
		t.Fatal("want error")
	}
	if *calls != 2 {
		t.Errorf("calls = %d, want 2 (1 retry only)", *calls)
	}
}

func TestGenerateJSONDoesNotRetryPermanentErrors(t *testing.T) {
	for _, err := range []error{genai.APIError{Code: 400}, genai.APIError{Code: 404}, context.Canceled} {
		c, calls := fakeClient(func() (*genai.GenerateContentResponse, error) { return nil, err })
		if _, got := c.GenerateJSON(context.Background(), Request{Prompt: "p"}); got == nil {
			t.Errorf("%v: want error", err)
		}
		if *calls != 1 {
			t.Errorf("%v: calls = %d, want 1", err, *calls)
		}
	}
}

func TestGenerateJSONEmptyResponse(t *testing.T) {
	c, _ := fakeClient(func() (*genai.GenerateContentResponse, error) {
		return &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{FinishReason: genai.FinishReasonSafety}}}, nil
	})
	_, err := c.GenerateJSON(context.Background(), Request{Prompt: "p"})
	if !errors.Is(err, ErrEmptyResponse) {
		t.Errorf("got %v, want ErrEmptyResponse", err)
	}
}

func TestBuildCallPutsImagesBeforePrompt(t *testing.T) {
	contents, config := buildCall(Request{System: "sys", Prompt: "p", Images: []Image{{MIMEType: "image/png", Data: []byte{1}}},
		Schema: map[string]any{"type": "object"}})
	parts := contents[0].Parts
	if len(parts) != 2 || parts[0].InlineData == nil || parts[0].InlineData.MIMEType != "image/png" || parts[1].Text != "p" {
		t.Errorf("parts: %+v", parts)
	}
	if config.ResponseMIMEType != "application/json" || config.ResponseJsonSchema == nil || config.SystemInstruction == nil {
		t.Errorf("config: %+v", config)
	}
}

func TestBuildCallPassesFilesByURI(t *testing.T) {
	// 動画は gs:// の場所のまま渡す（Go はダウンロードしない）。画像 → ファイル → 指示の順
	contents, _ := buildCall(Request{Prompt: "p", Images: []Image{{MIMEType: "image/jpeg", Data: []byte{1}}},
		Files: []File{{URI: "gs://b/media/u/m.mp4", MIMEType: "video/mp4"}}})
	parts := contents[0].Parts
	if len(parts) != 3 || parts[0].InlineData == nil || parts[1].FileData == nil ||
		parts[1].FileData.FileURI != "gs://b/media/u/m.mp4" || parts[1].FileData.MIMEType != "video/mp4" || parts[2].Text != "p" {
		t.Errorf("parts: %+v", parts)
	}
}

func TestGenerateJSONUsesRequestTimeout(t *testing.T) {
	// Request.Timeout を付けたら、30 秒（ここでは 1 秒）ではなくその長さで打ち切る
	var got time.Duration
	c := &Client{model: "test-model", timeout: time.Second, wait: time.Millisecond}
	c.generate = func(ctx context.Context, _ string, _ []*genai.Content, _ *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		dl, _ := ctx.Deadline()
		got = time.Until(dl)
		return okResponse(`{}`), nil
	}
	if _, err := c.GenerateJSON(context.Background(), Request{Prompt: "p", Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if got < 50*time.Second {
		t.Errorf("deadline = %v, want about 1m", got)
	}
}

func TestBuildCallHasNoTools(t *testing.T) {
	// GenerateJSON（下書き・DM の自動回答・価格提案）はウェブを検索しない。検索は SearchWeb だけ
	_, config := buildCall(Request{Prompt: "p"})
	if len(config.Tools) != 0 {
		t.Errorf("GenerateJSON must not use tools: %+v", config.Tools)
	}
	_, sc := buildSearchCall(SearchRequest{Prompt: "p"})
	if len(sc.Tools) != 1 || sc.Tools[0].GoogleSearch == nil || sc.ResponseJsonSchema != nil {
		t.Errorf("SearchWeb must use only Google Search, without a JSON schema: %+v", sc)
	}
}

func TestSearchWebParsesGrounding(t *testing.T) {
	// 考えた途中の part（Thought）は文章に入れず、segment の位置は part ごとの始まりからのバイトで数える
	line := `{"label":"素材","value":"ナイロン100%"}`
	res := &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
				{Text: "考え中", Thought: true},
				{Text: "前置き\n"},
				{Text: line + "\n"},
			}},
			GroundingMetadata: &genai.GroundingMetadata{
				WebSearchQueries: []string{"q1", "q2"},
				SearchEntryPoint: &genai.SearchEntryPoint{RenderedContent: "<div>候補</div>"},
				GroundingChunks: []*genai.GroundingChunk{
					{Web: &genai.GroundingChunkWeb{Title: "example.com", Domain: "example.com", URI: "https://vertexaisearch.cloud.google.com/x"}},
					{}, // web 以外
				},
				GroundingSupports: []*genai.GroundingSupport{
					{GroundingChunkIndices: []int32{0, 5}, Segment: &genai.Segment{PartIndex: 2, StartIndex: 2, EndIndex: int32(len(line)), Text: line[2:]}},
					{GroundingChunkIndices: []int32{0}, Segment: &genai.Segment{PartIndex: 0, EndIndex: 3}},                  // 考え中の part → 捨てる
					{GroundingChunkIndices: []int32{0}, Segment: &genai.Segment{PartIndex: 1, StartIndex: 5, EndIndex: 999}}, // 範囲の外 → 捨てる
				},
			},
		}},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 10, ToolUsePromptTokenCount: 5, CandidatesTokenCount: 3, ThoughtsTokenCount: 4},
	}
	c, _ := fakeClient(func() (*genai.GenerateContentResponse, error) { return res, nil })
	got, err := c.SearchWeb(context.Background(), SearchRequest{Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "前置き\n"+line+"\n" || got.SuggestionsHTML != "<div>候補</div>" || len(got.Queries) != 2 {
		t.Errorf("got %+v", got)
	}
	if len(got.Sources) != 2 || got.Sources[0].URL != "https://vertexaisearch.cloud.google.com/x" || got.Sources[1].URL != "" {
		t.Errorf("sources = %+v", got.Sources)
	}
	if len(got.Supports) != 1 {
		t.Fatalf("supports = %+v", got.Supports)
	}
	sp := got.Supports[0]
	if got.Text[sp.Start:sp.End] != line[2:] || len(sp.SourceIndexes) != 1 || sp.SourceIndexes[0] != 0 {
		t.Errorf("support = %+v (%q)", sp, got.Text[sp.Start:sp.End])
	}
	if got.InputTokens != 15 || got.OutputTokens != 7 {
		t.Errorf("tokens = %d / %d", got.InputTokens, got.OutputTokens)
	}
}

func TestSearchWebEmptyAnswer(t *testing.T) {
	c, _ := fakeClient(func() (*genai.GenerateContentResponse, error) {
		return &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{FinishReason: genai.FinishReasonSafety}}}, nil
	})
	if _, err := c.SearchWeb(context.Background(), SearchRequest{Prompt: "p"}); !errors.Is(err, ErrEmptyResponse) {
		t.Errorf("got %v", err)
	}
}

// fakeClientWithFallback は、1 回目（primary）と やり直し（fallback）を別々の偽物にした Client。
func fakeClientWithFallback(primary, fallback func(ctx context.Context) (*genai.GenerateContentResponse, error)) (*Client, *[]string) {
	var order []string
	c := &Client{model: "test-model", timeout: time.Second, wait: time.Millisecond, location: "primary", fallbackLocation: "fb"}
	c.generate = func(ctx context.Context, _ string, _ []*genai.Content, _ *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		order = append(order, "primary")
		return primary(ctx)
	}
	c.fallback = func(ctx context.Context, _ string, _ []*genai.Content, _ *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		order = append(order, "fallback")
		return fallback(ctx)
	}
	return c, &order
}

func TestGenerateJSONFallsBackAfterPrimary500(t *testing.T) {
	c, order := fakeClientWithFallback(
		func(context.Context) (*genai.GenerateContentResponse, error) {
			return nil, genai.APIError{Code: 500, Status: "INTERNAL"}
		},
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse(`{"a":1}`), nil },
	)
	res, err := c.GenerateJSON(context.Background(), Request{Prompt: "p"})
	if err != nil || res.JSON != `{"a":1}` {
		t.Fatalf("got %+v, %v", res, err)
	}
	if len(*order) != 2 || (*order)[0] != "primary" || (*order)[1] != "fallback" {
		t.Errorf("order = %v", *order)
	}
}

func TestGenerateJSONFallsBackAfterAttemptTimeout(t *testing.T) {
	// 1 回目が固まって、こちらの打ち切り（Request.Timeout）で切れたら、全体の ctx に余裕がある限り fallback でやり直す
	c, order := fakeClientWithFallback(
		func(ctx context.Context) (*genai.GenerateContentResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse(`{}`), nil },
	)
	parent, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.GenerateJSON(parent, Request{Prompt: "p", Timeout: 30 * time.Millisecond}); err != nil {
		t.Fatalf("want success on fallback: %v", err)
	}
	if len(*order) != 2 || (*order)[1] != "fallback" {
		t.Errorf("order = %v", *order)
	}
}

func TestGenerateJSONNoRetryWhenParentCancelled(t *testing.T) {
	c, order := fakeClientWithFallback(
		func(ctx context.Context) (*genai.GenerateContentResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse(`{}`), nil },
	)
	parent, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if _, err := c.GenerateJSON(parent, Request{Prompt: "p", Timeout: 5 * time.Second}); err == nil {
		t.Fatal("want error")
	}
	if len(*order) != 1 {
		t.Errorf("order = %v, want primary only", *order)
	}
}

func TestGenerateJSONNoRetryWhenParentDeadlineExpired(t *testing.T) {
	// 全体の期限が切れた（こちらの打ち切りと同時）ときも、やり直さない
	c, order := fakeClientWithFallback(
		func(ctx context.Context) (*genai.GenerateContentResponse, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse(`{}`), nil },
	)
	parent, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := c.GenerateJSON(parent, Request{Prompt: "p", Timeout: 5 * time.Second}); err == nil {
		t.Fatal("want error")
	}
	if len(*order) != 1 {
		t.Errorf("order = %v, want primary only", *order)
	}
}

func TestGenerateJSONNoFallbackOn400(t *testing.T) {
	c, order := fakeClientWithFallback(
		func(context.Context) (*genai.GenerateContentResponse, error) { return nil, genai.APIError{Code: 400} },
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse(`{}`), nil },
	)
	if _, err := c.GenerateJSON(context.Background(), Request{Prompt: "p"}); err == nil {
		t.Fatal("want error")
	}
	if len(*order) != 1 {
		t.Errorf("order = %v, want primary only", *order)
	}
}

func TestSearchWebFallsBackAfterPrimary500(t *testing.T) {
	c, order := fakeClientWithFallback(
		func(context.Context) (*genai.GenerateContentResponse, error) {
			return nil, genai.APIError{Code: 500, Status: "INTERNAL"}
		},
		func(context.Context) (*genai.GenerateContentResponse, error) { return okResponse("答え"), nil },
	)
	res, err := c.SearchWeb(context.Background(), SearchRequest{Prompt: "p"})
	if err != nil || res.Text != "答え" || len(*order) != 2 || (*order)[1] != "fallback" {
		t.Errorf("got %+v, %v, order=%v", res, err, *order)
	}
}
