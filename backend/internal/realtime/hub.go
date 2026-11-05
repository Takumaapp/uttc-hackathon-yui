// Package realtime は WebSocket で「探している人」の数をリアルタイムに届ける（api-design.md 5 章、requirements.md 4 章）。
//
// 流れ：需要ログ（search_events）を書いたリクエストの中で NOTIFY → 各サーバーの listener（LISTEN は 1 本）が受け取る
// → 約 1 秒まとめて（debounce）購読中の商品の人数を 1 回の SQL で数え直す → 前に送った言葉から変わった商品だけ、購読者にだけ送る。
// 送るのは REST と同じ言葉（「少数」「8人」。k = 3）だけで、誰が探しているかは送らない。
package realtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

// 購読の上限（小さく保つ）。
const (
	MaxItemsPerSubscribe = 50  // 1 回の subscribe（items:...）で足せる商品の数
	MaxItemsPerClient    = 100 // 1 つの接続が同時に見られる商品の数（item: と items: と seller:me の合計）
)

// Counter は商品ごとの「探している人」の正確な人数（demand の repository が満たす）。
type Counter interface {
	CountSeekersForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
}

// SellerItems は uid（Firebase）の出品者が出品中の商品の ID（main.go で insight の一覧と user をつなぐ）。
type SellerItems func(ctx context.Context, firebaseUID string) ([]uuid.UUID, error)

// Config は Hub の設定。0 のところは既定値になる。
type Config struct {
	Debounce       time.Duration // 人数を数え直す間隔（既定 1 秒）
	MaxConns       int           // 1 サーバーの接続の上限（既定 200）
	IdleTimeout    time.Duration // subscribe・ping が何もないと切る時間（既定 10 分）
	MaxLifetime    time.Duration // 1 接続の最長（既定 270 秒。Cloud Run のリクエストのタイムアウト 300 秒より短くして、きれいに切る）
	PingInterval   time.Duration // サーバーからの heartbeat（既定 30 秒）
	AuthTimeout    time.Duration // つないでから最初の auth を待つ時間（既定 10 秒）
	AllowedOrigins []string      // 許すオリジン（CORS と同じ）
}

func (c Config) withDefaults() Config {
	if c.Debounce <= 0 {
		c.Debounce = time.Second
	}
	if c.MaxConns <= 0 {
		c.MaxConns = 200
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = 10 * time.Minute
	}
	if c.MaxLifetime <= 0 {
		c.MaxLifetime = 270 * time.Second
	}
	if c.PingInterval <= 0 {
		c.PingInterval = 30 * time.Second
	}
	if c.AuthTimeout <= 0 {
		c.AuthTimeout = 10 * time.Second
	}
	return c
}

// Hub は接続中の画面（client）の購読を覚えて、人数が変わった商品を購読者にだけ送る。
type Hub struct {
	cfg     Config
	counter Counter
	sellers SellerItems
	// listen は NOTIFY を待つ関数（最初の接続で始まり、最後の接続が切れると止まる）。nil なら listener なし（テスト用）
	listen func(ctx context.Context, onNotify func()) error

	mu      sync.Mutex
	clients map[*client]struct{}
	labels  map[uuid.UUID]string // 最後に確かめた言葉（"" は 0 人 = タグなし）
	stopLis context.CancelFunc

	dirty chan struct{}
	stop  chan struct{}
	done  chan struct{}
}

// NewHub は Hub を作って、まとめ送りのループを始める。Close で止める。
func NewHub(cfg Config, counter Counter, sellers SellerItems) *Hub {
	h := &Hub{
		cfg: cfg.withDefaults(), counter: counter, sellers: sellers,
		clients: map[*client]struct{}{}, labels: map[uuid.UUID]string{},
		dirty: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}),
	}
	go h.loop()
	return h
}

// UseListener は NOTIFY を待つ関数を渡す（ListenPostgres）。
func (h *Hub) UseListener(listen func(ctx context.Context, onNotify func()) error) { h.listen = listen }

// Close は Hub を止める（接続は http.Server の Shutdown で閉じる）。
func (h *Hub) Close() {
	select {
	case <-h.stop:
		return
	default:
	}
	close(h.stop)
	<-h.done
	h.mu.Lock()
	if h.stopLis != nil {
		h.stopLis()
		h.stopLis = nil
	}
	h.mu.Unlock()
}

// Notify は「需要ログが増えた」と Hub に伝える（何回呼んでも約 1 秒に 1 回の数え直しにまとまる）。
func (h *Hub) Notify() {
	select {
	case h.dirty <- struct{}{}:
	default:
	}
}

// ConnCount は接続の数（テスト・ログ用）。
func (h *Hub) ConnCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

var (
	errFull    = errors.New("too many connections")
	errTooMany = errors.New("too many items")
)

// register は接続を足す。上限なら errFull。最初の 1 本のときに listener を始める。
func (h *Hub) register(c *client) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.clients) >= h.cfg.MaxConns {
		return errFull
	}
	h.clients[c] = struct{}{}
	if len(h.clients) == 1 && h.listen != nil {
		ctx, cancel := context.WithCancel(context.Background())
		h.stopLis = cancel
		go h.runListener(ctx)
	}
	return nil
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	if len(h.clients) == 0 {
		if h.stopLis != nil { // 誰もいなければ LISTEN の接続も閉じる（DB の接続を持ち続けない）
			h.stopLis()
			h.stopLis = nil
		}
		clear(h.labels)
	}
}

// runListener は LISTEN をつなぎ直しながら回す。つなぎ直したあとは取りこぼしを埋めるため必ず数え直す。
func (h *Hub) runListener(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		h.Notify() // 始まり・つなぎ直しの間に起きたことを拾う
		started := time.Now()
		err := h.listen(ctx, h.Notify)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("realtime listener stopped", "err", err)
		if time.Since(started) > time.Minute {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *Hub) loop() {
	defer close(h.done)
	for {
		select {
		case <-h.stop:
			return
		case <-h.dirty:
		}
		// 約 1 秒まとめる（この間の通知は 1 回にまとまる）
		select {
		case <-h.stop:
			return
		case <-time.After(h.cfg.Debounce):
		}
		select { // まとめている間に来た通知は、これから数える内容に含まれる
		case <-h.dirty:
		default:
		}
		h.Flush(context.Background())
	}
}

// Flush は購読中の商品の人数を数え直して、変わったものだけを送る（テストからも呼べる）。
func (h *Hub) Flush(ctx context.Context) {
	h.mu.Lock()
	ids := map[uuid.UUID]struct{}{}
	for c := range h.clients {
		for id := range c.items {
			ids[id] = struct{}{}
		}
		for _, id := range c.sellerIDs {
			ids[id] = struct{}{}
		}
	}
	h.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	list := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	counts, err := h.counter.CountSeekersForItems(ctx, list)
	if err != nil {
		slog.Warn("realtime count failed", "err", err)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	changed := map[uuid.UUID]string{}
	for _, id := range list {
		label := labelOf(counts[id])
		old, known := h.labels[id]
		if known && old != label { // 初めて見る商品は、subscribe のときに現在値を送り済み
			changed[id] = label
		}
		h.labels[id] = label
	}
	for id := range h.labels { // もう誰も見ていない商品は忘れる
		if _, ok := ids[id]; !ok {
			delete(h.labels, id)
		}
	}
	for c := range h.clients {
		for id, label := range changed {
			if _, ok := c.items[id]; ok {
				c.send(demandMsg(id, label))
			}
		}
		if len(c.sellerIDs) > 0 {
			c.sendSeller(counts)
		}
	}
}

// subscribeItems は商品を購読に足し、いまの言葉を（その接続にだけ）すぐ送る。
func (h *Hub) subscribeItems(ctx context.Context, c *client, ids []uuid.UUID) error {
	h.mu.Lock()
	fresh := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if _, ok := c.items[id]; ok {
			continue
		}
		if len(c.items)+len(c.sellerIDs)+len(fresh) >= MaxItemsPerClient {
			h.mu.Unlock()
			return errTooMany
		}
		fresh = append(fresh, id)
	}
	h.mu.Unlock()
	if len(fresh) == 0 {
		return nil
	}
	counts, err := h.counter.CountSeekersForItems(ctx, fresh)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range fresh {
		c.items[id] = struct{}{}
		label := labelOf(counts[id])
		if _, ok := h.labels[id]; !ok {
			h.labels[id] = label
		}
		c.send(demandMsg(id, label))
	}
	return nil
}

func (h *Hub) unsubscribeItems(c *client, ids []uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		delete(c.items, id)
	}
}

// subscribeSeller は自分の出品中の商品を購読に足し、いまの合計を送る。
func (h *Hub) subscribeSeller(ctx context.Context, c *client) error {
	ids, err := h.sellers(ctx, c.uid)
	if err != nil {
		return err
	}
	if len(ids) > MaxItemsPerClient {
		ids = ids[:MaxItemsPerClient]
	}
	counts, err := h.counter.CountSeekersForItems(ctx, ids)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c.sellerIDs = ids
	c.lastSeller = nil
	for _, id := range ids {
		if _, ok := h.labels[id]; !ok {
			h.labels[id] = labelOf(counts[id])
		}
	}
	c.sendSeller(counts)
	return nil
}

func (h *Hub) unsubscribeSeller(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.sellerIDs, c.lastSeller = nil, nil
}

// ---- 送る言葉 ----

// labelOf は REST と同じ言葉（demand.SeekerLabel）。0 人は ""（タグを出さない）。
func labelOf(people int) string {
	if l := demand.SeekerLabel(people); l != nil {
		return *l
	}
	return ""
}

func demandMsg(id uuid.UUID, label string) []byte {
	var p *string
	if label != "" {
		p = &label
	}
	b, _ := json.Marshal(struct {
		Type        string  `json:"type"`
		ItemID      string  `json:"itemId"`
		PeopleLabel *string `json:"peopleLabel"`
	}{"demand", id.String(), p})
	return b
}

type sellerSeekers struct {
	Count *int    `json:"count"` // 3 人未満なら null
	Label *string `json:"label"` // "12人" / "少数"。0 人なら null
}

func seekersOf(people int) sellerSeekers {
	s := sellerSeekers{Label: demand.SeekerLabel(people)}
	if people >= 3 {
		n := people
		s.Count = &n
	}
	return s
}

type sellerItem struct {
	ItemID string `json:"itemId"`
	sellerSeekers
}

// sellerMsg は出品の分析の合計と商品ごとの人数（合計は insight と同じ「商品ごとの人数の合計」）。
func sellerMsg(ids []uuid.UUID, counts map[uuid.UUID]int) []byte {
	total := 0
	items := make([]sellerItem, 0, len(ids))
	for _, id := range ids {
		total += counts[id]
		items = append(items, sellerItem{ItemID: id.String(), sellerSeekers: seekersOf(counts[id])})
	}
	b, _ := json.Marshal(struct {
		Type    string        `json:"type"`
		Seekers sellerSeekers `json:"seekers"`
		Items   []sellerItem  `json:"items"`
	}{"seller", seekersOf(total), items})
	return b
}

// sendSeller は前に送った中身から変わったときだけ送る（h.mu を持って呼ぶ）。
func (c *client) sendSeller(counts map[uuid.UUID]int) {
	b := sellerMsg(c.sellerIDs, counts)
	if bytes.Equal(b, c.lastSeller) {
		return
	}
	c.lastSeller = b
	c.send(b)
}

func parseItemIDs(s string) ([]uuid.UUID, error) {
	parts := strings.Split(s, ",")
	if len(parts) > MaxItemsPerSubscribe {
		return nil, errTooMany
	}
	ids := make([]uuid.UUID, 0, len(parts))
	for _, p := range parts {
		id, err := uuid.Parse(strings.TrimSpace(p))
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
