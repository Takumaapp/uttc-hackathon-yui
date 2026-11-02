// Package shipping は配送まわりの「計算だけ」をまとめた小さな部屋（DB も HTTP も使わない）。
// 運送会社と追跡番号、都道府県ごとの到着の目安（ETA）、取引画面の目安タイムラインを持つ。
package shipping

import (
	"net/url"
	"strings"
)

// 運送会社のコード（DB の CHECK 制約と同じ。db-design.md 1.12）。
const (
	CarrierYamato    = "yamato"
	CarrierSagawa    = "sagawa"
	CarrierJapanPost = "japanpost"
	CarrierOther     = "other"
)

// Carriers は画面の選択肢の順番。
var Carriers = []string{CarrierYamato, CarrierSagawa, CarrierJapanPost, CarrierOther}

// CarrierNames は画面に出す名前。
var CarrierNames = map[string]string{
	CarrierYamato:    "ヤマト運輸",
	CarrierSagawa:    "佐川急便",
	CarrierJapanPost: "日本郵便",
	CarrierOther:     "その他",
}

// trackingPage は各社の公式の追跡ページ（URL はここ 1 か所だけに書く）。
//
// 確認のしかた（運送会社のサイトを機械で読みに行ったり API を呼んだりはしていない）：
//   - 2026-11-02 に、公式ページと公開情報を調べて形を確かめた。
//   - 日本郵便：公式のお知らせ（post.japanpost.jp/notification/productinformation/2019/1023_03.html）に
//     検索ページ https://trackings.post.japanpost.jp/services/srv/search/ がある。番号つきの直リンク
//     （direct?reqCodeNo1=番号）は、配達完了メールに載る形として公開記事で紹介されている。公式の文書には明記がない。
//   - 佐川急便：k2k.sagawa-exp.co.jp の okurijosearch.do?okurijoNo=番号 が長く使われている形
//     （古い記事 lifehacker.jp/article/kuronekourl/ にもある）。現在の動作は本番公開前に実際の番号で目視確認する。
//   - ヤマト運輸：番号つきの URL は公式に見つからず、非公式に出回る形もエラーになる報告があったので使わない。
//     公式の「荷物お問い合わせ」ページ（toi.kuronekoyamato.co.jp/cgi-bin/tneko）へ案内し、番号のコピーボタンで補う。
//   - 「その他」は URL を持たない（コピーボタンだけ）。
//
// {number} は追跡番号（ハイフンなし）に置きかえる。Prefill が false の会社は、番号を入れない URL を開く。
type trackingPage struct {
	URL     string
	Prefill bool
}

var trackingPages = map[string]trackingPage{
	CarrierYamato:    {URL: "https://toi.kuronekoyamato.co.jp/cgi-bin/tneko", Prefill: false},
	CarrierSagawa:    {URL: "https://k2k.sagawa-exp.co.jp/p/web/okurijosearch.do?okurijoNo={number}", Prefill: true},
	CarrierJapanPost: {URL: "https://trackings.post.japanpost.jp/services/srv/search/direct?reqCodeNo1={number}&locale=ja", Prefill: true},
}

// ValidCarrier は運送会社のコードとして正しいか。
func ValidCarrier(code string) bool { _, ok := CarrierNames[code]; return ok }

// TrackingLink は「配送状況を見る」のリンク先。link が "" なら、その会社はリンクを持たない（コピーボタンだけ）。
// prefilled が false なら、リンク先で番号を入れ直す必要がある（画面はコピーボタンを目立たせる）。
func TrackingLink(carrier, number string) (link string, prefilled bool) {
	p, ok := trackingPages[carrier]
	if !ok {
		return "", false
	}
	if !p.Prefill {
		return p.URL, false
	}
	digits := strings.ReplaceAll(number, "-", "")
	return strings.ReplaceAll(p.URL, "{number}", url.QueryEscape(digits)), true
}

// 追跡番号の大きさ（数字の個数）。ヤマト 12 桁・佐川 11〜12 桁・日本郵便 11〜13 桁を含む、ゆるい範囲。
const (
	minTrackingDigits = 8
	maxTrackingDigits = 20
	maxTrackingLength = 30 // ハイフンを含む長さ
)

// NormalizeTracking は追跡番号を整える：空白を取り、全角の数字・ハイフンを半角にする。
// 空白は途中にあっても取る（「1234 5678 9012」の貼りつけ対策）。
func NormalizeTracking(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == '　' || r == '\t':
			continue
		case r >= '０' && r <= '９':
			b.WriteRune(r - '０' + '0')
		case r == '－' || r == 'ー' || r == '‐' || r == '−' || r == '―':
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ValidTracking は整えたあとの追跡番号が「数字とハイフンだけ・数字が 8〜20 個」か（ゆるい確認）。
// 先頭と末尾は数字、ハイフンは続けない。
func ValidTracking(n string) bool {
	if len(n) == 0 || len(n) > maxTrackingLength {
		return false
	}
	digits := 0
	prevHyphen := true // 先頭がハイフンなら不正にする
	for i := 0; i < len(n); i++ {
		c := n[i]
		switch {
		case c >= '0' && c <= '9':
			digits++
			prevHyphen = false
		case c == '-':
			if prevHyphen {
				return false
			}
			prevHyphen = true
		default:
			return false
		}
	}
	return !prevHyphen && digits >= minTrackingDigits && digits <= maxTrackingDigits
}
