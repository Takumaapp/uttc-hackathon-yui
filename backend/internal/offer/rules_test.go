package offer

import (
	"testing"
	"time"
)

func TestMinOfferPrice(t *testing.T) {
	cases := []struct {
		listing, min int
		ok           bool
	}{
		{1000, 500, true},
		{1001, 501, true}, // 半額は切り上げ
		{500, 300, true},  // 半額 250 円は取引の下限 300 円を割るので 300 円
		{301, 300, true},
		{300, 300, false}, // 300 円の商品には、300 円未満の提案しかできないので交渉できない
		{9999999, 5000000, true},
	}
	for _, c := range cases {
		min, ok := MinOfferPrice(c.listing)
		if min != c.min || ok != c.ok {
			t.Errorf("MinOfferPrice(%d) = %d, %v; want %d, %v", c.listing, min, ok, c.min, c.ok)
		}
	}
}

func TestEffectiveStatus(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Second), now.Add(time.Hour)
	cases := []struct {
		status string
		exp    *time.Time
		want   string
	}{
		{StatusApproved, &future, StatusApproved},
		{StatusApproved, &past, StatusExpired},
		{StatusApproved, &now, StatusExpired}, // ちょうどの時刻は期限切れ（購入の SQL の expires_at > now() と同じ）
		{StatusPending, nil, StatusPending},
		{StatusDeclined, &past, StatusDeclined},
		{StatusPurchased, &past, StatusPurchased},
	}
	for _, c := range cases {
		if got := EffectiveStatus(c.status, c.exp, now); got != c.want {
			t.Errorf("EffectiveStatus(%s) = %s; want %s", c.status, got, c.want)
		}
	}
}

func TestYen(t *testing.T) {
	for in, want := range map[int]string{300: "300", 4800: "4,800", 1234567: "1,234,567"} {
		if got := yen(in); got != want {
			t.Errorf("yen(%d) = %s; want %s", in, got, want)
		}
	}
}
