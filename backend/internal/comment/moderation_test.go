package comment

import "testing"

func TestCheckRules(t *testing.T) {
	cases := []struct {
		text     string
		isSeller bool
		neg      string
		want     string // "" なら通す
	}{
		// 通す：ふつうの質問・感想（誤って止めないこと）
		{"肩幅は何cmですか？", false, "ok", ""},
		{"おまけは付きますか？", false, "ok", ""},
		{"2回着たばかりですか？", false, "ok", ""},
		{"毛玉やゴミの付着はありますか？", false, "ok", ""},
		{"きれいな色ですね", false, "ok", ""},
		{"オンラインで見たものと同じですか", false, "ok", ""},
		{"10000円で買える物の中で一番好きです", false, "ok", ""},
		{"DMで相談してもいいですか", false, "ok", ""},
		// 連絡先・外部での取引
		{"090-1234-5678", false, "ok", ReasonContact},
		{"０９０１２３４５６７８まで", false, "ok", ReasonContact},
		{"mail: taro@example.com", false, "ok", ReasonContact},
		{"詳しくは https://example.com で", false, "ok", ReasonContact},
		{"ＬＩＮＥ交換しませんか", false, "ok", ReasonContact},
		{"インスタやってます", false, "ok", ReasonContact},
		{"@taro_shop にDMください", false, "ok", ReasonContact},
		{"直接取引でお願いします", false, "ok", ReasonContact},
		{"他のサイトで安く売ってます", true, "ok", ReasonContact},
		// 値下げ（出品者は止めない）
		{"値下げできますか", false, "none", ReasonDiscountNG},
		{"お値引きは可能ですか", false, "ok", ReasonAskPrivately},
		{"8,000円になりませんか", false, "ok", ReasonAskPrivately},
		{"値下げは考えていません", true, "ok", ""},
		// 乱暴な言葉
		{"バカじゃないの", false, "ok", ReasonAbusive},
		{"ふざけんな", true, "ok", ReasonAbusive},
	}
	for _, c := range cases {
		got := checkRules(c.text, c.isSeller, c.neg)
		switch {
		case c.want == "" && got != nil:
			t.Errorf("%q: should pass, got %s", c.text, got.Reason)
		case c.want != "" && (got == nil || got.Reason != c.want):
			t.Errorf("%q: want %s, got %+v", c.text, c.want, got)
		}
	}
}

func TestLooksGray(t *testing.T) {
	for text, want := range map[string]bool{
		"はい、付いています。":     false,
		"ブランドは BEAMS です": true,
		"ゼロキューゼロの…":      true,
		"肩幅は48cmです":      false,
		"お手頃な値段になりませんか":  true, // 出品者以外の値下げの言い換え
	} {
		if got := looksGray(text, false); got != want {
			t.Errorf("%q: got %v", text, got)
		}
	}
	if looksGray("お値段そのままです", true) {
		t.Error("seller price words should not be gray")
	}
}

func TestContainsContact(t *testing.T) {
	for _, s := range []string{"LINEで連絡ください", "090-1234-5678", "https://example.com", "ｍａｉｌ＠ｅｘａｍｐｌｅ．ｃｏｍ", "直接取引できます"} {
		if !ContainsContact(s) {
			t.Errorf("ContainsContact(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"黒のジャケットを探しています", "170cmでも着られるもの", "おまけ付きでも大丈夫"} {
		if ContainsContact(s) {
			t.Errorf("ContainsContact(%q) = true, want false", s)
		}
	}
}
