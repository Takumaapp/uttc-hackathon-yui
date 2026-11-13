package ai

import (
	"slices"
	"strings"
	"testing"
)

// QA で見つかった下書き：メンズ・165〜175cm と確認したのに、レディース向けの文章が残る。
const womenyDescription = "【商品の特徴】\nレザーのライダースジャケット。ジップのポケットが付いています。\n\n" +
	"【サイズ・素材】\n・サイズ感の目安：レディースMサイズ相当（身長150〜160cm くらい）\n\n" +
	"【状態】\n目立った傷や汚れなし\n\n" +
	"【おすすめの着こなし】\nフェミニンなワンピースやスカートと合わせた甘辛ミックスに。\n\n写真で状態をご確認ください。"

func TestApplyHintRewritesConflictingText(t *testing.T) {
	d := Draft{
		Title: "レディース レザー ジャケット ブラック", Description: womenyDescription, GenderTarget: "womens",
		Confidence: map[string]string{"genderTarget": "medium", "fitHeight": "medium"}, CheckFields: []string{"genderTarget"},
	}
	applyHint(&d, &DraftHint{GenderTarget: "mens", FitHeightMin: 165, FitHeightMax: 175})

	if d.GenderTarget != "mens" || d.FitHeight == nil || d.FitHeight.Min != 165 || d.FitHeight.Max != 175 {
		t.Errorf("gender/height not applied: %+v %+v", d.GenderTarget, d.FitHeight)
	}
	if d.Title != "レザー ジャケット ブラック" {
		t.Errorf("title: %q", d.Title)
	}
	for _, bad := range []string{"レディース", "フェミニン", "ワンピース", "スカート", "甘辛", "150", "160"} {
		if strings.Contains(d.Description, bad) {
			t.Errorf("description still has %q:\n%s", bad, d.Description)
		}
	}
	for _, want := range []string{"・サイズ感の目安：身長 165〜175cm くらい", "レザーのライダースジャケット", "写真で状態をご確認ください。"} {
		if !strings.Contains(d.Description, want) {
			t.Errorf("description lost %q:\n%s", want, d.Description)
		}
	}
	if strings.Contains(d.Description, "【おすすめの着こなし】") {
		t.Errorf("empty heading should be removed:\n%s", d.Description)
	}
	if slices.Contains(d.CheckFields, "genderTarget") {
		t.Errorf("confirmed gender should not be flagged: %v", d.CheckFields)
	}
}

func TestApplyHintWomensDropsMenSentences(t *testing.T) {
	d := Draft{Description: "【商品の特徴】\nゆったりしたシルエット。メンズライクな一着です。\n【おすすめの着こなし】\nスカートにも合います。",
		Confidence: map[string]string{}}
	applyHint(&d, &DraftHint{GenderTarget: "womens"})
	if strings.Contains(d.Description, "メンズ") || !strings.Contains(d.Description, "スカートにも合います。") || !strings.Contains(d.Description, "ゆったりしたシルエット。") {
		t.Errorf("description: %q", d.Description)
	}
}

func TestApplyHintHeightLineRemovedWithoutHeight(t *testing.T) {
	d := Draft{Description: "【サイズ・素材】\n・素材：レザー調\n・サイズ感の目安：身長 150〜160cm くらい（写真からの推定）", Confidence: map[string]string{}}
	applyHint(&d, &DraftHint{GenderTarget: "mens"})
	if strings.Contains(d.Description, "150") || !strings.Contains(d.Description, "素材：レザー調") {
		t.Errorf("description: %q", d.Description)
	}
}

func TestApplyHintUnisexAndEmptyHintKeepText(t *testing.T) {
	d := Draft{Description: womenyDescription, Title: "t", Confidence: map[string]string{}}
	applyHint(&d, nil)
	applyHint(&d, &DraftHint{GenderTarget: "kids", FitHeightMin: 50, FitHeightMax: 60}) // 使えない値は指定なし
	if d.Description != womenyDescription {
		t.Errorf("description changed: %q", d.Description)
	}
	applyHint(&d, &DraftHint{GenderTarget: "unisex"}) // 男女兼用は性別の言葉を消さない
	if !strings.Contains(d.Description, "ワンピース") {
		t.Errorf("unisex must not strip: %q", d.Description)
	}
}

func TestBuildPromptIncludesHint(t *testing.T) {
	p := buildPrompt(testMasters(), 1, &DraftHint{GenderTarget: "mens", FitHeightMin: 165, FitHeightMax: 175})
	if !strings.Contains(p, "対象はメンズ") || !strings.Contains(p, "165〜175cm") {
		t.Errorf("prompt: %s", p)
	}
	if strings.Contains(buildPrompt(testMasters(), 1, nil), "出品者が確認した条件") {
		t.Error("no hint, no hint text")
	}
}

func TestBrandWithoutEvidenceIsDropped(t *testing.T) {
	out := aiOutput{
		Title: "ZARA BASIC レザー ジャケット ブラック", CategoryCode: "jacket", Condition: 3,
		Description: "【商品の特徴】\nZARA BASICのライダースジャケット。ジップが付いています。\n【サイズ・素材】\n・ブランド：ZARA BASIC",
		Brand:       "ZARA BASIC", Confidence: map[string]string{"brand": "high"},
	}
	d := validateDraft(out, testMasters())
	if d.Brand != nil {
		t.Errorf("brand: %v", *d.Brand)
	}
	if d.Title != "レザー ジャケット ブラック" || strings.Contains(strings.ToLower(d.Description), "zara") || !strings.Contains(d.Description, "ジップが付いています。") {
		t.Errorf("title %q description %q", d.Title, d.Description)
	}
	if d.Confidence["brand"] != "low" {
		t.Errorf("confidence: %v", d.Confidence["brand"])
	}
}

func TestBrandWithEvidenceKeptAndFlaggedWhenNotHigh(t *testing.T) {
	out := aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, Brand: "UNIQLO", BrandEvidence: "左胸のロゴ", Confidence: map[string]string{"brand": "high"}}
	if d := validateDraft(out, testMasters()); d.Brand == nil || slices.Contains(d.CheckFields, "brand") {
		t.Errorf("high: %v %v", d.Brand, d.CheckFields)
	}
	out.Confidence["brand"] = "medium"
	if d := validateDraft(out, testMasters()); d.Brand == nil || !slices.Contains(d.CheckFields, "brand") {
		t.Errorf("medium: %v %v", d.Brand, d.CheckFields)
	}
}

func TestPhotoSizeWithoutHighConfidenceIsDropped(t *testing.T) {
	raw := `{"title":"XS レザー ジャケット","description":"【サイズ・素材】\n・サイズ：XS（タグより）\n・素材：レザー調","categoryCode":"jacket","condition":3,` +
		`"sizeLabel":"XS","genderTarget":"mens","confidence":{"sizeLabel":"medium"}}`
	d, err := parseDraft(raw, testMasters(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.SizeLabel != nil || d.Title != "レザー ジャケット" || strings.Contains(d.Description, "XS") || !strings.Contains(d.Description, "素材：レザー調") {
		t.Errorf("size %v title %q description %q", d.SizeLabel, d.Title, d.Description)
	}
}

// プロフィール由来のゆるいヒント：AI が対象を high と言い切っていればそのまま、そうでなければプロフィールで直す。
func TestApplySoftHint(t *testing.T) {
	soft := &DraftHint{GenderTarget: "mens", FitHeightMin: 165, FitHeightMax: 175, Soft: true}

	// AI が medium：プロフィールで直し、文章も合わせる
	d := Draft{
		Title: "レディース レザー ジャケット", Description: womenyDescription, GenderTarget: "womens",
		Confidence: map[string]string{"genderTarget": "medium"}, CheckFields: []string{"genderTarget"},
	}
	applyHint(&d, soft)
	if d.GenderTarget != "mens" || d.FitHeight == nil || d.FitHeight.Min != 165 {
		t.Errorf("medium は直す: %+v %+v", d.GenderTarget, d.FitHeight)
	}
	if strings.Contains(d.Description, "フェミニン") || strings.Contains(d.Title, "レディース") {
		t.Errorf("文章も合わせる: %q / %s", d.Title, d.Description)
	}

	// AI が high（身長にも自信あり）：何も変えない
	d = Draft{
		Title: "レディース ワンピース", Description: "ワンピースです。", GenderTarget: "womens",
		FitHeight:  &FitHeight{Min: 150, Max: 160, Source: "ai"},
		Confidence: map[string]string{"genderTarget": "high", "fitHeight": "medium"},
	}
	applyHint(&d, soft)
	if d.GenderTarget != "womens" || d.FitHeight.Min != 150 || d.Title != "レディース ワンピース" {
		t.Errorf("high は変えない: %+v %+v %q", d.GenderTarget, d.FitHeight, d.Title)
	}

	// 指示（プロンプト）には足さない
	if p := buildPrompt(testMasters(), 1, soft); strings.Contains(p, "出品者が確認した条件") {
		t.Errorf("ゆるいヒントは指示に入れない: %s", p)
	}
}
