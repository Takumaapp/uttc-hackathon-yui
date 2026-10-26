package item

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParseSearchParamsDefaults(t *testing.T) {
	p, errs := parseSearchParams(url.Values{})
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if p.Sort != SortNew || p.Limit != 20 || p.IncludeSold || p.Cursor != nil {
		t.Errorf("defaults: got %+v", p)
	}
}

func TestParseSearchParamsValidInput(t *testing.T) {
	q := url.Values{
		"q": {" ジャケット "}, "category": {"outerwear"}, "color": {"black"}, "size": {"M"},
		"height": {"170"}, "gender": {"mens"}, "conditionMin": {"3"},
		"priceMin": {"3000"}, "priceMax": {"6000"}, "includeSold": {"true"},
		"sort": {"price_asc"}, "limit": {"10"},
	}
	p, errs := parseSearchParams(q)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if *p.Keyword != "ジャケット" || *p.Height != 170 || *p.Gender != "mens" || *p.ConditionMin != 3 ||
		*p.PriceMin != 3000 || *p.PriceMax != 6000 || !p.IncludeSold || p.Sort != SortPriceAsc || p.Limit != 10 {
		t.Errorf("parsed: got %+v", p)
	}
}

func TestParseSearchParamsErrors(t *testing.T) {
	priceCursor := EncodeCursor(Cursor{Sort: SortPriceAsc, ID: uuid.New(), ListedAt: time.Now()})

	tests := []struct {
		name      string
		query     url.Values
		wantField string
		wantCode  string
	}{
		{"height not a number", url.Values{"height": {"abc"}}, "height", "not_integer"},
		{"height too small", url.Values{"height": {"99"}}, "height", "out_of_range"},
		{"unknown gender", url.Values{"gender": {"kids"}}, "gender", "invalid"},
		{"unknown material", url.Values{"material": {"silk"}}, "material", "invalid"},
		{"one unknown material among valid ones", url.Values{"material": {"leather,silk"}}, "material", "invalid"},
		{"material code is case-sensitive", url.Values{"material": {"Leather"}}, "material", "invalid"},
		{"condition out of range", url.Values{"conditionMin": {"7"}}, "conditionMin", "out_of_range"},
		{"price range reversed", url.Values{"priceMin": {"6000"}, "priceMax": {"3000"}}, "priceMin", "greater_than_price_max"},
		{"unknown sort", url.Values{"sort": {"random"}}, "sort", "invalid"},
		{"limit over max", url.Values{"limit": {"51"}}, "limit", "out_of_range"},
		{"includeSold not bool", url.Values{"includeSold": {"yes"}}, "includeSold", "invalid"},
		{"keyword too long", url.Values{"q": {strings.Repeat("あ", 101)}}, "q", "too_long"},
		{"keyword not UTF-8", url.Values{"q": {"\x83W\x83\x83"}}, "q", "invalid_encoding"}, // Shift_JIS の「ジャ」
		{"broken cursor", url.Values{"cursor": {"???"}}, "cursor", "invalid"},
		{"cursor from another sort", url.Values{"cursor": {priceCursor}}, "cursor", "sort_mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, errs := parseSearchParams(tt.query)
			if got := errs[tt.wantField]; got != tt.wantCode {
				t.Errorf("errs[%q] = %q, want %q (all: %v)", tt.wantField, got, tt.wantCode, errs)
			}
		})
	}
}

func TestParseSearchParamsReportsAllErrorsAtOnce(t *testing.T) {
	_, errs := parseSearchParams(url.Values{"height": {"abc"}, "gender": {"kids"}, "limit": {"0"}})
	if len(errs) != 3 {
		t.Errorf("want 3 field errors, got %v", errs)
	}
}

func TestParseSearchParamsMaterial(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  []string // nil = 素材で絞り込まない
	}{
		{"one", "leather", []string{"leather"}},
		{"several", "leather,suede", []string{"leather", "suede"}},
		{"spaces around codes", " leather , suede ", []string{"leather", "suede"}},
		{"duplicates are merged", "leather,suede,leather", []string{"leather", "suede"}},
		{"empty pieces are ignored", "leather,,suede,", []string{"leather", "suede"}},
		{"empty value means no filter", "", nil},
		{"only commas means no filter", " , ,", nil},
		{"all 13 codes", "cotton,wool,cashmere,linen,denim,leather,suede,nylon,polyester,fleece,corduroy,canvas,other", materialCodes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, errs := parseSearchParams(url.Values{"material": {tt.value}})
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if !slices.Equal(p.Materials, tt.want) || (tt.want == nil) != (p.Materials == nil) {
				t.Errorf("Materials = %#v, want %#v", p.Materials, tt.want)
			}
		})
	}
}
