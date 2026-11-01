package notification

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

type world struct {
	repo  *fakeRepository
	users fakeUsers
	uc    *Usecase
}

func newWorld() *world {
	w := &world{repo: newFakeRepository(), users: fakeUsers{"alice": uuid.New(), "bob": uuid.New()}}
	w.uc = NewUsecase(w.repo, w.users)
	return w
}

func strp(s string) *string { return &s }

func TestListPagesNewestFirstAndOnlyMine(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	alice, bob := w.users["alice"], w.users["bob"]
	var mine []Record
	for range 3 {
		mine = append(mine, w.repo.add(alice, Record{Type: TypeItemComment, Title: "t", Body: "b",
			ItemID: "item-1", ItemTitle: "黒いジャケット", ActorName: "はなこ"}))
	}
	w.repo.add(bob, Record{Type: TypeDMMessage, Title: "bob only", Body: "secret"})

	page1, err := w.uc.List(ctx, "alice", ListParams{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Items) != 2 || page1.Items[0].ID != mine[2].ID || page1.NextCursor == nil {
		t.Fatalf("page1 = %+v", page1)
	}
	if it := page1.Items[0]; it.Item == nil || it.Item.Title != "黒いジャケット" || it.ActorName != "はなこ" || it.Read || string(it.Payload) != "{}" {
		t.Errorf("view = %+v", it)
	}
	c, err := DecodeCursor(*page1.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	page2, err := w.uc.List(ctx, "alice", ListParams{Limit: 2, Cursor: &c})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Items) != 1 || page2.Items[0].ID != mine[0].ID || page2.NextCursor != nil {
		t.Fatalf("page2 = %+v", page2)
	}
	if _, err := w.uc.List(ctx, "stranger", ListParams{Limit: 2}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
}

func TestTransactionEvent(t *testing.T) {
	cases := map[string]string{
		"tx:abc:purchased": "purchased", "tx:abc:completed": "completed", "tx:abc:other": "", "dm:abc:never": "",
	}
	for key, want := range cases {
		got := view(Record{Type: TypeTransaction, DedupeKey: strp(key)}).Event
		if got != want {
			t.Errorf("%s: got %q want %q", key, got, want)
		}
	}
	if ev := view(Record{Type: TypeDMMessage, DedupeKey: strp("tx:a:purchased")}).Event; ev != "" {
		t.Errorf("non-transaction event = %q", ev)
	}
}

func TestMarkReadOnlyOwnNotifications(t *testing.T) {
	w := newWorld()
	ctx := t.Context()
	alice, bob := w.users["alice"], w.users["bob"]
	a1 := w.repo.add(alice, Record{Type: TypeItemComment})
	w.repo.add(alice, Record{Type: TypeCommentReply})
	b1 := w.repo.add(bob, Record{Type: TypeDMMessage})

	// bob の ID を混ぜても、alice が既読にできるのは自分の分だけ
	left, err := w.uc.MarkRead(ctx, "alice", ReadInput{IDs: []string{a1.ID.String(), b1.ID.String()}})
	if err != nil || left != 1 {
		t.Fatalf("mark ids: left=%d err=%v", left, err)
	}
	if n, _ := w.uc.UnreadCount(ctx, "bob"); n != 1 {
		t.Errorf("bob's notification was marked by alice: unread=%d", n)
	}
	if left, err := w.uc.MarkRead(ctx, "alice", ReadInput{All: true}); err != nil || left != 0 {
		t.Errorf("mark all: left=%d err=%v", left, err)
	}
	if n, _ := w.uc.UnreadCount(ctx, "bob"); n != 1 {
		t.Errorf("mark all touched bob: unread=%d", n)
	}

	bad := []ReadInput{{}, {All: true, IDs: []string{a1.ID.String()}}, {IDs: []string{"nope"}}, {IDs: make([]string, maxReadIDs+1)}}
	for _, in := range bad {
		var verr *ValidationError
		if _, err := w.uc.MarkRead(ctx, "alice", in); !errors.As(err, &verr) {
			t.Errorf("%+v: want validation error, got %v", in, err)
		}
	}
}

// call は uid でログインしているつもりでハンドラーを呼ぶ（本物では auth.RequireAuth が context に入れる）。
func call(t *testing.T, hf http.HandlerFunc, method, target, uid, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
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

func TestHandlerStatusCodes(t *testing.T) {
	w := newWorld()
	h := NewHandler(w.uc)
	w.repo.add(w.users["alice"], Record{Type: TypeItemComment, Title: "t"})

	if s, _ := call(t, h.List, "GET", "/api/notifications", "", ""); s != http.StatusUnauthorized {
		t.Errorf("no login: %d", s)
	}
	if s, b := call(t, h.List, "GET", "/api/notifications?limit=10", "alice", ""); s != http.StatusOK || len(b["items"].([]any)) != 1 {
		t.Errorf("list: %d %v", s, b)
	}
	if s, _ := call(t, h.List, "GET", "/api/notifications?cursor=xxx", "alice", ""); s != http.StatusBadRequest {
		t.Errorf("bad cursor: %d", s)
	}
	if s, _ := call(t, h.List, "GET", "/api/notifications?limit=500", "alice", ""); s != http.StatusBadRequest {
		t.Errorf("bad limit: %d", s)
	}
	if s, b := call(t, h.UnreadCount, "GET", "/", "alice", ""); s != http.StatusOK || b["count"] != float64(1) {
		t.Errorf("count: %d %v", s, b)
	}
	if s, _ := call(t, h.UnreadCount, "GET", "/", "stranger", ""); s != http.StatusForbidden {
		t.Errorf("unregistered: %d", s)
	}
	if s, _ := call(t, h.MarkRead, "POST", "/", "alice", `{}`); s != http.StatusBadRequest {
		t.Errorf("empty read: %d", s)
	}
	if s, b := call(t, h.MarkRead, "POST", "/", "alice", `{"all":true}`); s != http.StatusOK || b["unreadCount"] != float64(0) {
		t.Errorf("read all: %d %v", s, b)
	}
}
