package dm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

// call は uid でログインしているつもりでハンドラーを呼ぶ（本物では auth.RequireAuth が context に入れる）。
func call(t *testing.T, hf http.HandlerFunc, method, target, uid, body string, path map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range path {
		req.SetPathValue(k, v)
	}
	if uid != "" {
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UID: uid}))
	}
	rec := httptest.NewRecorder()
	hf(rec, req)
	if rec.Code == http.StatusNoContent {
		return rec.Code, nil
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response is not JSON: %q", rec.Body.String())
	}
	return rec.Code, got
}

func codeOf(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func TestHandlerStatusCodes(t *testing.T) {
	w := newWorld()
	h := NewHandler(w.uc)
	item := map[string]string{"itemId": w.itemID.String()}

	if s, b := call(t, h.Start, "POST", "/", "", `{"firstMessage":"a"}`, item); s != http.StatusUnauthorized {
		t.Errorf("no login: %d %v", s, b)
	}
	if s, b := call(t, h.Start, "POST", "/", "seller", `{"firstMessage":"a"}`, item); s != http.StatusForbidden || codeOf(b) != "SELLER_CANNOT_START_DM" {
		t.Errorf("seller: %d %v", s, b)
	}
	if s, b := call(t, h.Start, "POST", "/", "stranger", `{"firstMessage":"a"}`, item); s != http.StatusForbidden || codeOf(b) != "USER_NOT_REGISTERED" {
		t.Errorf("not registered: %d %v", s, b)
	}
	if s, b := call(t, h.Start, "POST", "/", "buyer", `{"firstMessage":"  "}`, item); s != http.StatusBadRequest {
		t.Errorf("blank: %d %v", s, b)
	}
	if s, b := call(t, h.Start, "POST", "/", "buyer", `{"message":"a"}`, item); s != http.StatusBadRequest {
		t.Errorf("unknown field: %d %v", s, b)
	}
	if s, _ := call(t, h.Start, "POST", "/", "buyer", `{"firstMessage":"a"}`, map[string]string{"itemId": "nope"}); s != http.StatusNotFound {
		t.Errorf("bad item: %d", s)
	}
	s, b := call(t, h.Start, "POST", "/", "buyer", `{"firstMessage":"肩幅を教えてください"}`, item)
	if s != http.StatusCreated || b["message"] == nil {
		t.Fatalf("start: %d %v", s, b)
	}
	threadID := b["thread"].(map[string]any)["id"].(string)
	if s, b := call(t, h.Start, "POST", "/", "buyer", `{"firstMessage":"もう一度"}`, item); s != http.StatusOK ||
		b["thread"].(map[string]any)["id"] != threadID {
		t.Errorf("start again: %d %v", s, b)
	}

	th := map[string]string{"threadId": threadID}
	if s, _ := call(t, h.Get, "GET", "/", "other", "", th); s != http.StatusNotFound {
		t.Errorf("other get: %d", s)
	}
	if s, b := call(t, h.Get, "GET", "/", "seller", "", th); s != http.StatusOK ||
		b["thread"].(map[string]any)["unreadCount"].(float64) != 2 {
		t.Errorf("seller get: %d %v", s, b)
	}
	if s, _ := call(t, h.Send, "POST", "/", "other", `{"body":"x"}`, th); s != http.StatusNotFound {
		t.Errorf("other send: %d", s)
	}
	if s, _ := call(t, h.Send, "POST", "/", "seller", `{"body":""}`, th); s != http.StatusBadRequest {
		t.Errorf("empty send: %d", s)
	}
	if s, b := call(t, h.Send, "POST", "/", "seller", `{"body":"46cmです"}`, th); s != http.StatusCreated ||
		b["message"].(map[string]any)["body"] != "46cmです" {
		t.Errorf("send: %d %v", s, b)
	}
	if s, b := call(t, h.Messages, "GET", "/?limit=2", "buyer", "", th); s != http.StatusOK ||
		len(b["items"].([]any)) != 2 || b["nextCursor"] == nil {
		t.Errorf("messages: %d %v", s, b)
	}
	if s, _ := call(t, h.Messages, "GET", "/?before=x", "buyer", "", th); s != http.StatusBadRequest {
		t.Errorf("bad before: %d", s)
	}
	if s, _ := call(t, h.Messages, "GET", "/?limit=1000", "buyer", "", th); s != http.StatusBadRequest {
		t.Errorf("bad limit: %d", s)
	}
	if s, _ := call(t, h.Messages, "GET", "/", "other", "", th); s != http.StatusNotFound {
		t.Errorf("other messages: %d", s)
	}
	if s, _ := call(t, h.MarkRead, "POST", "/", "seller", "", th); s != http.StatusNoContent {
		t.Errorf("read: %d", s)
	}
	if s, _ := call(t, h.MarkRead, "POST", "/", "other", "", th); s != http.StatusNotFound {
		t.Errorf("other read: %d", s)
	}
	if s, b := call(t, h.ListMine, "GET", "/", "seller", "", nil); s != http.StatusOK || len(b["items"].([]any)) != 1 {
		t.Errorf("list: %d %v", s, b)
	}
	if s, _ := call(t, h.ListMine, "GET", "/?itemId=x", "seller", "", nil); s != http.StatusBadRequest {
		t.Errorf("list bad itemId: %d", s)
	}
}
