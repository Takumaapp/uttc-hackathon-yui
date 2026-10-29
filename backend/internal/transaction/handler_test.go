package transaction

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

	if s, b := call(t, h.Purchase, "POST", "/", "", `{}`, item); s != http.StatusUnauthorized {
		t.Errorf("no login: %d %v", s, b)
	}
	if s, b := call(t, h.Purchase, "POST", "/", "seller", `{}`, item); s != http.StatusConflict || codeOf(b) != "CANNOT_BUY_OWN_ITEM" {
		t.Errorf("own: %d %v", s, b)
	}
	if s, b := call(t, h.Purchase, "POST", "/", "buyer", `{"paymentMethod":"card"}`, item); s != http.StatusBadRequest {
		t.Errorf("payment: %d %v", s, b)
	}
	if s, b := call(t, h.Purchase, "POST", "/", "stranger", `{}`, item); s != http.StatusForbidden || codeOf(b) != "USER_NOT_REGISTERED" {
		t.Errorf("not registered: %d %v", s, b)
	}
	s, b := call(t, h.Purchase, "POST", "/", "buyer", `{"paymentMethod":"mock"}`, item)
	if s != http.StatusCreated {
		t.Fatalf("purchase: %d %v", s, b)
	}
	txID := b["transaction"].(map[string]any)["id"].(string)
	if s, b := call(t, h.Purchase, "POST", "/", "other", `{}`, item); s != http.StatusConflict || codeOf(b) != "ITEM_NOT_AVAILABLE" {
		t.Errorf("sold: %d %v", s, b)
	}

	tx := map[string]string{"txId": txID}
	if s, _ := call(t, h.Get, "GET", "/", "other", "", tx); s != http.StatusNotFound {
		t.Errorf("other get: %d", s)
	}
	if s, b := call(t, h.Get, "GET", "/", "buyer", "", tx); s != http.StatusOK || b["reviews"] == nil {
		t.Errorf("get: %d %v", s, b)
	}
	if s, _ := call(t, h.Ship, "POST", "/", "buyer", "", tx); s != http.StatusForbidden {
		t.Errorf("buyer ship: %d", s)
	}
	if s, _ := call(t, h.Ship, "POST", "/", "seller", "", tx); s != http.StatusOK {
		t.Errorf("ship: %d", s)
	}
	if s, b := call(t, h.Ship, "POST", "/", "seller", "", tx); s != http.StatusConflict || codeOf(b) != "INVALID_TRANSACTION_STATE" {
		t.Errorf("double ship: %d %v", s, b)
	}
	if s, _ := call(t, h.Receive, "POST", "/", "buyer", `{"rating":"great"}`, tx); s != http.StatusBadRequest {
		t.Errorf("bad rating: %d", s)
	}
	if s, b := call(t, h.Receive, "POST", "/", "buyer", `{"rating":"good","comment":"ありがとう"}`, tx); s != http.StatusOK || b["review"] == nil {
		t.Errorf("receive: %d %v", s, b)
	}
	if s, b := call(t, h.SellerReview, "POST", "/", "seller", `{"rating":"bad"}`, tx); s != http.StatusOK ||
		b["transaction"].(map[string]any)["status"] != StatusCompleted {
		t.Errorf("seller review: %d %v", s, b)
	}

	if s, b := call(t, h.ListMine, "GET", "/?role=buyer&status=completed", "buyer", "", nil); s != http.StatusOK ||
		len(b["items"].([]any)) != 1 {
		t.Errorf("list: %d %v", s, b)
	}
	if s, _ := call(t, h.ListMine, "GET", "/", "buyer", "", nil); s != http.StatusBadRequest {
		t.Errorf("list without role: %d", s)
	}
	if s, _ := call(t, h.ListMine, "GET", "/?role=buyer&status=done", "buyer", "", nil); s != http.StatusBadRequest {
		t.Errorf("list bad status: %d", s)
	}
}
