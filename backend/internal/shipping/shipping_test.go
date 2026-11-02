package shipping

import (
	"strings"
	"testing"
	"time"
)

func p(s string) *string { return &s }

func TestPrefecturesAre47AndValid(t *testing.T) {
	names := Prefectures()
	if len(names) != 47 {
		t.Fatalf("want 47, got %d", len(names))
	}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] || !ValidPrefecture(n) {
			t.Errorf("duplicate or invalid: %s", n)
		}
		seen[n] = true
	}
	if ValidPrefecture("東京") || ValidPrefecture("") {
		t.Error("partial names must be invalid")
	}
}

func TestEstimateDays(t *testing.T) {
	tests := []struct {
		name     string
		from, to *string
		min, max int
		known    bool
	}{
		{"same prefecture", p("東京都"), p("東京都"), 1, 1, true},
		{"same region", p("東京都"), p("神奈川県"), 1, 2, true},
		{"neighbouring region", p("東京都"), p("愛知県"), 1, 2, true},
		{"neighbouring region reversed", p("愛知県"), p("東京都"), 1, 2, true},
		{"far", p("東京都"), p("福岡県"), 2, 3, true},
		{"hokkaido to kanto is far", p("北海道"), p("東京都"), 2, 3, true},
		{"okinawa", p("東京都"), p("沖縄県"), 3, 4, true},
		{"okinawa reversed", p("沖縄県"), p("大阪府"), 3, 4, true},
		{"okinawa same", p("沖縄県"), p("沖縄県"), 1, 1, true},
		{"missing from", nil, p("東京都"), 2, 4, false},
		{"missing to", p("東京都"), nil, 2, 4, false},
		{"unknown name", p("東京都"), p("ほげ県"), 2, 4, false},
	}
	for _, tt := range tests {
		got := EstimateDays(tt.from, tt.to)
		if got.MinDays != tt.min || got.MaxDays != tt.max || got.Known != tt.known {
			t.Errorf("%s: got %+v", tt.name, got)
		}
	}
}

func TestEveryPairHasSaneDays(t *testing.T) {
	for _, a := range Prefectures() {
		for _, b := range Prefectures() {
			e := EstimateDays(&a, &b)
			if !e.Known || e.MinDays < 1 || e.MaxDays < e.MinDays || e.MaxDays > 4 {
				t.Fatalf("%s -> %s: %+v", a, b, e)
			}
		}
	}
}

func TestTrackingValidation(t *testing.T) {
	ok := []string{"123456789012", "1234-5678-9012", "12345678", "12345678901234567890"}
	bad := []string{"", "1234567", "123456789012345678901", "1234-5678-abcd", "-12345678", "12345678-", "1234--5678", "https://x.jp/12345678"}
	for _, s := range ok {
		if !ValidTracking(s) {
			t.Errorf("should be valid: %q", s)
		}
	}
	for _, s := range bad {
		if ValidTracking(s) {
			t.Errorf("should be invalid: %q", s)
		}
	}
	if got := NormalizeTracking(" １２３４ー５６７８　ー9012 "); got != "1234-5678-9012" {
		t.Errorf("normalize: %q", got)
	}
}

func TestTrackingLink(t *testing.T) {
	link, pre := TrackingLink(CarrierJapanPost, "1234-5678-9012")
	if !pre || !strings.Contains(link, "reqCodeNo1=123456789012") || !strings.HasPrefix(link, "https://") {
		t.Errorf("japanpost: %q %v", link, pre)
	}
	link, pre = TrackingLink(CarrierSagawa, "123456789012")
	if !pre || !strings.Contains(link, "okurijoNo=123456789012") {
		t.Errorf("sagawa: %q %v", link, pre)
	}
	link, pre = TrackingLink(CarrierYamato, "123456789012")
	if pre || link == "" || strings.Contains(link, "123456789012") {
		t.Errorf("yamato: %q %v", link, pre)
	}
	if link, _ := TrackingLink(CarrierOther, "123456789012"); link != "" {
		t.Errorf("other should have no link: %q", link)
	}
	for _, c := range Carriers {
		if !ValidCarrier(c) {
			t.Errorf("carrier %s", c)
		}
	}
	if ValidCarrier("fedex") {
		t.Error("fedex should be invalid")
	}
}

func states(steps []Step) string {
	var s []string
	for _, st := range steps {
		s = append(s, st.State)
	}
	return strings.Join(s, ",")
}

func TestTimeline(t *testing.T) {
	shipped := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	eta := ETA{MinDays: 2, MaxDays: 3, Known: true} // 真ん中 2.5 日
	at := func(h float64) time.Time { return shipped.Add(time.Duration(h * float64(time.Hour))) }

	if got := states(Timeline(nil, eta, false, shipped)); got != "upcoming,upcoming,upcoming,upcoming" {
		t.Errorf("not shipped: %s", got)
	}
	tl := Timeline(&shipped, eta, false, shipped)
	if got := states(tl); got != "done,current,upcoming,upcoming" {
		t.Errorf("just shipped: %s", got)
	}
	if tl[0].Label != "発送済み" || tl[3].Label != "お届け予定" || tl[3].At == nil {
		t.Errorf("labels/at: %+v", tl)
	}
	if got := states(Timeline(&shipped, eta, false, at(24))); got != "done,done,current,upcoming" {
		t.Errorf("day 1: %s", got)
	}
	// 目安の日を過ぎても、実際に受け取られるまで「お届け予定」は done にしない
	if got := states(Timeline(&shipped, eta, false, at(24*10))); got != "done,done,done,current" {
		t.Errorf("overdue: %s", got)
	}
	// 受け取り済みは、いつでも全部 done（実際の状態が優先）
	if got := states(Timeline(&shipped, eta, true, shipped)); got != "done,done,done,done" {
		t.Errorf("received: %s", got)
	}
}
