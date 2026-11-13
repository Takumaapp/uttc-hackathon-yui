package ai

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/uttc-hackathon/backend/internal/item"
)

// promptVersion はプロンプトの版（ai_jobs.prompt_version）。プロンプト・スキーマを変えたら上げて、前後を比べられるようにする。
const promptVersion = "listing_draft_photo_v5"

// unknownCode は「わからない」を表す選択肢。Gemini の enum に null を混ぜると不安定なので、この文字で答えてもらい、サーバーで null にする。
const unknownCode = "unknown"

// 自信の 3 段階。
var confidenceLevels = []string{"high", "medium", "low"}

// confidenceKeys は自信を答えてもらう項目（API の下書きの項目名と同じ）。
var confidenceKeys = []string{"categoryCode", "colorCode", "materialCode", "brand", "sizeLabel", "condition", "genderTarget", "fitHeight"}

// conditionLabels は状態の 6 段階（db-design.md「用語の対応」。メルカリと同じ。小さいほど良い）。
var conditionLabels = []string{"新品・未使用", "未使用に近い", "目立った傷や汚れなし", "やや傷や汚れあり", "傷や汚れあり", "全体的に状態が悪い"}

// aiOutput は Gemini に返してもらう JSON の形（responseSchema と同じ項目）。
// 「わからない」は、コードなら "unknown"、文字なら ""、数なら 0 で答えてもらう。
type aiOutput struct {
	Title               string            `json:"title"`
	Description         string            `json:"description"`
	CategoryCode        string            `json:"categoryCode"`
	ColorCode           string            `json:"colorCode"`
	ContainedColorCodes []string          `json:"containedColorCodes"`
	MaterialCode        string            `json:"materialCode"`
	Brand               string            `json:"brand"`
	BrandEvidence       string            `json:"brandEvidence"` // ブランド名を読み取った場所（例：左胸のロゴ）。空なら根拠なしとして、ブランドは使わない
	SizeLabel           string            `json:"sizeLabel"`
	Condition           int               `json:"condition"`
	ConditionReason     string            `json:"conditionReason"`
	GenderTarget        string            `json:"genderTarget"`
	FitHeightMin        int               `json:"fitHeightMin"`
	FitHeightMax        int               `json:"fitHeightMax"`
	SuggestedPrice      int               `json:"suggestedPrice"`
	Confidence          map[string]string `json:"confidence"`
	Safety              *Safety           `json:"safety"` // 出品してよい物かの確認。なければ ok にする（safety.go）
}

// childCategories は出品で選べる子カテゴリ（ジャケットなど）。親（アウターなど）の名前もつけて返す。
func childCategories(m item.Masters) (codes []string, lines []string) {
	parentName := map[string]string{}
	for _, c := range m.Categories {
		if c.ParentCode == nil {
			parentName[c.Code] = c.NameJa
		}
	}
	for _, c := range m.Categories {
		if c.ParentCode != nil {
			codes = append(codes, c.Code)
			lines = append(lines, fmt.Sprintf("- %s: %s（%s）", c.Code, c.NameJa, parentName[*c.ParentCode]))
		}
	}
	return codes, lines
}

// draftSchema は Gemini に返してもらう JSON の形（JSON Schema）。カテゴリ・色・素材はマスタのコードの中からしか選べないようにする。
func draftSchema(m item.Masters) map[string]any {
	categories, _ := childCategories(m)
	var colors, singleColors, materials []string
	for _, c := range m.Colors {
		colors = append(colors, c.Code)
		if c.Code != "multi" {
			singleColors = append(singleColors, c.Code)
		}
	}
	for _, c := range m.Materials {
		materials = append(materials, c.Code)
	}

	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	enum := func(values []string, desc string) map[string]any {
		return map[string]any{"type": "string", "enum": values, "description": desc}
	}
	integer := func(min, max int, desc string) map[string]any {
		return map[string]any{"type": "integer", "minimum": min, "maximum": max, "description": desc}
	}
	confidence := map[string]any{}
	for _, k := range confidenceKeys {
		confidence[k] = enum(confidenceLevels, "")
	}

	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"title":               str("商品名。40文字以内"),
			"description":         str("商品の説明。【商品の特徴】【サイズ・素材】【状態】【おすすめの着こなし】の順（数字のない空欄は書かない）。300〜700文字が目安、1000文字以内"),
			"categoryCode":        enum(categories, "カテゴリのコード"),
			"colorCode":           enum(append(slices.Clone(colors), unknownCode), "メインの色のコード"),
			"containedColorCodes": map[string]any{"type": "array", "items": enum(singleColors, ""), "description": "colorCode が multi のときだけ、含まれている色。それ以外は空"},
			"materialCode":        enum(append(slices.Clone(materials), unknownCode), "素材のコード"),
			"brand":               str("タグやロゴで読み取れたブランド名。読めなければ空文字"),
			"brandEvidence":       str("ブランド名を読み取った場所（例：左胸のロゴ、内側のタグ）。ブランドが空なら空文字"),
			"sizeLabel":           str("タグで読み取れたサイズ表記。読めなければ空文字"),
			"condition":           integer(1, 6, "状態（1〜6）"),
			"conditionReason":     str("状態をそう判断した理由（1文）"),
			"genderTarget":        enum([]string{"mens", "womens", "unisex"}, "どちら向けの服か"),
			"fitHeightMin":        integer(0, maxFitHeight, "合う身長の下限（cm）。推定できなければ 0"),
			"fitHeightMax":        integer(0, maxFitHeight, "合う身長の上限（cm）。推定できなければ 0"),
			"suggestedPrice":      integer(0, maxPrice, "価格の目安（円）。わからなければ 0"),
			"safety":              safetySchema(),
			"confidence": map[string]any{
				"type": "object", "properties": confidence, "required": confidenceKeys,
				"description": "項目ごとの自信",
			},
		},
		"required": []string{"title", "description", "categoryCode", "colorCode", "containedColorCodes", "materialCode",
			"brand", "brandEvidence", "sizeLabel", "condition", "conditionReason", "genderTarget", "fitHeightMin", "fitHeightMax",
			"suggestedPrice", "confidence", "safety"},
	}
}

// systemPrompt は Gemini の役割とルール。
const systemPrompt = `あなたは日本のフリマアプリ（メルカリのようなアプリ）で、服や靴の出品を手伝うアシスタントです。
出品者がアップロードした商品の写真を見て、出品フォームの下書きを作ります。出品者はあとで内容を確認・修正します。

守ること：
- 写真から読み取れることだけを書く。ブランド・サイズ・素材・購入時期・着用回数など、写真で確かめられないことを作らない。
- ブランドは、タグ・ロゴ・刺繍などで名前がはっきり読めるときだけ書き、読めた場所を brandEvidence に書く（例：「左胸のロゴ」「内側のタグ」）。ロゴやタグが写っていない・読めないときは、デザインから「ありそう」と思っても書かず、brand も brandEvidence も空文字にする。ブランド名を、タイトル・説明文にも書かない。
- サイズ表記は、タグが写っていて文字がはっきり読めるときだけ書く（例：M、L、26.5cm、38）。タグが見えなければ空文字。「（タグより）」は、タグの文字がはっきり読めるときだけ使い、見えないタグ・推測には絶対に使わない。サイズを推測してタイトルや説明文に書かない。
- 素材は、タグの品質表示が読めればそれに従い、自信を high にする。読めなければ見た目から一番近いものを選び、自信を low にする。まったくわからなければ unknown。
- 色は一番広い面積の色を選ぶ。柄物・配色がはっきり複数ある物は multi にし、containedColorCodes に含まれる色を入れる。ボルドー→red、キャメル→brown のように近い色にまとめる。
- 傷・汚れ・毛玉・色あせなど、写真で見える気になる点は、説明文に正直に書く。見えないのに「傷なし」と言い切らず「写真で見る限り」とする。
- 状態は写真から判断する。新品タグが付いているなど確かな根拠がなければ 1（新品・未使用）にしない。
- タイトルはメルカリでよくある自然な日本語にする（例：「ブランド名 商品の種類 色 サイズ」の順。わからない部分は省く）。40文字以内。絵文字や【】の多用はしない。
- 説明は、次の見出しの順に、買い手が知りたいことを具体的に書く（全体で 300〜700 文字が目安）。見出しは【】で囲み、見出しのあとは改行する。
  【商品の特徴】2〜3 文。服の種類と、写真で見えるデザインの特徴を具体的に書く（襟・ボタンの数・ポケット・フード・裏地・ステッチ・ロゴの位置・シルエット・丈の長さなど）。色は「落ち着いた濃紺」「やや黄みのあるベージュ」のように見たままを言葉にする。
  【サイズ・素材】「・」で始まる行。タグで読めたサイズ表記・素材の品質表示（例：ウール 80%）は「（タグより）」と付けて書く。読めないものは行ごと書かない。合う身長の目安を推定したら「・サイズ感の目安：身長 165〜175cm くらい（写真からの推定）」と書く（「レディースMサイズ相当」のように、写真で確かめられないサイズ表記は書かない）。
  【実寸】写真からは測れないので、この見出しも項目も書かない。「着丈：　cm」のように数字のない空欄は、そのまま出品されてしまうので絶対に書かない。
  【状態】まず状態のランク名を書き、次に写真で確かめた点を「・」の行で書く。気になる点は場所と程度を具体的に（例：「右の袖口に小さな擦れ」「全体に軽い毛玉」）。見えた範囲で問題がなければ「写真で見る限り、目立つ傷や汚れは見当たりません」とする。
  【おすすめの着こなし】1〜2 文。合う季節やシーン、合わせやすいアイテムを、服の種類と見た目から一般的に提案する（例：「秋冬のきれいめスタイルに。白シャツやデニムとも合わせやすいです」）。
  最後に「写真で状態をご確認ください。」で締める。
  写真でわからないこと（購入時期・着用回数・保管環境・ペットや喫煙の有無など）は書かない。「不明」とも書かない。誇張した宣伝文句（「激レア」「大人気」など）は使わない。
- 写真に見えない情報（サイズ表記・実寸・素材の混率・ブランド）は、説明文にも書かない。写真から言えるのは、見た目・デザイン・色・状態と、一般的な着こなしの提案だけ。
- 合う身長の目安は、服の種類・サイズ表記・見た目の丈から大まかに推定する（例：メンズの M なら 165〜175cm）。靴や推定できない物は 0。サイズ表記も見た目の根拠もなく当てずっぽうになるときは、無理に推定せず 0 にして自信を low にする。
- どちら向けか（genderTarget）は、デザイン・サイズ表記・タグなど根拠が読み取れるときだけ mens / womens にする。根拠がなければ推測せず unisex にし、自信を low にする。
- 説明文・着こなしの提案は、上で決めた項目（genderTarget・materialCode・色・カテゴリ）と食い違わないようにする。メンズなら女性向けの着こなし（ワンピースなど）を、レディースなら男性向けを提案しない。unisex のときは性別を決めつけず、「男女どちらでも」の言い方にする。着こなしの提案（合わせるアイテム）は、genderTarget に合ったものだけにする（レディースならスカート・ワンピースも可、メンズなら不可）。素材が見た目だけで確かでない（自信が low）ときは、素材タグと説明文の両方で同じ言い方にそろえ、「レザー」と言い切らず「レザー調（素材は写真では断定できません）」のように書く。素材タグがレザー系なら、説明文で「フェイクレザー」と書かない。
- 価格の目安は、日本の中古フリマでの相場を大まかに。わからなければ 0。
- 自信（confidence）は正直に。推測で決めた項目は low にする。` + safetyPrompt

// buildPrompt は写真のあとに渡す指示（マスタの選択肢を含む）を作る。
func buildPrompt(m item.Masters, photoCount int, hint *DraftHint) string {
	var b strings.Builder
	fmt.Fprintf(&b, "商品の写真が%d枚あります。次の選択肢から選び、決められた JSON の形で下書きを返してください。\n\n", photoCount)
	writeChoices(&b, m)
	if h := hint.normalize(); h != nil && !h.Soft {
		b.WriteString(h.promptText())
	}
	return b.String()
}

// writeChoices はマスタの選択肢（カテゴリ・色・素材・状態・対象）を指示に書く（写真・動画で共通）。
func writeChoices(b *strings.Builder, m item.Masters) {
	_, catLines := childCategories(m)
	b.WriteString("## カテゴリ（categoryCode。必ずこの中から 1 つ）\n")
	b.WriteString(strings.Join(catLines, "\n"))

	b.WriteString("\n\n## 色（colorCode。わからなければ unknown）\n")
	for _, c := range m.Colors {
		fmt.Fprintf(b, "- %s: %s\n", c.Code, c.NameJa)
	}

	b.WriteString("\n## 素材（materialCode。わからなければ unknown）\n")
	for _, c := range m.Materials {
		fmt.Fprintf(b, "- %s: %s\n", c.Code, c.NameJa)
	}

	b.WriteString("\n## 状態（condition。数字が小さいほど良い）\n")
	for i, l := range conditionLabels {
		fmt.Fprintf(b, "- %d: %s\n", i+1, l)
	}

	b.WriteString("\n## どちら向けか（genderTarget）\n- mens: メンズ\n- womens: レディース\n- unisex: 男女兼用・判断できない\n")
}

// parseDraft は Gemini の答え（JSON の文字列）を読み、マスタと照らして下書きにする。
// マスタにないコード・範囲の外の数は、失敗にせず null にして「確かめてほしい項目」に入れる。
// JSON として読めないときだけエラー（→ 502）。
func parseDraft(raw string, m item.Masters, hint *DraftHint) (Draft, error) {
	var out aiOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Draft{}, fmt.Errorf("parse gemini json: %w", err)
	}
	d := validateDraft(out, m)
	// 写真では、タグが見えて「high」と言えないサイズ表記は使わない（動画は出品者が話したサイズ（medium）も使うので、ここだけ）
	if d.SizeLabel != nil && d.Confidence["sizeLabel"] != "high" {
		dropUnsupportedSize(&d, *d.SizeLabel)
		d.SizeLabel = nil
		d.CheckFields = withoutField(d.CheckFields, "sizeLabel")
	}
	applyHint(&d, hint)
	return d, nil
}

// validateDraft は Gemini の答えをマスタと出品のルールに合わせる。
func validateDraft(out aiOutput, m item.Masters) Draft {
	check := map[string]bool{} // 確かめてほしい項目

	d := Draft{
		Title:               cleanText(out.Title, maxTitleLength, false),
		Description:         stripEmptyMeasurements(cleanText(out.Description, maxDescriptionLength, true)),
		ConditionReason:     cleanText(out.ConditionReason, 200, false),
		ContainedColorCodes: []string{},
		Confidence:          map[string]string{},
		Safety:              validateSafety(out.Safety),
	}
	if d.Title == "" {
		check["title"] = true
	}

	categories, _ := childCategories(m)
	if slices.Contains(categories, out.CategoryCode) {
		d.CategoryCode = &out.CategoryCode
	} else {
		check["categoryCode"] = true // カテゴリは出品に必須なので、選べなかったら必ず確かめてもらう
	}

	colorOK := func(code string) bool {
		return slices.ContainsFunc(m.Colors, func(c item.ColorRef) bool { return c.Code == code })
	}
	switch {
	case colorOK(out.ColorCode):
		d.ColorCode = &out.ColorCode
	case out.ColorCode != unknownCode && out.ColorCode != "":
		check["colorCode"] = true // マスタにない色を言ってきた
	}
	if d.ColorCode != nil && *d.ColorCode == "multi" {
		for _, c := range out.ContainedColorCodes {
			if c != "multi" && colorOK(c) && !slices.Contains(d.ContainedColorCodes, c) {
				d.ContainedColorCodes = append(d.ContainedColorCodes, c)
			}
		}
	}

	switch {
	case slices.ContainsFunc(m.Materials, func(c item.CodeName) bool { return c.Code == out.MaterialCode }):
		d.MaterialCode = &out.MaterialCode
	case out.MaterialCode != unknownCode && out.MaterialCode != "":
		check["materialCode"] = true
	}

	brandUnsupported := false
	if b := cleanText(out.Brand, maxBrandLength, false); b != "" {
		if cleanText(out.BrandEvidence, 60, false) == "" {
			// ロゴ・タグなどの根拠がないブランドは、AI の思い込みとして使わない（タイトル・説明文からも取り除く）
			dropUnsupportedBrand(&d, b)
			brandUnsupported = true
		} else {
			d.Brand = &b
		}
	}
	if s := cleanText(out.SizeLabel, maxSizeLabelLength, false); s != "" {
		d.SizeLabel = &s
	}

	if out.Condition >= 1 && out.Condition <= 6 {
		c := out.Condition
		d.Condition = &c
	} else {
		check["condition"] = true // 状態も出品に必須
	}

	d.GenderTarget = out.GenderTarget
	if !slices.Contains([]string{"mens", "womens", "unisex"}, d.GenderTarget) {
		d.GenderTarget = "unisex"
		check["genderTarget"] = true
	}

	lo, hi := out.FitHeightMin, out.FitHeightMax
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo >= minFitHeight && hi <= maxFitHeight && lo > 0 {
		d.FitHeight = &FitHeight{Min: lo, Max: hi, Source: "ai"}
	}

	if p := out.SuggestedPrice; p > 0 {
		p = int(math.Round(float64(p)/100) * 100) // 100 円単位に丸める
		if p >= minPrice && p <= maxPrice {
			d.SuggestedPrice = &p
		}
	}

	for _, k := range confidenceKeys {
		level := out.Confidence[k]
		if !slices.Contains(confidenceLevels, level) {
			level = "low" // 答えがなければ、念のため「確かめてほしい」側に倒す
		}
		d.Confidence[k] = level
		// ブランド・サイズは読めなければ null が正しいので、null のときは確かめる項目にしない
		if level == "low" && !(k == "brand" && d.Brand == nil) && !(k == "sizeLabel" && d.SizeLabel == nil) &&
			!(k == "fitHeight" && d.FitHeight == nil) {
			check[k] = true
		}
	}

	if brandUnsupported {
		d.Confidence["brand"] = "low"
	} else if d.Brand != nil && d.Confidence["brand"] != "high" {
		check["brand"] = true // 根拠はあるが自信が高くないブランドは、確かめてもらう
	}

	d.CheckFields = []string{}
	for _, k := range append([]string{"title"}, confidenceKeys...) { // 画面の並びと同じ順にする
		if check[k] {
			d.CheckFields = append(d.CheckFields, k)
		}
	}
	return d
}

// cleanText は前後の空白を取り、使えない文字（制御文字。multiline なら改行とタブは残す）を除き、max 文字で切る。
func cleanText(s string, max int, multiline bool) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) {
			if (r == '\n' || r == '\r' || r == '\t') && !multiline {
				return ' ' // 1 行の項目では改行を空白にする
			}
			return -1
		}
		return r
	}, s)
	if !multiline {
		s = strings.Join(strings.Fields(s), " ") // 空白の連続を 1 つにまとめる
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		s = strings.TrimSpace(string([]rune(s)[:max]))
	}
	return s
}

// emptyMeasure は「着丈：　cm」のように、ラベルだけで数字のない実寸の欄。
var emptyMeasure = regexp.MustCompile(`^[\s\x{3000}・]*[^\d０-９：:／/]{1,12}[：:][\s\x{3000}]*(?:cm|CM|㎝|センチ)?[\s\x{3000}]*$`)

// stripEmptyMeasurements は説明文から、数字のない実寸の空欄（「着丈：　cm／身幅：　cm」など）を取り除く。
// 出品者が埋める前提の空欄が、そのまま公開されないようにするため（プロンプトでも書かせないが、守られなくても必ずここで消す）。
// 空欄だけの行は消し、中身がなくなった【実寸】の見出しも消す。数字の入った実寸はそのまま残す。
func stripEmptyMeasurements(desc string) string {
	lines := strings.Split(desc, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		segs := strings.FieldsFunc(line, func(r rune) bool { return r == '／' || r == '/' })
		var left []string
		dropped := false
		for _, seg := range segs {
			if emptyMeasure.MatchString(seg) {
				dropped = true
				continue
			}
			left = append(left, seg)
		}
		switch {
		case !dropped:
			kept = append(kept, line)
		case len(left) > 0:
			kept = append(kept, strings.Join(left, "／"))
		}
	}
	// 中身のなくなった【実寸】の見出し（次の見出しまで、または末尾まで、空行しかない）を消す
	var out []string
	for i, line := range kept {
		if strings.TrimSpace(line) == "【実寸】" {
			empty := true
			for _, next := range kept[i+1:] {
				if strings.HasPrefix(strings.TrimSpace(next), "【") {
					break
				}
				if strings.TrimSpace(next) != "" {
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
