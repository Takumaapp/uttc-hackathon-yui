package ai

import (
	"fmt"
	"regexp"
	"strings"
)

// DraftHint は、出品者がすでに決めている条件（需要チェックで直したあとの対象・合う身長）。
// 下書きの文章をこの条件と食い違わせないために使う（POST /api/ai/listing-drafts/photos の任意の "hint"）。
type DraftHint struct {
	GenderTarget string `json:"genderTarget"` // mens / womens / unisex。それ以外・空は指定なし
	FitHeightMin int    `json:"fitHeightMin"` // 0 なら身長の指定なし
	FitHeightMax int    `json:"fitHeightMax"`
	// Soft は、プロフィールから作った「ゆるいヒント」（出品者が画面で確認した条件ではない）。
	// 指示には足さず、AI が対象を「確か（high）」と言い切っているとき・身長に自信があるときはそのまま使い、
	// そうでないときだけプロフィールの値で直す（写真だけでは男女を決めきれないため）。
	Soft bool `json:"soft"`
}

// normalize はヒントを使える形にする（範囲の外・読めない値は「指定なし」にして捨てる）。使える内容がなければ nil。
func (h *DraftHint) normalize() *DraftHint {
	if h == nil {
		return nil
	}
	out := DraftHint{}
	if h.GenderTarget == "mens" || h.GenderTarget == "womens" || h.GenderTarget == "unisex" {
		out.GenderTarget = h.GenderTarget
	}
	lo, hi := h.FitHeightMin, h.FitHeightMax
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo > 0 && lo >= minFitHeight && hi <= maxFitHeight {
		out.FitHeightMin, out.FitHeightMax = lo, hi
	}
	if out.GenderTarget == "" && out.FitHeightMin == 0 {
		return nil
	}
	out.Soft = h.Soft
	return &out
}

// promptText は指示に足す一文（出品者が確認した条件を、そのまま使うよう伝える）。
func (h *DraftHint) promptText() string {
	if h.Soft {
		return "" // ゆるいヒントは AI に伝えない（見た目で正直に決めてもらい、あとで直す）
	}
	var parts []string
	if h.GenderTarget != "" {
		parts = append(parts, "対象は"+genderLabel(h.GenderTarget))
	}
	if h.FitHeightMin > 0 {
		parts = append(parts, fmt.Sprintf("合う身長は%d〜%dcm", h.FitHeightMin, h.FitHeightMax))
	}
	return "\n出品者が確認した条件：" + strings.Join(parts, "、") +
		"。genderTarget・fitHeightMin・fitHeightMax にはこの値を使い、説明文・着こなしの提案もこの条件に合わせてください。\n"
}

func genderLabel(g string) string {
	switch g {
	case "mens":
		return "メンズ"
	case "womens":
		return "レディース"
	}
	return "男女兼用"
}

// 対象と食い違う言葉。メンズの説明に女性向けの言葉、レディースの説明に男性向けの言葉が残らないようにする。
var (
	womenOnlyWords = regexp.MustCompile(`レディース|ウィメンズ|ウイメンズ|女性|フェミニン|ガーリー|ワンピース|スカート|甘辛`)
	menOnlyWords   = regexp.MustCompile(`メンズ|男性|紳士`)
	// 身長の目安の行（「・サイズ感の目安：…」や、身長の範囲を書いた行）
	heightLine = regexp.MustCompile(`^[\s・]*(サイズ感の目安|合う身長|着用イメージ)|身長[\s　]*\d{3}`)
)

// applyHint は出品者が確認した条件を下書きに反映する。対象・合う身長を上書きし、
// 説明文から、条件と食い違う文（対象と逆の着こなし）と身長の目安の行を取り除く／条件の値に書きかえる（プロンプトでも頼むが、守られなくても必ずここで直す）。
func applyHint(d *Draft, hint *DraftHint) {
	h := hint.normalize()
	if h == nil {
		return
	}
	if h.Soft {
		h = applySoftHint(d, h)
		if h == nil {
			return
		}
	} else {
		applyHardHint(d, h)
	}
	d.Description = reconcileDescription(d.Description, h)
	d.Title = reconcileTitle(d.Title, h)
}

// applySoftHint はプロフィール由来のヒントを使う。AI が対象を high と言っていなければ対象を、
// 身長がない・自信が low なら身長を、プロフィールの値に直す。何も直さなければ nil（下書きはそのまま）。
// 直したときは、文章を合わせる条件（最終的な対象・身長）を返す。
func applySoftHint(d *Draft, h *DraftHint) *DraftHint {
	changed := false
	if h.GenderTarget != "" && d.GenderTarget != h.GenderTarget && d.Confidence["genderTarget"] != "high" {
		d.GenderTarget = h.GenderTarget
		d.Confidence["genderTarget"] = "high"
		d.CheckFields = withoutField(d.CheckFields, "genderTarget")
		changed = true
	}
	if h.FitHeightMin > 0 && (d.FitHeight == nil || d.Confidence["fitHeight"] == "low") {
		d.FitHeight = &FitHeight{Min: h.FitHeightMin, Max: h.FitHeightMax, Source: "ai"}
		d.Confidence["fitHeight"] = "high"
		d.CheckFields = withoutField(d.CheckFields, "fitHeight")
		changed = true
	}
	if !changed {
		return nil
	}
	eff := &DraftHint{GenderTarget: d.GenderTarget}
	if d.FitHeight != nil {
		eff.FitHeightMin, eff.FitHeightMax = d.FitHeight.Min, d.FitHeight.Max
	}
	return eff
}

// applyHardHint は出品者が確認した条件で、対象・合う身長を上書きする。
func applyHardHint(d *Draft, h *DraftHint) {
	if h.GenderTarget != "" {
		d.GenderTarget = h.GenderTarget
		d.Confidence["genderTarget"] = "high" // 出品者が決めた値
		d.CheckFields = withoutField(d.CheckFields, "genderTarget")
	}
	if h.FitHeightMin > 0 {
		d.FitHeight = &FitHeight{Min: h.FitHeightMin, Max: h.FitHeightMax, Source: "ai"}
		d.Confidence["fitHeight"] = "high"
		d.CheckFields = withoutField(d.CheckFields, "fitHeight")
	}
}

func withoutField(fields []string, k string) []string {
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != k {
			out = append(out, f)
		}
	}
	return out
}

// conflictWords は、条件の対象と食い違う言葉の正規表現（なければ nil。男女兼用のときは決めつけない言葉だけを見ないので nil）。
func conflictWords(gender string) *regexp.Regexp {
	switch gender {
	case "mens":
		return womenOnlyWords
	case "womens":
		return menOnlyWords
	}
	return nil
}

// reconcileTitle はタイトルから、対象と食い違う言葉を取り除く（「レディース」「メンズ」など）。
func reconcileTitle(title string, h *DraftHint) string {
	re := conflictWords(h.GenderTarget)
	if re == nil {
		return title
	}
	t := strings.Join(strings.Fields(re.ReplaceAllString(title, "")), " ")
	if t == "" {
		return title
	}
	return t
}

// reconcileDescription は説明文を条件に合わせる。
//   - 身長の目安の行は、条件の身長があればそれに書きかえ、なければ行ごと消す
//   - 対象と食い違う言葉を含む文は消す（1 行の中の「。」で区切った文ごと）
//   - 中身がなくなった見出しは消す
func reconcileDescription(desc string, h *DraftHint) string {
	re := conflictWords(h.GenderTarget)
	lines := strings.Split(desc, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if heightLine.MatchString(line) {
			if h.FitHeightMin > 0 {
				out = append(out, fmt.Sprintf("・サイズ感の目安：身長 %d〜%dcm くらい", h.FitHeightMin, h.FitHeightMax))
			}
			continue
		}
		if re != nil && re.MatchString(line) {
			line = dropSentences(line, re)
			if strings.TrimSpace(line) == "" {
				continue
			}
		}
		out = append(out, line)
	}
	return dropEmptyHeadings(strings.Join(out, "\n"))
}

// dropSentences は 1 行から、re に当たる文（「。」で終わるまで）を消す。
func dropSentences(line string, re *regexp.Regexp) string {
	var kept strings.Builder
	rest := line
	for rest != "" {
		end := strings.Index(rest, "。")
		sentence := rest
		if end >= 0 {
			sentence, rest = rest[:end+len("。")], rest[end+len("。"):]
		} else {
			rest = ""
		}
		if !re.MatchString(sentence) {
			kept.WriteString(sentence)
		}
	}
	return kept.String()
}

// dropEmptyHeadings は、次の見出しまで（または末尾まで）空行しかない【見出し】を消す。
func dropEmptyHeadings(desc string) string {
	lines := strings.Split(desc, "\n")
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "【") && strings.HasSuffix(t, "】") {
			empty := true
			for _, next := range lines[i+1:] {
				n := strings.TrimSpace(next)
				if strings.HasPrefix(n, "【") || strings.HasSuffix(n, "状態をご確認ください。") { // 次の見出し・締めの一文
					break
				}
				if n != "" {
					empty = false
					break
				}
			}
			if empty {
				continue
			}
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// dropUnsupportedBrand はブランドの根拠（ロゴ・タグ・刺繍など、どこで読めたか）がないときに、
// 決めつけたブランド名をタイトル・説明文から取り除く（ブランド欄は呼び出し側で空にする）。
// 説明文は、そのブランド名を含む文だけを消す。
func dropUnsupportedBrand(d *Draft, brand string) {
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(brand))
	if t := strings.Join(strings.Fields(re.ReplaceAllString(d.Title, "")), " "); t != "" {
		d.Title = t
	}
	lines := strings.Split(d.Description, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if re.MatchString(line) {
			line = dropSentences(line, re)
			if strings.TrimSpace(strings.Trim(line, "・ 　")) == "" {
				continue
			}
		}
		out = append(out, line)
	}
	d.Description = dropEmptyHeadings(strings.Join(out, "\n"))
}

// dropUnsupportedSize はサイズ表記が「タグで読めた」と言えないときに、タイトルの単語としてのサイズと、
// 説明文の「サイズ…（タグより）」の行を取り除く（サイズ欄は呼び出し側で空にする）。
func dropUnsupportedSize(d *Draft, size string) {
	word := regexp.MustCompile(`(?i)(^|\s)` + regexp.QuoteMeta(size) + `(\s|$)`)
	if t := strings.Join(strings.Fields(word.ReplaceAllString(d.Title, " ")), " "); t != "" {
		d.Title = t
	}
	lines := strings.Split(d.Description, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.Contains(line, "タグより") && strings.Contains(line, "サイズ") {
			continue
		}
		out = append(out, line)
	}
	d.Description = dropEmptyHeadings(strings.Join(out, "\n"))
}
