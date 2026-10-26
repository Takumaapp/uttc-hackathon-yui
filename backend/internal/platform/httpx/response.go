// Package httpx は HTTP まわりの共通の道具（JSON 応答・エラー形式・CORS・ログ）。
// 業務のことは知らない。
package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// WriteJSON は v を JSON にして返す。
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

// 全 API 共通のエラーの形（docs/api-design.md 0 章）:
// { "error": { "code": "VALIDATION_ERROR", "message": "...", "fields": { "price": "min_300" } } }
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// WriteError は共通の形でエラーを返す。
func WriteError(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	WriteJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message, Fields: fields}})
}

// WriteValidationError は 400 VALIDATION_ERROR を返す。fields は「項目名 → 理由」。
func WriteValidationError(w http.ResponseWriter, fields FieldErrors) {
	WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "入力内容を確認してください", fields)
}

// WriteInternalError は 500 を返す。エラーの中身は利用者に見せず、ログにだけ出す。
func WriteInternalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("internal error", "method", r.Method, "path", r.URL.Path, "err", err)
	WriteError(w, http.StatusInternalServerError, "INTERNAL", "サーバーでエラーが起きました", nil)
}
