package wanted

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

func call(t *testing.T, hf http.HandlerFunc, method, uid, body string, path map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/test", strings.NewReader(body))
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

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func TestHandlerCreateAndErrors(t *testing.T) {
	e := newEnv()
	h := NewHandler(e.uc)
	ok := `{"categoryCode":"jacket","colorCodes":["black"],"budgetMax":5000,"note":"探しています"}`

	if status, body := call(t, h.Create, "POST", "", ok, nil); status != http.StatusUnauthorized || errCode(body) != "UNAUTHENTICATED" {
		t.Errorf("no login: %d %v", status, body)
	}
	status, body := call(t, h.Create, "POST", "author", ok, nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, body)
	}
	post := body["post"].(map[string]any)
	for _, k := range []string{"authorId", "author", "authorName"} {
		if _, found := post[k]; found {
			t.Errorf("post has %q (author must stay anonymous)", k)
		}
	}
	if status, body := call(t, h.Create, "POST", "author", `{"categoryCode":"jacket","note":"LINE交換しましょう"}`, nil); status != http.StatusUnprocessableEntity || errCode(body) != "WANTED_POST_REJECTED" {
		t.Errorf("contact: %d %v", status, body)
	}
	if status, body := call(t, h.Create, "POST", "author", `{"note":"x"}`, nil); status != http.StatusBadRequest || errCode(body) != "VALIDATION_ERROR" {
		t.Errorf("no category: %d %v", status, body)
	}
	for range 4 {
		call(t, h.Create, "POST", "author", ok, nil)
	}
	if status, body := call(t, h.Create, "POST", "author", ok, nil); status != http.StatusConflict || errCode(body) != "TOO_MANY_OPEN_POSTS" {
		t.Errorf("6th: %d %v", status, body)
	}
	if status, body := call(t, h.List, "GET", "", "", nil); status != http.StatusOK || len(body["items"].([]any)) != 5 {
		t.Errorf("list: %d %v", status, body)
	}
	id := post["id"].(string)
	if status, body := call(t, h.Close, "POST", "other", "", map[string]string{"postId": id}); status != http.StatusNotFound {
		t.Errorf("close by other: %d %v", status, body)
	}
}
