package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

// 画面 → サーバーのメッセージ（api-design.md 5 章）。
type inMsg struct {
	Type  string `json:"type"`
	Token string `json:"token,omitempty"`
	Topic string `json:"topic,omitempty"`
}

// WebSocket の閉じるコード（アプリ用は 4000 番台）。
const (
	closeUnauthenticated websocket.StatusCode = 4401 // トークンが正しくない（つなぎ直しても同じなので画面は再接続しない）
	closeIdle            websocket.StatusCode = 4408 // 何も送ってこなかったので閉じた（画面は、次に操作があるまでつなぎ直さない）
)

// client は 1 本の接続。items・sellerIDs・lastSeller は Hub の mu で守る。
type client struct {
	uid string // 未ログイン（ゲストのトークンなし）なら ""

	items      map[uuid.UUID]struct{}
	sellerIDs  []uuid.UUID
	lastSeller []byte

	out    chan []byte
	cancel context.CancelFunc
}

// send は送る列に入れる。詰まっている（読むのが遅い）接続は切る（Hub の mu を持ったまま呼ぶので、待たない）。
func (c *client) send(b []byte) {
	select {
	case c.out <- b:
	default:
		c.cancel()
	}
}

// Handler は GET /api/ws。
type Handler struct {
	hub      *Hub
	verifier auth.Verifier
	cfg      Config
}

func NewHandler(hub *Hub, verifier auth.Verifier) *Handler {
	return &Handler{hub: hub, verifier: verifier, cfg: hub.cfg}
}

// originAllowed はブラウザからのつなぎ（Origin あり）を CORS と同じ許可リストで確かめる。
// Origin のない（ブラウザ以外の）つなぎは通す。Cookie を使わず、中身はトークンで守っているため。
func (h *Handler) originAllowed(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || slices.Contains(h.cfg.AllowedOrigins, o)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.originAllowed(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &client{items: map[uuid.UUID]struct{}{}, out: make(chan []byte, 64), cancel: cancel}
	if err := h.hub.register(c); err != nil {
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	defer h.hub.unregister(c)

	// Origin は上で自分で確かめたので、ライブラリ側の確認は切る
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return // Accept が応答を書いている
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 10)

	if !h.authenticate(ctx, conn, c) {
		return
	}

	// 1 接続の最長：Cloud Run のリクエストのタイムアウトで乱暴に切られる前に、こちらからきれいに閉じる（画面がつなぎ直す）
	life := time.AfterFunc(h.cfg.MaxLifetime, func() { _ = conn.Close(websocket.StatusGoingAway, "reconnect") })
	defer life.Stop()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); h.writeLoop(ctx, conn, c) }()
	go func() { defer wg.Done(); h.pingLoop(ctx, conn) }()
	h.readLoop(ctx, conn, c)
	cancel()
	wg.Wait()
}

// authenticate は最初のメッセージ {type:"auth", token?} を待つ。token なし = ゲスト（item 系の購読だけできる）。
// token があって正しくなければ 4401 で閉じる。
func (h *Handler) authenticate(ctx context.Context, conn *websocket.Conn, c *client) bool {
	rctx, cancel := context.WithTimeout(ctx, h.cfg.AuthTimeout)
	defer cancel()
	_, data, err := conn.Read(rctx)
	if err != nil {
		_ = conn.Close(websocket.StatusPolicyViolation, "auth required")
		return false
	}
	var m inMsg
	if json.Unmarshal(data, &m) != nil || m.Type != "auth" {
		writeErr(ctx, conn, "AUTH_REQUIRED", "")
		_ = conn.Close(websocket.StatusPolicyViolation, "auth required")
		return false
	}
	if m.Token != "" {
		id, err := h.verifier.Verify(ctx, m.Token)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidToken) {
				slog.Info("realtime: invalid id token", "err", err)
				writeErr(ctx, conn, "UNAUTHENTICATED", "")
				_ = conn.Close(closeUnauthenticated, "unauthenticated")
			} else {
				_ = conn.Close(websocket.StatusInternalError, "try again")
			}
			return false
		}
		c.uid = id.UID
	}
	b, _ := json.Marshal(map[string]any{"type": "ready", "authenticated": c.uid != ""})
	return conn.Write(ctx, websocket.MessageText, b) == nil
}

func writeErr(ctx context.Context, conn *websocket.Conn, code, topic string) {
	wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	m := map[string]string{"type": "error", "code": code}
	if topic != "" {
		m["topic"] = topic
	}
	b, _ := json.Marshal(m)
	_ = conn.Write(wctx, websocket.MessageText, b)
}

func (h *Handler) writeLoop(ctx context.Context, conn *websocket.Conn, c *client) {
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-c.out:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

// pingLoop はサーバーからの heartbeat（WebSocket の ping）。切れた相手に気づき、途中の機器に切られないようにする。
func (h *Handler) pingLoop(ctx context.Context, conn *websocket.Conn) {
	t := time.NewTicker(h.cfg.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			pctx, cancel := context.WithTimeout(ctx, h.cfg.PingInterval)
			err := conn.Ping(pctx)
			cancel()
			if err != nil {
				conn.CloseNow()
				return
			}
		}
	}
}

// readLoop は画面からのメッセージを処理する。IdleTimeout の間 1 通（subscribe・ping など）も来なければ 4408 で閉じる（費用の見張り）。
func (h *Handler) readLoop(ctx context.Context, conn *websocket.Conn, c *client) {
	idle := time.AfterFunc(h.cfg.IdleTimeout, func() { _ = conn.Close(closeIdle, "idle") })
	defer idle.Stop()
	var recent []time.Time // 荒らし避け：10 秒に 40 通を超えたら切る
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		idle.Reset(h.cfg.IdleTimeout)
		now := time.Now()
		recent = append(slices.DeleteFunc(recent, func(t time.Time) bool { return now.Sub(t) > 10*time.Second }), now)
		if len(recent) > 40 {
			_ = conn.Close(websocket.StatusPolicyViolation, "too many messages")
			return
		}
		var m inMsg
		if err := json.Unmarshal(data, &m); err != nil {
			c.send(errMsg("BAD_MESSAGE", ""))
			continue
		}
		h.handle(ctx, c, m)
	}
}

func errMsg(code, topic string) []byte {
	m := map[string]string{"type": "error", "code": code}
	if topic != "" {
		m["topic"] = topic
	}
	b, _ := json.Marshal(m)
	return b
}

func topicMsg(typ, topic string) []byte {
	b, _ := json.Marshal(map[string]string{"type": typ, "topic": topic})
	return b
}

func (h *Handler) handle(ctx context.Context, c *client, m inMsg) {
	switch m.Type {
	case "ping":
		c.send([]byte(`{"type":"pong"}`))
	case "auth": // 認証は最初の 1 回だけ
		c.send(errMsg("BAD_MESSAGE", ""))
	case "subscribe", "unsubscribe":
		h.topic(ctx, c, m)
	default:
		c.send(errMsg("BAD_MESSAGE", ""))
	}
}

func (h *Handler) topic(ctx context.Context, c *client, m inMsg) {
	sub := m.Type == "subscribe"
	kind, arg, _ := strings.Cut(m.Topic, ":")
	dbctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var err error
	switch {
	case m.Topic == "seller:me":
		if c.uid == "" {
			c.send(errMsg("UNAUTHENTICATED", m.Topic))
			return
		}
		if sub {
			err = h.hub.subscribeSeller(dbctx, c)
		} else {
			h.hub.unsubscribeSeller(c)
		}
	case kind == "item" || kind == "items":
		ids, perr := parseItemIDs(arg)
		if perr != nil || (kind == "item" && len(ids) != 1) {
			code := "BAD_TOPIC"
			if errors.Is(perr, errTooMany) {
				code = "TOO_MANY"
			}
			c.send(errMsg(code, m.Topic))
			return
		}
		if sub {
			err = h.hub.subscribeItems(dbctx, c, ids)
		} else {
			h.hub.unsubscribeItems(c, ids)
		}
	default:
		c.send(errMsg("BAD_TOPIC", m.Topic))
		return
	}
	switch {
	case errors.Is(err, errTooMany):
		c.send(errMsg("TOO_MANY", m.Topic))
	case err != nil:
		slog.Warn("realtime subscribe failed", "topic", m.Topic, "err", err)
		c.send(errMsg("INTERNAL", m.Topic))
	default:
		typ := "subscribed"
		if !sub {
			typ = "unsubscribed"
		}
		c.send(topicMsg(typ, m.Topic))
	}
}
