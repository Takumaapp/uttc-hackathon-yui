package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
)

// addHint は辞書で見つけた言葉を結果に入れる。カテゴリ・対象は最初に見つけた 1 つだけ、色・素材は複数。
func addHint(out *item.Normalization, e dictEntry) {
	switch e.kind {
	case hintCategory:
		if out.CategoryCode == nil {
			c := e.code
			out.CategoryCode = &c
		}
	case hintColor:
		if !slices.Contains(out.ColorCodes, e.code) {
			out.ColorCodes = append(out.ColorCodes, e.code)
		}
	case hintMaterial:
		if !slices.Contains(out.MaterialCodes, e.code) {
			out.MaterialCodes = append(out.MaterialCodes, e.code)
		}
	case hintGender:
		if out.GenderTarget == nil {
			g := e.code
			out.GenderTarget = &g
		}
	}
}

// toKatakana はひらがなをカタカナにそろえる（「くろ」も「クロ」も同じに扱うため）。
func toKatakana(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 0x3041 && r <= 0x3096 { // ぁ〜ゖ
			return r + 0x60
		}
		return r
	}, s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// =========================================================
// Gemini への頼み方
// =========================================================

func normalizeSystemPrompt(m NormalizeMasters) string {
	var b strings.Builder
	b.WriteString("あなたはフリマアプリ（服と靴）の検索キーワードを、決められた絞り込みの項目に直す係です。\n")
	b.WriteString("ルール：\n")
	b.WriteString("- categoryCode・colorCodes・materialCodes は、下の一覧のコードだけを使う。キーワードに書かれていない項目は null か空の配列にする\n")
	b.WriteString("- 一覧にない色は、いちばん近い色にまとめる（例：ボルドー→red、キャメル→brown、アイボリー→white、オリーブ→khaki、ワイン→red）\n")
	b.WriteString("- 色・素材は複数でもよい。服の種類（例：ライダース→jacket、チノ→pants、カーディガン→knit）はいちばん近い子カテゴリにする\n")
	b.WriteString("- heightCm は着る人の身長が書かれているときだけ（例：170cm・170くらい → 170）。靴のサイズ（27cm など）は入れない\n")
	b.WriteString("- genderTarget はメンズ・レディース・男女兼用がはっきり書かれているときだけ（mens / womens / unisex）\n")
	b.WriteString("- remainingKeyword には、上の項目で表せなかった言葉（ブランド名・型番・雰囲気など）を、キーワードに書かれた形のまま空白区切りで入れる。項目に直せた言葉は入れない\n")
	b.WriteString("\nカテゴリ（code: 名前）:\n")
	for _, c := range m.Categories {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	b.WriteString("\n色:\n")
	for _, c := range m.Colors {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	b.WriteString("\n素材:\n")
	for _, c := range m.Materials {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	return b.String()
}

func codesOf(list []item.CodeName) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.Code)
	}
	return out
}

// normalizeSchema は Gemini に返してほしい JSON の形。コードは enum で一覧のものだけに絞る。
func normalizeSchema(m NormalizeMasters) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"categoryCode":     map[string]any{"type": []string{"string", "null"}, "enum": append(codesOf(m.Categories), "")},
			"colorCodes":       map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": codesOf(m.Colors)}},
			"materialCodes":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": codesOf(m.Materials)}},
			"heightCm":         map[string]any{"type": []string{"integer", "null"}},
			"genderTarget":     map[string]any{"type": []string{"string", "null"}, "enum": []string{"mens", "womens", "unisex", ""}},
			"remainingKeyword": map[string]any{"type": "string"},
		},
		"required": []string{"categoryCode", "colorCodes", "materialCodes", "heightCm", "genderTarget", "remainingKeyword"},
	}
}

// parseNormalization は Gemini の答えを読み、マスタにないコード・ありえない値を捨てる。
func parseNormalization(raw string, m NormalizeMasters) (item.Normalization, error) {
	var got struct {
		CategoryCode     *string  `json:"categoryCode"`
		ColorCodes       []string `json:"colorCodes"`
		MaterialCodes    []string `json:"materialCodes"`
		HeightCm         *int     `json:"heightCm"`
		GenderTarget     *string  `json:"genderTarget"`
		RemainingKeyword string   `json:"remainingKeyword"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return item.Normalization{}, fmt.Errorf("parse gemini output: %w", err)
	}
	out := item.Normalization{ColorCodes: []string{}, MaterialCodes: []string{}}
	if got.CategoryCode != nil && slices.Contains(codesOf(m.Categories), *got.CategoryCode) {
		out.CategoryCode = got.CategoryCode
	}
	for _, c := range got.ColorCodes {
		if slices.Contains(codesOf(m.Colors), c) && !slices.Contains(out.ColorCodes, c) {
			out.ColorCodes = append(out.ColorCodes, c)
		}
	}
	for _, c := range got.MaterialCodes {
		if slices.Contains(codesOf(m.Materials), c) && !slices.Contains(out.MaterialCodes, c) {
			out.MaterialCodes = append(out.MaterialCodes, c)
		}
	}
	if got.HeightCm != nil && *got.HeightCm >= minFitHeight && *got.HeightCm <= maxFitHeight {
		out.HeightCm = got.HeightCm
	}
	if got.GenderTarget != nil && slices.Contains([]string{"mens", "womens", "unisex"}, *got.GenderTarget) {
		out.GenderTarget = got.GenderTarget
	}
	out.RemainingKeyword = strings.Join(strings.Fields(got.RemainingKeyword), " ")
	if utf8.RuneCountInString(out.RemainingKeyword) > maxNormalizeKeyword {
		out.RemainingKeyword = string([]rune(out.RemainingKeyword)[:maxNormalizeKeyword])
	}
	return out, nil
}

// ErrInvalidKeyword は POST /api/ai/normalize-search のキーワードが空・長すぎること（→ 400）。
var ErrInvalidKeyword = errors.New("invalid keyword")

// NormalizeForUser は POST /api/ai/normalize-search（検索窓で「こう読み取ります」を見せる確認・デモ用）。
func (n *Normalizer) NormalizeForUser(ctx context.Context, userID uuid.UUID, keyword string) (item.Normalization, error) {
	k := strings.TrimSpace(keyword)
	if k == "" || utf8.RuneCountInString(k) > maxNormalizeKeyword || !utf8.ValidString(k) {
		return item.Normalization{}, ErrInvalidKeyword
	}
	res, err := n.Normalize(ctx, &userID, k)
	if err != nil {
		return item.Normalization{}, err
	}
	res.Applied = []string{}
	return res, nil
}
