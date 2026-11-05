package realtime

// 本物の PostgreSQL を使うテスト。TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 「需要ログを書く → NOTIFY → LISTEN している Hub → 購読中の画面に届く」を通しで確かめる。

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/demand"
)

func openDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, url
}

func TestNotifyReachesListeningHub(t *testing.T) {
	pool, url := openDB(t)
	e := newEnv(t, Config{})
	e.hub.UseListener(ListenPostgres(url, demand.NotifyChannel))

	a := uuid.New()
	c := e.dial(t, "") // 最初の接続で LISTEN が始まる
	subscribe(t, c, "item:"+a.String())
	recv(t, c, time.Second) // いまの言葉
	recv(t, c, time.Second) // subscribed

	// 別のサーバー（別の接続）で起きたことを模す：プールから NOTIFY するだけ
	e.counter.set(a, 12)
	waitFor(t, func() bool { // listener がつながるまで少し待って、届くまで繰り返す
		if _, err := pool.Exec(context.Background(), "SELECT pg_notify($1, '')", demand.NotifyChannel); err != nil {
			t.Fatal(err)
		}
		m, err := tryRecv(c, 300*time.Millisecond)
		return err == nil && m["type"] == "demand" && m["peopleLabel"] == "12人"
	})
}

func TestInsertEventNotifiesAndViewDoesNot(t *testing.T) {
	pool, url := openDB(t)
	ctx := context.Background()

	var uid uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, 'ws-test') RETURNING id`,
		"wstest-"+uuid.NewString()).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM search_events WHERE user_id = $1`, uid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})

	// LISTEN を直接つないで、InsertEvent が NOTIFY するか（view はしないか）を見る
	got := make(chan struct{}, 8)
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		listen := ListenPostgres(url, demand.NotifyChannel)
		_ = listen(lctx, func() { got <- struct{}{} })
	}()
	time.Sleep(500 * time.Millisecond) // LISTEN がつながるのを待つ

	repo := demand.NewRepository(pool)
	cat := "jacket"
	// view は通知しない
	if err := repo.InsertEvent(ctx, demand.EventRow{UserID: uid, EventType: demand.EventView, CategoryCode: &cat,
		ColorCodes: []string{}, MaterialCodes: []string{}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
		t.Fatal("view must not NOTIFY")
	case <-time.After(300 * time.Millisecond):
	}
	// いいねは通知する（同じリクエストの中で。書き込みが終わったときにはもう NOTIFY 済み）
	if err := repo.InsertEvent(ctx, demand.EventRow{UserID: uid, EventType: demand.EventLike, CategoryCode: &cat,
		ColorCodes: []string{}, MaterialCodes: []string{}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("like must NOTIFY")
	}
}
