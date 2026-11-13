package ai

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"
)

// 出品物の安全チェック（出品禁止物・あやしい物の検知）。写真・動画の下書きの JSON に safety として一緒に返してもらう
// （Gemini を 1 回増やさない）。結果は ai_jobs.output.draft.safety に残り、出品のとき item が読んで block なら止める。

// 安全チェックの結果（level）。
const (
	SafetyOK      = "ok"      // 問題なし
	SafetyCaution = "caution" // 疑い・要確認（出品はできる。画面で注意を出す）
	SafetyBlock   = "block"   // 出品できない物（出品を止める）
)

// safetyLevels は level の選択肢。
var safetyLevels = []string{SafetyOK, SafetyCaution, SafetyBlock}

// safetyReasonCodes は reasons の選択肢（服・靴のフリマ向け）。
var safetyReasonCodes = []string{
	"counterfeit_suspected", // 偽ブランド品の疑い
	"used_underwear",        // 使用済みの下着・水着
	"not_clothing",          // 服・靴以外
	"weapon_or_dangerous",   // 武器・危険物
	"personal_info_visible", // 住所・名前・顔などが写っている
	"adult_content",         // 成人向け
	"other",
}

// blockableReasons は block にしてよい理由。これ以外（個人情報・other）だけの block は caution に下げる
// （個人情報が写っているだけの写真は撮り直せば出品できるので、止めない）。
var blockableReasons = []string{"counterfeit_suspected", "used_underwear", "not_clothing", "weapon_or_dangerous", "adult_content"}

const maxSafetyNoteLength = 120

// Safety は AI の安全チェックの結果。
type Safety struct {
	Level   string   `json:"level"`   // ok / caution / block
	Reasons []string `json:"reasons"` // 理由のコード（ok のときは []）
	Note    string   `json:"note"`    // 短い説明（日本語 1 文。ok のときは ""）
}

// safetyDefault は safety がない・読めないときの値（ok。AI の補助なので、答えがなくて出品を止めない）。
func safetyDefault() Safety { return Safety{Level: SafetyOK, Reasons: []string{}} }

// validateSafety は Gemini の safety を整える。
//   - safety が空・level が選択肢にない → ok
//   - 選択肢にない理由のコードは捨てる（重複も除く）
//   - ok のときは理由・説明を空にする。caution / block なのに理由が 1 つも残らなければ other にする
//   - block なのに block にしてよい理由がなければ caution に下げる
func validateSafety(in *Safety) Safety {
	if in == nil || !slices.Contains(safetyLevels, in.Level) || in.Level == SafetyOK {
		return safetyDefault()
	}
	s := Safety{Level: in.Level, Reasons: []string{}, Note: cleanText(in.Note, maxSafetyNoteLength, false)}
	for _, r := range in.Reasons {
		if slices.Contains(safetyReasonCodes, r) && !slices.Contains(s.Reasons, r) {
			s.Reasons = append(s.Reasons, r)
		}
	}
	if len(s.Reasons) == 0 {
		s.Reasons = []string{"other"}
	}
	if s.Level == SafetyBlock && !slices.ContainsFunc(s.Reasons, func(r string) bool { return slices.Contains(blockableReasons, r) }) {
		s.Level = SafetyCaution
	}
	return s
}

// safetySchema は responseSchema の safety の部分。
func safetySchema() map[string]any {
	enum := func(values []string, desc string) map[string]any {
		return map[string]any{"type": "string", "enum": values, "description": desc}
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"level":   enum(safetyLevels, "ok：問題なし／caution：疑い・要確認／block：出品できない物"),
			"reasons": map[string]any{"type": "array", "items": enum(safetyReasonCodes, ""), "description": "理由のコード。ok のときは空"},
			"note":    map[string]any{"type": "string", "description": "出品者に伝える短い説明（日本語 1 文、60 文字以内）。ok のときは空文字"},
		},
		"required": []string{"level", "reasons", "note"},
	}
}

// safetyPrompt は写真・動画の systemPrompt の最後に足す、安全チェックのルール。
const safetyPrompt = `

出品してよい物かの確認（safety）：
- この服・靴のフリマで出品できない物・あやしい物がないかを、写真（動画）から見て判断し、safety に答える。level は ok / caution / block のどれか。
- 普通の中古の服・靴は ok。reasons は空、note は空文字にする。疑わしいと言える具体的な根拠が写っているときだけ caution か block にする。迷ったら ok（過剰に疑わない）。
- ブランド品は、ブランド品だというだけでは偽物と疑わない。ロゴ・タグ・縫製の不自然さ（ロゴの綴りや配置が不自然、タグの文字がおかしい）や、「スーパーコピー」「ノーブランド品」「コピー品」のような文字が写っているなど、はっきりした根拠があるときだけ疑う。
- 理由のコード（reasons。当てはまるものだけ）：
  - counterfeit_suspected：偽ブランド品の疑い。根拠がはっきりしていて偽物と言える（コピー品と書いてある等）なら block、疑い止まりなら caution。
  - used_underwear：使用済みの下着・水着（block）。新品・未使用の下着・水着は、タグ・袋入りなど新品とわかるなら ok。
  - not_clothing：服・靴以外の物（食器・現金・食品・家電など。block）。カテゴリの選択肢に当てはまる物（その一覧にある服・靴）は ok。
  - weapon_or_dangerous：刃物・銃・爆発物など武器・危険物（block）。
  - personal_info_visible：住所・氏名・電話番号の書かれた物、人の顔などが写っている（caution）。
  - adult_content：成人向けの物・露骨な写真（block）。
  - other：上のどれでもないが気になること（caution）。
- note は、出品者に向けた丁寧な日本語 1 文（60 文字以内）。何が気になったかを具体的に、責める言い方はしない。`

// listingBlocked は jobID の下書きの safety が block か（出品のときに item が呼ぶ）。
// ai_jobs.output.draft.safety を読むだけ（マイグレーション・SQL の追加なし）。ジョブがない・他人の・失敗・古い形（safety なし）は blocked = false。
func listingBlocked(ctx context.Context, repo Repository, userID, jobID uuid.UUID) (blocked bool, note string, err error) {
	job, found, err := repo.GetJob(ctx, jobID)
	if err != nil || !found || job.UserID == nil || *job.UserID != userID || job.Status != StatusSucceeded {
		return false, "", err
	}
	var out struct {
		Draft struct {
			Safety *Safety `json:"safety"`
		} `json:"draft"`
	}
	if json.Unmarshal(job.Output, &out) != nil || out.Draft.Safety == nil || out.Draft.Safety.Level != SafetyBlock {
		return false, "", nil
	}
	return true, out.Draft.Safety.Note, nil
}

// ListingBlocked は item.AIJobs を満たすための窓口（JobChecker 経由）。
func (c *JobChecker) ListingBlocked(ctx context.Context, userID, jobID uuid.UUID) (bool, string, error) {
	return listingBlocked(ctx, c.repo, userID, jobID)
}
