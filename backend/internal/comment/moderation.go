package comment

import (
	"regexp"
	"strings"
)

// 投稿の前のチェック（決まったルールの部分）。速くてお金がかからないので、いつも最初にこれを使う。
// ここで止まらなかったものだけ、必要なときに AI（Gemini）にも確かめてもらう（usecase.go の review）。
//
// ルールは「言い換えると簡単にすり抜けられる」ので、取りこぼしは AI に任せる。
// 逆に、ふつうの質問を止めてしまう（誤って止める）のは困るので、ルールはわかりやすいものだけにしている
// （例：「おまけ」を止めないよう「まけ」だけでは止めない。「ばかり」を止めないよう、ひらがなの「ばか」は入れない）。

// normalizeForCheck は全角の英数字・記号を半角にし、英字を小文字にする（「０９０」「ＬＩＮＥ」「＠」も同じに見るため）。
func normalizeForCheck(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E: // 全角の ！〜～ → 半角
			return r - 0xFEE0
		case r == '　': // 全角の空白
			return ' '
		}
		return r
	}, s)
	return strings.ToLower(s)
}

var (
	// 電話番号：区切りのある形（03-1234-5678・090 1234 5678）、区切りのない携帯（09012345678）、+81
	phoneRe = regexp.MustCompile(`0\d{1,4}[-ー−‐― ]\d{1,4}[-ー−‐― ]\d{3,4}|(^|\D)0[5789]0\d{8}(\D|$)|\+81`)
	// メールアドレス
	emailRe = regexp.MustCompile(`[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	// URL・ほかのサイトのアドレス
	urlRe = regexp.MustCompile(`https?://|www\.|[a-z0-9\-]+\.(com|net|org|jp|me|io|ly|be|co|shop|store|info|link)\b`)
	// LINE・SNS のアカウント・連絡先を聞く言葉
	contactWordRe = regexp.MustCompile(`(^|[^a-z])line\s*(id|交換|追加|で|に|の|@)|line\.me|ライン\s*(id|交換|追加|で(連絡|やり|話|送|交換))|` +
		`インスタ|instagram|twitter|ツイッター|tiktok|ティックトック|facebook|フェイスブック|discord|telegram|wechat|kakao|カカオ|` +
		`メアド|メルアド|メールアドレス|gmail|電話番号|(^|[^a-z0-9._%+\-])@[a-z0-9_.]{3,}|(^|[^a-z])id\s*[:=]\s*[a-z0-9_.]{3,}`)
	// アプリの外での取引の誘い
	offPlatformRe = regexp.MustCompile(`直接(取引|お取引|やりとり|やり取り|購入|買|売|会|渡|連絡)|手渡し|現金で|振込|振り込み|口座|paypay|ペイペイ|` +
		`(他|ほか|別)の?(サイト|アプリ)|外部(の)?(サイト|アプリ)|アプリの外|アプリ外`)
	// 値下げのお願い（DM の discountRe（internal/ai/dm_answer.go）より狭くしてある。公開のコメントでは誤って止めると困るため）
	discountRuleRe = regexp.MustCompile(`値下げ|値引|割引|安く(なり|でき|して|なら|お願い)|まけて|負けて|` +
		`(お値段|価格|値段).*(相談|交渉)|[0-9,]+\s*円(に|で)(なり|して|でき|お願い|どう|いかが)`)
	// 乱暴な言葉（はっきりしたものだけ。あいまいなものは AI に任せる）
	abusiveRe = regexp.MustCompile(`馬鹿|バカ|アホ|あほ|クソ|くそ|死ね|殺す|ころす|ふざけんな|ふざけるな|ぼったくり|ボッタクリ|` +
		`詐欺師|うざい|ウザい|きもい|キモい|ブス`)

	// AI にも確かめてもらう目印（出品者の書き込み・返信のとき。買い手の質問はいつも AI に回すので使わない）：
	// 長い数字・英字の並び（電話番号・ID の言い換え）、連絡・取引・強い言葉に近い言葉
	grayRe = regexp.MustCompile(`\d{4,}|[a-z]{3,}|連絡|やりとり|やり取り|交換|教えて|アカウント|外で|サイト|直接|` +
		`最低|ひど|詐欺|ふざけ|二度と|消え|むかつ|ムカつ|迷惑|ゼロ`)
	// 出品者以外の返信では、値下げの言い換えも AI に確かめてもらう
	grayDiscountRe = regexp.MustCompile(`安|値|円|割|まけ|負け|価格`)
)

// 利用者に見せる文（やさしく、どうすればよいかがわかるように）。
const (
	msgContact      = "連絡先の書き込みや、アプリの外での取引のお誘いはできません。電話番号・メールアドレス・LINE や SNS のアカウント・ほかのサイトの URL などは書かずに、取引はアプリの中で行ってください。"
	msgDiscountNG   = "この商品は、出品者が「値下げ交渉は受け付けない」と設定しています。申し訳ありませんが、いまの価格でご検討ください。"
	msgAskPrivately = "値下げのご相談は、みんなに見えるコメントではなく、出品者へのメッセージ（ほかの人には見えません）でお願いします。"
	msgAbusive      = "強い言い方になっているようです。やわらかい言い方に書き直してもらえると、出品者も答えやすくなります。"
)

// rejection は止めた理由から、利用者に見せる文のついたエラーを作る。
// 値下げのお願いは、どの商品でも公開のコメントでは止める。文は商品の設定で変える：受け付けない商品は「受け付けない設定です」、
// 相談できる商品は「出品者へのメッセージ（DM）で相談して」（画面はメッセージへのリンクも出す）。出品者自身の書き込みは値下げでは止めない。
func rejection(reason string, negotiation string, by string) *RejectedError {
	switch reason {
	case ReasonContact:
		return &RejectedError{Reason: ReasonContact, Message: msgContact, By: by}
	case ReasonAbusive:
		return &RejectedError{Reason: ReasonAbusive, Message: msgAbusive, By: by}
	case ReasonDiscountNG, ReasonAskPrivately:
		if negotiation == "none" {
			return &RejectedError{Reason: ReasonDiscountNG, Message: msgDiscountNG, By: by}
		}
		return &RejectedError{Reason: ReasonAskPrivately, Message: msgAskPrivately, By: by}
	}
	return nil
}

// checkRules は決まったルールで確かめる。止めるときは *RejectedError、通すときは nil。
// 順番：連絡先・外部での取引 → 値下げ（出品者以外だけ）→ 乱暴な言葉。
func checkRules(text string, isSeller bool, negotiation string) *RejectedError {
	t := normalizeForCheck(text)
	if phoneRe.MatchString(t) || emailRe.MatchString(t) || urlRe.MatchString(t) || contactWordRe.MatchString(t) || offPlatformRe.MatchString(t) {
		return rejection(ReasonContact, negotiation, "rule")
	}
	if !isSeller && discountRuleRe.MatchString(t) {
		return rejection(ReasonDiscountNG, negotiation, "rule")
	}
	if abusiveRe.MatchString(t) {
		return rejection(ReasonAbusive, negotiation, "rule")
	}
	return nil
}

// looksGray は、ルールでは止めなかったが AI にも確かめてもらったほうがよさそうか
// （出品者の書き込みと、出品者以外の返信のときに使う。Gemini を呼ぶ回数をおさえるため）。
func looksGray(text string, isSeller bool) bool {
	t := normalizeForCheck(text)
	if grayRe.MatchString(t) {
		return true
	}
	return !isSeller && grayDiscountRe.MatchString(t)
}

// ContainsContact は、連絡先（電話番号・メールアドレス・LINE や SNS のアカウント）・URL・アプリの外での取引の誘いが
// 書かれているかを、決まったルール（checkRules の最初の段と同じ正規表現）だけで確かめる。AI は使わない。
// 公開の「探してます」投稿のひとこと（wanted モジュール）が使う。
func ContainsContact(text string) bool {
	t := normalizeForCheck(text)
	return phoneRe.MatchString(t) || emailRe.MatchString(t) || urlRe.MatchString(t) ||
		contactWordRe.MatchString(t) || offPlatformRe.MatchString(t)
}

// ContactMessage は ContainsContact で止めたときに見せる文（コメントと同じ）。
const ContactMessage = msgContact
