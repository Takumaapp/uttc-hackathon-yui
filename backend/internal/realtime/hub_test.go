package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

// ---- 偽物の部品 ----

type fakeCounter struct {
	mu     sync.Mutex
	counts map[uuid.UUID]int
}

func (f *fakeCounter) set(id uuid.UUID, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts[id] = n
}

func (f *fakeCounter) CountSeekersForItems(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[uuid.UUID]int{}
	for _, id := range ids {
		out[id] = f.counts[id]
	}
	return out, nil
}

type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, token string) (auth.Identity, error) {
	if uid, ok := strings.CutPrefix(token, "good-"); ok {
		return auth.Identity{UID: uid}, nil
	}
	return auth.Identity{}, auth.ErrInvalidToken
}

type env struct {
	hub     *Hub
	counter *fakeCounter
	srv     *httptest.Server
	seller  map[string][]uuid.UUID // uid → 出品中の商品
}

func newEnv(t *testing.T, cfg Config) *env {
	t.Helper()
	e := &env{counter: &fakeCounter{counts: map[uuid.UUID]int{}}, seller: map[string][]uuid.UUID{}}
	if cfg.Debounce == 0 {
		cfg.Debounce = 10 * time.Millisecond
	}
	cfg.AllowedOrigins = []string{"http://localhost:5173"}
	e.hub = NewHub(cfg, e.counter, func(_ context.Context, uid string) ([]uuid.UUID, error) { return e.seller[uid], nil })
	e.srv = httptest.NewServer(NewHandler(e.hub, fakeVerifier{}))
	t.Cleanup(func() { e.srv.Close(); e.hub.Close() })
	return e
}

func (e *env) dial(t *testing.T, token string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(e.srv.URL, "http"), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	send(t, c, map[string]string{"type": "auth", "token": token})
	if m := recv(t, c, time.Second); m["type"] != "ready" {
		t.Fatalf("want ready, got %v", m)
	}
	return c
}

func send(t *testing.T, c *websocket.Conn, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if err := c.Write(context.Background(), websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
}

func recv(t *testing.T, c *websocket.Conn, wait time.Duration) map[string]any {
	t.Helper()
	m, err := tryRecv(c, wait)
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	return m
}

func tryRecv(c *websocket.Conn, wait time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	_ = json.Unmarshal(data, &m)
	return m, nil
}

// expectNothing は、しばらく何も届かないことを確かめる（読むのをやめるので、そのあとの接続は使わない）。
func expectNothing(t *testing.T, c *websocket.Conn) {
	t.Helper()
	if m, err := tryRecv(c, 150*time.Millisecond); err == nil {
		t.Fatalf("unexpected message: %v", m)
	}
}

func subscribe(t *testing.T, c *websocket.Conn, topic string) {
	t.Helper()
	send(t, c, map[string]string{"type": "subscribe", "topic": topic})
}

// ---- テスト ----

func TestSubscribeFanOutOnlyToSubscribers(t *testing.T) {
	e := newEnv(t, Config{})
	a, b := uuid.New(), uuid.New()
	e.counter.set(a, 2)
	c1, c2, c3 := e.dial(t, ""), e.dial(t, "good-u2"), e.dial(t, "")

	subscribe(t, c1, "item:"+a.String())
	subscribe(t, c2, "items:"+a.String()+","+b.String())
	subscribe(t, c3, "item:"+b.String())

	// subscribe の直後に、いまの言葉（2 人 → 少数）がその接続にだけ届く
	for _, c := range []*websocket.Conn{c1, c2} {
		m := recv(t, c, time.Second)
		if m["type"] != "demand" || m["itemId"] != a.String() || m["peopleLabel"] != "少数" {
			t.Fatalf("snapshot: %v", m)
		}
	}
	if m := recv(t, c1, time.Second); m["type"] != "subscribed" {
		t.Fatalf("want subscribed: %v", m)
	}

	// 8 人になったら、a の購読者（c1・c2）にだけ「8人」が届く。c3（b だけ）には届かない
	e.counter.set(a, 8)
	e.hub.Flush(context.Background())
	for _, c := range []*websocket.Conn{c1, c2} {
		m := recv(t, c, time.Second)
		for m["type"] != "demand" || m["itemId"] != a.String() { // c2 は b の snapshot などが先に来ることがある
			m = recv(t, c, time.Second)
		}
		if m["itemId"] != a.String() || m["peopleLabel"] != "8人" {
			t.Fatalf("update: %v", m)
		}
		if _, has := m["peopleCount"]; has {
			t.Fatal("peopleCount must never be sent (k = 3)")
		}
	}
	for { // c3 は b の snapshot と subscribed 以外は何も来ない
		m, err := tryRecv(c3, 150*time.Millisecond)
		if err != nil {
			break
		}
		if m["itemId"] == a.String() {
			t.Fatalf("c3 must not receive item a: %v", m)
		}
	}
}

func TestUnsubscribeStopsUpdatesAndZeroIsNull(t *testing.T) {
	e := newEnv(t, Config{})
	a := uuid.New()
	e.counter.set(a, 5)
	c := e.dial(t, "")
	subscribe(t, c, "item:"+a.String())
	recv(t, c, time.Second) // demand（5人）
	recv(t, c, time.Second) // subscribed

	e.counter.set(a, 0)
	e.hub.Flush(context.Background())
	if m := recv(t, c, time.Second); m["itemId"] != a.String() || m["peopleLabel"] != nil {
		t.Fatalf("0 people must be null: %v", m)
	}

	send(t, c, map[string]string{"type": "unsubscribe", "topic": "item:" + a.String()})
	recv(t, c, time.Second) // unsubscribed
	e.counter.set(a, 9)
	e.hub.Flush(context.Background())
	expectNothing(t, c)
}

func TestDebounceCoalescesNotifications(t *testing.T) {
	e := newEnv(t, Config{Debounce: 100 * time.Millisecond})
	a := uuid.New()
	c := e.dial(t, "")
	subscribe(t, c, "item:"+a.String())
	recv(t, c, time.Second)
	recv(t, c, time.Second)

	e.counter.set(a, 3)
	for i := 0; i < 20; i++ {
		e.hub.Notify()
	}
	m := recv(t, c, time.Second)
	if m["peopleLabel"] != "3人" {
		t.Fatalf("want 3人: %v", m)
	}
	expectNothing(t, c) // 20 回の通知が 1 通にまとまる
}

func TestSellerTopicTotalsAndGuestRejected(t *testing.T) {
	e := newEnv(t, Config{})
	a, b := uuid.New(), uuid.New()
	e.seller["seller1"] = []uuid.UUID{a, b}
	e.counter.set(a, 2)
	e.counter.set(b, 1)

	guest := e.dial(t, "")
	subscribe(t, guest, "seller:me")
	if m := recv(t, guest, time.Second); m["type"] != "error" || m["code"] != "UNAUTHENTICATED" {
		t.Fatalf("guest must be rejected from seller:me: %v", m)
	}

	c := e.dial(t, "good-seller1")
	subscribe(t, c, "seller:me")
	m := recv(t, c, time.Second)
	s := m["seekers"].(map[string]any)
	if m["type"] != "seller" || s["count"] != float64(3) || s["label"] != "3人" { // 2 + 1 = 3 人（3 人以上なので count が入る）
		t.Fatalf("totals: %v", m)
	}
	recv(t, c, time.Second) // subscribed

	e.counter.set(a, 10)
	e.hub.Flush(context.Background())
	m = recv(t, c, time.Second)
	s = m["seekers"].(map[string]any)
	if s["count"] != float64(11) || s["label"] != "11人" || len(m["items"].([]any)) != 2 {
		t.Fatalf("updated totals: %v", m)
	}
	e.hub.Flush(context.Background()) // 変わっていなければ送らない
	expectNothing(t, c)
}

func TestSubscribeLimitsAndBadTopics(t *testing.T) {
	e := newEnv(t, Config{})
	c := e.dial(t, "")
	var ids []string
	for i := 0; i < MaxItemsPerSubscribe+1; i++ {
		ids = append(ids, uuid.NewString())
	}
	for topic, code := range map[string]string{
		"items:" + strings.Join(ids, ","): "TOO_MANY",
		"item:not-a-uuid":                 "BAD_TOPIC",
		"rankings2":                       "BAD_TOPIC",
	} {
		subscribe(t, c, topic)
		if m := recv(t, c, time.Second); m["type"] != "error" || m["code"] != code {
			t.Fatalf("%s: %v", topic, m)
		}
	}
	// 1 つの接続の合計の上限（100）
	for i := 0; i < MaxItemsPerClient/MaxItemsPerSubscribe; i++ {
		subscribe(t, c, "items:"+uuidList(MaxItemsPerSubscribe))
		for m := recv(t, c, time.Second); m["type"] != "subscribed"; m = recv(t, c, time.Second) {
		}
	}
	subscribe(t, c, "item:"+uuid.NewString())
	if m := recv(t, c, time.Second); m["code"] != "TOO_MANY" {
		t.Fatalf("per-client cap: %v", m)
	}
}

func uuidList(n int) string {
	s := make([]string, n)
	for i := range s {
		s[i] = uuid.NewString()
	}
	return strings.Join(s, ",")
}

func TestConnectionCap(t *testing.T) {
	e := newEnv(t, Config{MaxConns: 1})
	e.dial(t, "")
	_, resp, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(e.srv.URL, "http"), nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second connection must get 503, got %v %v", resp, err)
	}
}

func TestAuthRejection(t *testing.T) {
	e := newEnv(t, Config{})
	url := "ws" + strings.TrimPrefix(e.srv.URL, "http")

	// 正しくないトークン → エラーを送って 4401 で閉じる
	c, _, err := websocket.Dial(context.Background(), url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	send(t, c, map[string]string{"type": "auth", "token": "bad"})
	if m := recv(t, c, time.Second); m["code"] != "UNAUTHENTICATED" {
		t.Fatalf("want UNAUTHENTICATED: %v", m)
	}
	if _, err := tryRecv(c, time.Second); websocket.CloseStatus(err) != closeUnauthenticated {
		t.Fatalf("want close 4401, got %v", err)
	}

	// 最初のメッセージが auth でない → 閉じる
	c2, _, err := websocket.Dial(context.Background(), url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.CloseNow()
	send(t, c2, map[string]string{"type": "subscribe", "topic": "item:" + uuid.NewString()})
	recv(t, c2, time.Second) // AUTH_REQUIRED
	if _, err := tryRecv(c2, time.Second); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("want policy violation, got %v", err)
	}

	// 許可していないオリジン → つながらない（403）
	_, resp, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin must get 403, got %v %v", resp, err)
	}
}

func TestAuthTimeout(t *testing.T) {
	e := newEnv(t, Config{AuthTimeout: 100 * time.Millisecond})
	c, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(e.srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	if _, err := tryRecv(c, time.Second); err == nil {
		t.Fatal("want the server to close a connection that never authenticates")
	}
}

func TestIdleTimeoutClosesAndPingKeepsAlive(t *testing.T) {
	e := newEnv(t, Config{IdleTimeout: 300 * time.Millisecond})

	// ping を送り続ける接続は切れない
	alive := e.dial(t, "")
	// 何も送らない接続は 4408 で切れる
	idle := e.dial(t, "")

	deadline := time.Now().Add(900 * time.Millisecond)
	for time.Now().Before(deadline) {
		send(t, alive, map[string]string{"type": "ping"})
		if m := recv(t, alive, time.Second); m["type"] != "pong" {
			t.Fatalf("want pong: %v", m)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := tryRecv(idle, time.Second); websocket.CloseStatus(err) != closeIdle {
		t.Fatalf("idle connection must close with 4408, got %v", err)
	}
	waitFor(t, func() bool { return e.hub.ConnCount() == 1 })
}

func TestMaxLifetimeClosesGracefully(t *testing.T) {
	e := newEnv(t, Config{MaxLifetime: 200 * time.Millisecond})
	c := e.dial(t, "")
	if _, err := tryRecv(c, time.Second); websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("want going-away close so the client reconnects, got %v", err)
	}
}

func TestDisconnectRemovesSubscriptions(t *testing.T) {
	e := newEnv(t, Config{})
	a := uuid.New()
	c := e.dial(t, "")
	subscribe(t, c, "item:"+a.String())
	recv(t, c, time.Second)
	recv(t, c, time.Second)
	c.Close(websocket.StatusNormalClosure, "")
	waitFor(t, func() bool { return e.hub.ConnCount() == 0 })
	e.hub.Flush(context.Background())
	e.hub.mu.Lock()
	defer e.hub.mu.Unlock()
	if len(e.hub.labels) != 0 {
		t.Fatalf("labels must be forgotten when nobody watches: %v", e.hub.labels)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
