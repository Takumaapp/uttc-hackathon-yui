package ai

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParseDraftGoodAnswer(t *testing.T) {
	d, err := parseDraft(goodAnswer, testMasters(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "黒 ウール ジャケット M" || *d.CategoryCode != "jacket" || *d.ColorCode != "black" || *d.MaterialCode != "wool" ||
		d.Brand != nil || *d.SizeLabel != "M" || *d.Condition != 3 || d.GenderTarget != "mens" {
		t.Errorf("draft: %+v", d)
	}
	if d.FitHeight == nil || *d.FitHeight != (FitHeight{Min: 165, Max: 175, Source: "ai"}) {
		t.Errorf("fitHeight: %+v", d.FitHeight)
	}
	if d.SuggestedPrice == nil || *d.SuggestedPrice != 4800 { // 100 円単位に丸める
		t.Errorf("suggestedPrice: %v", d.SuggestedPrice)
	}
	if !strings.Contains(d.Description, "\n") {
		t.Errorf("description should keep newlines: %q", d.Description)
	}
	// 素材は自信 low → 確かめる項目。ブランドは low でも読めていない（null）ので入れない
	if !slices.Equal(d.CheckFields, []string{"materialCode"}) {
		t.Errorf("checkFields: %v", d.CheckFields)
	}
	if len(d.ContainedColorCodes) != 0 {
		t.Errorf("containedColorCodes: %v", d.ContainedColorCodes)
	}
}

func TestParseDraftBrokenJSON(t *testing.T) {
	if _, err := parseDraft(`{"title": "x"`, testMasters(), nil); err == nil {
		t.Error("want error for broken JSON")
	}
}

func TestValidateDraftDropsInvalidCodes(t *testing.T) {
	m := testMasters()
	tests := []struct {
		name  string
		out   aiOutput
		check func(t *testing.T, d Draft)
	}{
		{"parent category is not allowed", aiOutput{Title: "x", CategoryCode: "outerwear", Condition: 3}, func(t *testing.T, d Draft) {
			if d.CategoryCode != nil || !slices.Contains(d.CheckFields, "categoryCode") {
				t.Errorf("category: %v %v", d.CategoryCode, d.CheckFields)
			}
		}},
		{"unknown category code", aiOutput{Title: "x", CategoryCode: "hat", Condition: 3}, func(t *testing.T, d Draft) {
			if d.CategoryCode != nil || !slices.Contains(d.CheckFields, "categoryCode") {
				t.Errorf("category: %v %v", d.CategoryCode, d.CheckFields)
			}
		}},
		{"color 'unknown' becomes null without warning", aiOutput{Title: "x", CategoryCode: "jacket", ColorCode: "unknown", Condition: 3,
			Confidence: map[string]string{"colorCode": "high"}}, func(t *testing.T, d Draft) {
			if d.ColorCode != nil || slices.Contains(d.CheckFields, "colorCode") {
				t.Errorf("color: %v %v", d.ColorCode, d.CheckFields)
			}
		}},
		{"color not in masters is dropped and flagged", aiOutput{Title: "x", CategoryCode: "jacket", ColorCode: "bordeaux", Condition: 3,
			Confidence: map[string]string{"colorCode": "high"}}, func(t *testing.T, d Draft) {
			if d.ColorCode != nil || !slices.Contains(d.CheckFields, "colorCode") {
				t.Errorf("color: %v %v", d.ColorCode, d.CheckFields)
			}
		}},
		{"multi keeps only valid contained colors", aiOutput{Title: "x", CategoryCode: "knit", ColorCode: "multi", Condition: 3,
			ContainedColorCodes: []string{"red", "multi", "gold", "white", "red"}}, func(t *testing.T, d Draft) {
			if !slices.Equal(d.ContainedColorCodes, []string{"red", "white"}) {
				t.Errorf("contained: %v", d.ContainedColorCodes)
			}
		}},
		{"contained colors are ignored when not multi", aiOutput{Title: "x", CategoryCode: "knit", ColorCode: "red", Condition: 3,
			ContainedColorCodes: []string{"white"}}, func(t *testing.T, d Draft) {
			if len(d.ContainedColorCodes) != 0 {
				t.Errorf("contained: %v", d.ContainedColorCodes)
			}
		}},
		{"material not in masters", aiOutput{Title: "x", CategoryCode: "jacket", MaterialCode: "silk", Condition: 3}, func(t *testing.T, d Draft) {
			if d.MaterialCode != nil || !slices.Contains(d.CheckFields, "materialCode") {
				t.Errorf("material: %v %v", d.MaterialCode, d.CheckFields)
			}
		}},
		{"condition out of range", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 7}, func(t *testing.T, d Draft) {
			if d.Condition != nil || !slices.Contains(d.CheckFields, "condition") {
				t.Errorf("condition: %v %v", d.Condition, d.CheckFields)
			}
		}},
		{"unknown gender falls back to unisex", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, GenderTarget: "kids"}, func(t *testing.T, d Draft) {
			if d.GenderTarget != "unisex" || !slices.Contains(d.CheckFields, "genderTarget") {
				t.Errorf("gender: %v %v", d.GenderTarget, d.CheckFields)
			}
		}},
		{"fit height reversed is swapped", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, FitHeightMin: 180, FitHeightMax: 170}, func(t *testing.T, d Draft) {
			if d.FitHeight == nil || d.FitHeight.Min != 170 || d.FitHeight.Max != 180 {
				t.Errorf("fit: %+v", d.FitHeight)
			}
		}},
		{"fit height 0 or out of range is null", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, FitHeightMin: 0, FitHeightMax: 0}, func(t *testing.T, d Draft) {
			if d.FitHeight != nil {
				t.Errorf("fit: %+v", d.FitHeight)
			}
		}},
		{"fit height below 100 is null", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, FitHeightMin: 90, FitHeightMax: 120}, func(t *testing.T, d Draft) {
			if d.FitHeight != nil {
				t.Errorf("fit: %+v", d.FitHeight)
			}
		}},
		{"price below 300 is null", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, SuggestedPrice: 120}, func(t *testing.T, d Draft) {
			if d.SuggestedPrice != nil {
				t.Errorf("price: %v", *d.SuggestedPrice)
			}
		}},
		{"empty title is flagged", aiOutput{Title: "  ", CategoryCode: "jacket", Condition: 3}, func(t *testing.T, d Draft) {
			if d.Title != "" || len(d.CheckFields) == 0 || d.CheckFields[0] != "title" {
				t.Errorf("title: %q %v", d.Title, d.CheckFields)
			}
		}},
		{"missing confidence counts as low", aiOutput{Title: "x", CategoryCode: "jacket", Condition: 3, ColorCode: "black"}, func(t *testing.T, d Draft) {
			if d.Confidence["colorCode"] != "low" || !slices.Contains(d.CheckFields, "colorCode") {
				t.Errorf("confidence: %v %v", d.Confidence, d.CheckFields)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, validateDraft(tt.out, m))
		})
	}
}

func TestValidateDraftCleansText(t *testing.T) {
	out := aiOutput{
		Title:         "  とても　長い\nタイトル " + strings.Repeat("あ", 60),
		Description:   "・1行目\r\n・2行目\x00",
		Brand:         "\tUNITED   ARROWS ",
		BrandEvidence: "内側のタグ",
		SizeLabel:     strings.Repeat("L", 30),
		CategoryCode:  "jacket", Condition: 2,
	}
	d := validateDraft(out, testMasters())
	if n := utf8.RuneCountInString(d.Title); n > 40 || strings.ContainsAny(d.Title, "\n\t") {
		t.Errorf("title (%d): %q", n, d.Title)
	}
	if d.Description != "・1行目\n・2行目" {
		t.Errorf("description: %q", d.Description)
	}
	if d.Brand == nil || *d.Brand != "UNITED ARROWS" {
		t.Errorf("brand: %v", d.Brand)
	}
	if d.SizeLabel == nil || utf8.RuneCountInString(*d.SizeLabel) != 20 {
		t.Errorf("sizeLabel: %v", d.SizeLabel)
	}
}

func TestPromptAndSchemaUseOnlyMasterCodes(t *testing.T) {
	m := testMasters()
	p := buildPrompt(m, 2, nil)
	for _, want := range []string{"jacket: ジャケット（アウター）", "multi: マルチカラー", "wool: ウール", "3: 目立った傷や汚れなし", "写真が2枚"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt does not contain %q", want)
		}
	}
	if strings.Contains(p, "- outerwear:") {
		t.Error("parent category must not be offered")
	}
	props := draftSchema(m)["properties"].(map[string]any)
	cats := props["categoryCode"].(map[string]any)["enum"].([]string)
	if !slices.Equal(cats, []string{"jacket", "knit"}) {
		t.Errorf("category enum: %v", cats)
	}
	colors := props["colorCode"].(map[string]any)["enum"].([]string)
	if !slices.Contains(colors, "multi") || !slices.Contains(colors, unknownCode) {
		t.Errorf("color enum: %v", colors)
	}
	contained := props["containedColorCodes"].(map[string]any)["items"].(map[string]any)["enum"].([]string)
	if slices.Contains(contained, "multi") {
		t.Errorf("contained colors must not include multi: %v", contained)
	}
}

func TestStripEmptyMeasurements(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"空欄の実寸の行と見出しを消す",
			"【商品の特徴】\n黒のジャケット。\n\n【実寸】\n着丈：　cm／身幅：　cm／肩幅：　cm／袖丈：　cm\n\n【状態】\n良好",
			"【商品の特徴】\n黒のジャケット。\n\n\n【状態】\n良好"},
		{"末尾の実寸も消す", "【状態】\n良好\n\n【実寸】\nウエスト：　cm／股下：　cm", "【状態】\n良好"},
		{"数字のある実寸は残す", "【実寸】\n着丈：68cm／身幅：52cm", "【実寸】\n着丈：68cm／身幅：52cm"},
		{"空欄だけ消して数字のある項目は残す", "【実寸】\n着丈：68cm／身幅：　cm", "【実寸】\n着丈：68cm"},
		{"普通の文は変えない", "【サイズ・素材】\n・サイズ：M（タグより）", "【サイズ・素材】\n・サイズ：M（タグより）"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripEmptyMeasurements(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
