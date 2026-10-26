package httpx

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FieldErrors は入力チェックで見つかった問題（項目名 → 理由）。
// 400 VALIDATION_ERROR の "fields" にそのまま入る。
type FieldErrors map[string]string

// QueryString は ?name=... を読む。空なら nil（＝条件なし）。
// UTF-8 として壊れた文字列は DB に渡せないので、errs に理由を書いて nil を返す。
func QueryString(q url.Values, name string, errs FieldErrors) *string {
	v := strings.TrimSpace(q.Get(name))
	if v == "" {
		return nil
	}
	if !utf8.ValidString(v) {
		errs[name] = "invalid_encoding"
		return nil
	}
	return &v
}

// QueryInt は ?name=123 を整数として読む。なければ nil。
// 数字でない・min〜max の外なら errs に理由を書き、nil を返す。
func QueryInt(q url.Values, name string, min, max int, errs FieldErrors) *int {
	s := QueryString(q, name, errs)
	if s == nil {
		return nil
	}
	n, err := strconv.Atoi(*s)
	if err != nil {
		errs[name] = "not_integer"
		return nil
	}
	if n < min || n > max {
		errs[name] = "out_of_range"
		return nil
	}
	return &n
}

// QueryEnum は ?name=... が決められた選択肢のどれかであることを確かめる。
func QueryEnum(q url.Values, name string, allowed []string, errs FieldErrors) *string {
	s := QueryString(q, name, errs)
	if s == nil {
		return nil
	}
	if !slices.Contains(allowed, *s) {
		errs[name] = "invalid"
		return nil
	}
	return s
}

// QueryEnumList は ?name=a,b,c のようなカンマ区切りの複数選択を読む。
// 1 つずつ前後の空白を取り、空のもの（"a,,b" や末尾のカンマ）は無視し、同じものは 1 つにまとめる。
// 何も残らなければ nil（＝条件なし）。選択肢にないものが 1 つでもあれば errs に "invalid" を書き、nil を返す。
func QueryEnumList(q url.Values, name string, allowed []string, errs FieldErrors) []string {
	s := QueryString(q, name, errs)
	if s == nil {
		return nil
	}
	var out []string
	for _, part := range strings.Split(*s, ",") {
		v := strings.TrimSpace(part)
		if v == "" {
			continue
		}
		if !slices.Contains(allowed, v) {
			errs[name] = "invalid"
			return nil
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
