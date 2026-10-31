package comment

// 本物の PostgreSQL を使うテスト。環境変数 TEST_DATABASE_URL があるときだけ動く（なければ飛ばす）。
// 例：TEST_DATABASE_URL=postgres://app:app@localhost:5432/fleamarket?sslmode=disable go test ./internal/comment/
// 自分で作った行は最後に消す。

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/uttc-hackathon/backend/internal/notification"
)

func TestDBCommentsFlow(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	users := fakeUsers{}
	var ids []uuid.UUID
	for _, uid := range []string{"seller", "buyer", "other"} {
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, $2) RETURNING id`,
			"dbtest-"+uuid.NewString(), uid+"さん").Scan(&id); err != nil {
			t.Fatal(err)
		}
		users[uid] = id
		ids = append(ids, id)
	}
	var itemID uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, category_code, condition, price, shipping_method, listed_at, price_negotiation)
		VALUES ($1, 'listed', 'テストの商品', (SELECT code FROM categories WHERE parent_code IS NOT NULL LIMIT 1), 3, 1000, 'postal', now(), 'none')
		RETURNING id`, users["seller"]).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM notifications WHERE user_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`, // コメント・通報は CASCADE で消える
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(context.Background(), q, ids); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})

	uc := NewUsecase(NewRepository(pool), users, notification.NewWriter(pool))
	post := func(uid, body string, parent *uuid.UUID) PostResult {
		t.Helper()
		in := PostInput{Body: &body}
		if parent != nil {
			s := parent.String()
			in.ParentID = &s
		}
		res, err := uc.Post(ctx, uid, itemID.String(), in)
		if err != nil {
			t.Fatalf("post %q: %v", body, err)
		}
		return res
	}
	q1 := post("buyer", "肩幅は何cmですか？", nil)
	q2 := post("other", "裏地はありますか？", nil)
	post("seller", "あります。", &q2.Comment.ID)
	q3 := post("buyer", "ボタンの欠けはありますか？", nil)

	// 値下げを受け付けない商品への値下げのお願いは止まり、保存されない
	body := "値下げできますか"
	if _, err := uc.Post(ctx, "buyer", itemID.String(), PostInput{Body: &body}); err == nil {
		t.Error("discount should be rejected")
	}

	// 1 件ずつ読む（keyset）：新しい順に q3 → q2 → q1
	var got []uuid.UUID
	var cursor *Cursor
	for range 4 {
		res, err := uc.List(ctx, "", itemID.String(), cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range res.Items {
			got = append(got, c.ID)
		}
		if res.NextCursor == nil {
			break
		}
		c, _ := DecodeCursor(*res.NextCursor)
		cursor = &c
	}
	if len(got) != 3 || got[0] != q3.Comment.ID || got[1] != q2.Comment.ID || got[2] != q1.Comment.ID {
		t.Fatalf("order: %v", got)
	}

	// 返信のある q2 を消すと「削除されたコメント」、返信のない q1 は消える
	if err := uc.Delete(ctx, "seller", q2.Comment.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := uc.Delete(ctx, "buyer", q1.Comment.ID.String()); err != nil {
		t.Fatal(err)
	}
	res, err := uc.List(ctx, "seller", itemID.String(), nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Count != 2 || !res.Items[1].Deleted || res.Items[1].Body != nil ||
		len(res.Items[1].Replies) != 1 || res.Items[1].Replies[0].AuthorKind != KindSeller {
		t.Errorf("after delete: %+v", res)
	}
	// いいね：数と likedByMe が一覧に出る（需要ログには書かない）
	if _, err := uc.Like(ctx, "other", q3.Comment.ID.String()); err != nil {
		t.Fatal(err)
	}
	if l, _ := uc.List(ctx, "other", itemID.String(), nil, 20); l.Items[0].LikeCount != 1 || !l.Items[0].LikedByMe {
		t.Errorf("likes: %+v", l.Items[0])
	}
	if l, _ := uc.List(ctx, "", itemID.String(), nil, 20); l.Items[0].LikeCount != 1 || l.Items[0].LikedByMe {
		t.Errorf("likes anonymous: %+v", l.Items[0])
	}
	// 通報は 1 人 1 回
	for range 2 {
		if err := uc.Report(ctx, "other", q3.Comment.ID.String(), ReportInput{}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM item_comment_reports WHERE comment_id = $1`, q3.Comment.ID).Scan(&n)
	if n != 1 {
		t.Errorf("reports: %d", n)
	}
	// 出品者への通知（買い手の質問 3 件）と、質問した人への返信の通知
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'item_comment'`, users["seller"]).Scan(&n)
	if n != 3 {
		t.Errorf("seller notifications: %d", n)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND type = 'comment_reply'`, users["other"]).Scan(&n)
	if n != 1 {
		t.Errorf("reply notifications: %d", n)
	}
}
