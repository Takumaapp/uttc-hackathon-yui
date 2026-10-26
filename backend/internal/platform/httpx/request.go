package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// maxJSONBodyBytes は JSON のリクエストの大きさの上限。プロフィールなど小さな入力しか受けないので 64KB で十分。
const maxJSONBodyBytes = 64 << 10

// ReadJSON はリクエストの JSON を dst に読む。形がおかしければ「項目名 → 理由」を返す（nil なら成功）。
// 返り値はそのまま WriteValidationError に渡せる。
//   - 空のボディは {} とみなす（PATCH で何も変えない、など）
//   - 知らない項目は "unknown_field"（項目名の書き間違いに早く気づけるように）
//   - 型が違う（"heightCm": "abc" など）は "invalid_type"
//   - JSON として読めない・大きすぎるときは "body" に理由を入れる
func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) FieldErrors {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBodyBytes))
	dec.DisallowUnknownFields()

	err := dec.Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		// {"a":1}{"b":2} のように 2 つ目が続いていたら、おかしな入力として断る
		if dec.Decode(&struct{}{}) != io.EOF {
			return FieldErrors{"body": "invalid_json"}
		}
		return nil
	}

	var typeErr *json.UnmarshalTypeError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &typeErr) && typeErr.Field != "":
		return FieldErrors{typeErr.Field: "invalid_type"}
	case errors.As(err, &tooLarge):
		return FieldErrors{"body": "too_large"}
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		// encoding/json はこのエラーに専用の型を持たないので、文字列から項目名を取り出す
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return FieldErrors{name: "unknown_field"}
	default:
		return FieldErrors{"body": "invalid_json"}
	}
}
