package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// 価格提案の説明文を Gemini に書いてもらう部分と、API の入り口（PriceAdvisor）。

const (
	JobPriceSuggestion = "price_suggestion"

	pricePromptVersion  = "price-v1"
	priceTimeout        = 8 * time.Second // 説明文はおまけなので、待たせすぎない（間に合わなければ決まった文）
	priceRatePerHour    = 60              // 1 人 1 時間あたりの Gemini の呼び出し（超えたら決まった文。エラーにはしない）
	maxPriceMessageLen  = 200
	priceMessageFromAI  = "ai"
	priceMessageFromTpl = "template"
)

// ErrPriceNotFound は商品がない・本人の商品ではない（存在を見せないため 404 にそろえる）。
var ErrPriceNotFound = errors.New("price suggestion: item not found")

// ErrPriceNotListed は出品中ではない商品（スタンバイ・売り切れ）への価格提案（409）。
var ErrPriceNotListed = errors.New("price suggestion: item is not listed")

// PriceRepository は価格提案が DB に頼むこと。
type PriceRepository interface {
	PriceFacts(ctx context.Context, itemID uuid.UUID) (PriceFacts, bool, error)
	CachedJobOutput(ctx context.Context, jobType, cacheKey string, since time.Time) ([]byte, bool, error)
	CreateJob(ctx context.Context, j JobStart) (uuid.UUID, error)
	FinishJob(ctx context.Context, j JobFinish) error
	CountRecentJobs(ctx context.Context, userID uuid.UUID, jobType string, since time.Time) (int, error)
}

// PriceAdvisor は価格提案を作る。
type PriceAdvisor struct {
	repo    PriceRepository
	users   UserDirectory
	gen     gemini.Generator // nil なら決まった文だけ
	timeout time.Duration
	now     func() time.Time
}

func NewPriceAdvisor(repo PriceRepository, users UserDirectory, gen gemini.Generator) *PriceAdvisor {
	return &PriceAdvisor{repo: repo, users: users, gen: gen, timeout: priceTimeout, now: time.Now}
}

// Suggest は自分の出品中の商品への価格提案を返す。
func (a *PriceAdvisor) Suggest(ctx context.Context, uid, itemID string) (PriceSuggestion, error) {
	me, found, err := a.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return PriceSuggestion{}, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return PriceSuggestion{}, ErrNotRegistered
	}
	id, err := uuid.Parse(itemID)
	if err != nil {
		return PriceSuggestion{}, ErrPriceNotFound
	}
	f, ok, err := a.repo.PriceFacts(ctx, id)
	if err != nil {
		return PriceSuggestion{}, fmt.Errorf("price facts: %w", err)
	}
	if !ok || f.SellerID != me || f.Hidden {
		return PriceSuggestion{}, ErrPriceNotFound
	}
	if f.Status != "listed" {
		return PriceSuggestion{}, ErrPriceNotListed
	}

	now := a.now()
	d := decidePrice(f, now)
	out := PriceSuggestion{
		ItemID: f.ItemID, Action: d.Action, CurrentPrice: f.Price, SuggestedPrice: d.Suggested,
		Timing: d.Timing, Reasons: d.Reasons, Confidence: d.Confidence, Genre: f.Genre,
		Message: templateMessage(f, d), MessageSource: priceMessageFromTpl,
	}
	if msg, ok := a.aiMessage(ctx, me, f, d, now); ok {
		out.Message, out.MessageSource = msg, priceMessageFromAI
	}
	return out, nil
}

// priceFactsForAI は Gemini に渡す材料（これ以外の数字は使わせない）。
func priceFactsForAI(f PriceFacts, d decision) map[string]any {
	m := map[string]any{
		"action":         d.Action,
		"why":            whyText[d.Why],
		"genre":          f.Genre,
		"currentPrice":   "¥" + yen(f.Price),
		"suggestedPrice": "¥" + yen(d.Suggested),
		"facts":          d.Reasons,
	}
	if d.Timing != nil {
		m["timing"] = *d.Timing
	}
	return m
}

// whyText はルールが選んだ理由を、Gemini に渡す日本語にしたもの。
var whyText = map[string]string{
	"thin":                    "データがまだ少なく、判断できない",
	"rising":                  "このジャンルを探している人が先週より増えている",
	"hot":                     "出品してすぐに、いいね・保存が多く集まっている",
	"watched_not_bought":      "いいね・保存をした人はいるが、まだ買われていない",
	"low_interest":            "見られているが、いいね・保存が少ない",
	"unseen":                  "出品から日がたったが、あまり見られていない",
	"rising_but_above_budget": "このジャンルを探している人は増えているが、価格が探している人の予算の中心や相場より高い",
	"already_cheap":           "価格はすでに探している人の予算や相場と同じくらいか安い。値下げより写真や説明の見直しが向いている",
	"fine":                    "いまの価格で問題なさそう",
}

func priceSystemPrompt() string {
	return strings.Join([]string{
		"あなたはフリマアプリで、出品者に価格の見直しを提案する係です。",
		"渡された材料（JSON）だけを使って、出品者への短い説明を日本語で 1〜3 文で書いてください。",
		"ルール：",
		"- 材料にない数字・人数・金額・日付は絶対に書かない。数字は材料に書かれた形のまま使う",
		"- action が lower なら値下げ、raise なら値上げ、keep ならいまの価格のままをすすめる",
		"- 押しつけない。値下げ・値上げのときも「このままの価格で様子を見るのも大丈夫」という気持ちが伝わるようにする",
		"- raise のときは「探している人が増えています」のように、上げても売れる見込みを落ち着いて伝える",
		"- keep のときは落ち着いたトーンで、必要なら写真や説明の見直しなど、価格以外のできることを 1 つだけ添える",
		"- 「必ず売れる」のような言い切りはしない。です・ます調。絵文字は使わない",
	}, "\n")
}

func priceSchema() map[string]any {
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{"message": map[string]any{"type": "string"}},
		"required":   []string{"message"},
	}
}

// aiMessage は Gemini に説明文を書いてもらう。同じ商品・同じ根拠なら 1 日（日本時間）1 回だけ呼び、あとはキャッシュ。
// 失敗・時間切れ・使いすぎ・おかしな答え（材料にない数字など）のときは ok = false（呼んだ側が決まった文を使う）。
func (a *PriceAdvisor) aiMessage(ctx context.Context, userID uuid.UUID, f PriceFacts, d decision, now time.Time) (string, bool) {
	if a.gen == nil {
		return "", false
	}
	facts := priceFactsForAI(f, d)
	factsJSON, _ := json.Marshal(facts)
	local := now.In(jst)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, jst)
	sum := sha256.Sum256(append([]byte(f.ItemID.String()+"|"+dayStart.Format("2006-01-02")+"|"), factsJSON...))
	cacheKey := hex.EncodeToString(sum[:16])

	if b, found, err := a.repo.CachedJobOutput(ctx, JobPriceSuggestion, cacheKey, dayStart); err != nil {
		slog.WarnContext(ctx, "read price message cache", "err", err)
	} else if found {
		var cached struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &cached) == nil && cached.Message != "" {
			return cached.Message, true
		}
	}

	recent, err := a.repo.CountRecentJobs(ctx, userID, JobPriceSuggestion, now.Add(-time.Hour))
	if err != nil || recent >= priceRatePerHour {
		return "", false
	}
	input, _ := json.Marshal(map[string]any{"itemId": f.ItemID, "cacheKey": cacheKey, "facts": json.RawMessage(factsJSON)})
	jobID, err := a.repo.CreateJob(ctx, JobStart{UserID: userID, JobType: JobPriceSuggestion, Model: a.gen.Model(),
		PromptVersion: pricePromptVersion, Input: input})
	if err != nil {
		slog.WarnContext(ctx, "create price job", "err", err)
		return "", false
	}

	start := time.Now()
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	res, genErr := a.gen.GenerateJSON(callCtx, gemini.Request{
		System: priceSystemPrompt(),
		Prompt: "材料:\n" + string(factsJSON),
		Schema: priceSchema(),
		Fast:   true,
	})
	cancel()
	latency := int(time.Since(start).Milliseconds())

	var msg string
	if genErr == nil {
		msg, genErr = parsePriceMessage(res.JSON, string(factsJSON))
	}
	finish := JobFinish{ID: jobID, LatencyMs: latency}
	if res.InputTokens > 0 || res.OutputTokens > 0 {
		finish.InputTokens, finish.OutputTokens = &res.InputTokens, &res.OutputTokens
	}
	if genErr != nil {
		e := genErr.Error()
		finish.Status, finish.ErrorMessage = StatusFailed, &e
		finish.Output, _ = json.Marshal(map[string]any{"raw": res.JSON})
	} else {
		finish.Status = StatusSucceeded
		finish.Output, _ = json.Marshal(map[string]any{"message": msg})
	}
	if err := a.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		slog.WarnContext(ctx, "finish price job", "err", err)
	}
	if genErr != nil {
		slog.WarnContext(ctx, "price message from gemini failed; using template", "err", genErr)
		return "", false
	}
	return msg, true
}

var digitsRe = regexp.MustCompile(`[0-9][0-9,]*`)

// parsePriceMessage は Gemini の答えを読み、長さと「材料にない数字を書いていないか」を確かめる。
func parsePriceMessage(raw, factsJSON string) (string, error) {
	var got struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return "", fmt.Errorf("parse gemini output: %w", err)
	}
	msg := strings.Join(strings.Fields(got.Message), " ")
	if msg == "" || utf8.RuneCountInString(msg) > maxPriceMessageLen {
		return "", fmt.Errorf("bad message length: %d", utf8.RuneCountInString(msg))
	}
	if n := unknownNumber(msg, factsJSON); n != "" {
		return "", fmt.Errorf("message has a number not in facts: %s", n)
	}
	return msg, nil
}

// unknownNumber は text の中で、facts に出てこない数字（カンマは無視）を 1 つ返す（なければ ""）。
// 「1〜3 文」などの 1 桁の数字も材料になければ弾く（作り話の数字を出さないことを優先する）。
func unknownNumber(text, facts string) string {
	known := map[string]bool{}
	for _, m := range digitsRe.FindAllString(toHalfWidthDigits(facts), -1) {
		known[strings.ReplaceAll(m, ",", "")] = true
	}
	for _, m := range digitsRe.FindAllString(toHalfWidthDigits(text), -1) {
		n := strings.TrimRight(strings.ReplaceAll(m, ",", ""), ",")
		if n != "" && !known[n] {
			return m
		}
	}
	return ""
}

func toHalfWidthDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '０' && r <= '９' {
			return r - '０' + '0'
		}
		if r == '，' {
			return ','
		}
		return r
	}, s)
}

// templateMessage は Gemini を使えないときの決まった説明文。
func templateMessage(f PriceFacts, d decision) string {
	switch d.Action {
	case ActionRaise:
		return fmt.Sprintf("探している人が増えています。¥%s に上げても売れる見込みです。急がない場合は、いまの価格のままでもかまいません。", yen(d.Suggested))
	case ActionLower:
		lead := map[string]string{
			"watched_not_bought":      "いいねや保存をした人はいますが、まだ購入にはつながっていません。",
			"low_interest":            "見られてはいますが、いいねや保存が少なめです。",
			"unseen":                  "出品から日がたちましたが、あまり見られていません。",
			"rising_but_above_budget": "探している人は増えていますが、予算の中心より高めです。",
		}[d.Why]
		return fmt.Sprintf("%s¥%s にすると、探している人の予算に近づきます。このままの価格で様子を見るのも大丈夫です。", lead, yen(d.Suggested))
	default:
		switch d.Why {
		case "thin":
			return "まだ判断できるだけのデータがありません。もう少し様子を見てから、また確認してみてください。"
		case "already_cheap":
			return "価格はすでに相場と同じくらいです。値下げより、写真や説明を見直すほうが効果がありそうです。"
		default:
			return "いまの価格のままで大丈夫そうです。"
		}
	}
}
