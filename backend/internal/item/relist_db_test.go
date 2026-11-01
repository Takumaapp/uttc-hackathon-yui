package item

// ワンタップ再出品（relist.go）を本物の PostgreSQL と手元のファイル置き場（storage.Local）で確かめる。
// TEST_DATABASE_URL があるときだけ動く。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

func TestDBRelistFlow(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()

	ids := map[string]uuid.UUID{}
	uids := map[string]string{}
	var all []uuid.UUID
	for _, name := range []string{"seller", "buyer", "other", "seeker"} {
		uid := "dbtest-" + uuid.NewString()
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO users (firebase_uid, display_name) VALUES ($1, $2) RETURNING id`, uid, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[name], uids[name] = id, uid
		all = append(all, id)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM search_events WHERE user_id = ANY($1)`,
			`DELETE FROM transactions WHERE buyer_id = ANY($1)`,
			`DELETE FROM item_media WHERE owner_id = ANY($1)`,
			`UPDATE items SET relisted_from_item_id = NULL WHERE seller_id = ANY($1)`,
			`DELETE FROM items WHERE seller_id = ANY($1)`,
			`DELETE FROM users WHERE id = ANY($1)`,
		} {
			if _, err := pool.Exec(context.Background(), q, all); err != nil {
				t.Errorf("cleanup %q: %v", q, err)
			}
		}
	})

	// 出品者の写真つきの服を buyer が買って、取引が完了している
	dir := t.TempDir()
	store, err := storage.NewLocal(dir, "http://localhost:8080")
	if err != nil {
		t.Fatal(err)
	}
	var source uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (seller_id, status, title, description, category_code, color_code, brand, size_label, gender_target,
		                   condition, price, shipping_method, listed_at, sold_at, fit_height_min, fit_height_max, fit_height_source)
		VALUES ($1, 'sold', '黒のテーラードジャケット', '2回着ました', 'jacket', 'black', 'UA', 'M', 'mens',
		        2, 6000, 'postal', now(), now(), 165, 175, 'seller')
		RETURNING id`, ids["seller"]).Scan(&source); err != nil {
		t.Fatal(err)
	}
	srcKey := "media/" + ids["seller"].String() + "/" + uuid.NewString() + ".jpg"
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(filepath.FromSlash(srcKey))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(srcKey)), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO item_media (owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status)
		VALUES ($1, $2, 'photo', $3, 'image/jpeg', 4, 0, 'uploaded')`, ids["seller"], source, srcKey); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO transactions (item_id, buyer_id, seller_id, price, shipping_method, status, shipped_at, received_at, completed_at)
		VALUES ($1, $2, $3, 6000, 'postal', 'completed', now(), now(), now())`, source, ids["buyer"], ids["seller"]); err != nil {
		t.Fatal(err)
	}
	// 探している人：seeker（数える）と buyer 本人（数えない）
	for _, who := range []string{"seeker", "buyer"} {
		if _, err := pool.Exec(ctx, `INSERT INTO search_events (user_id, event_type, category_code, color_codes, gender_target)
			VALUES ($1, 'filtered_search', 'jacket', '{black}', 'mens')`, ids[who]); err != nil {
			t.Fatal(err)
		}
	}

	repo := NewRepository(pool)
	users := fakeUsers{}
	for k, v := range uids {
		users[v] = ids[k]
	}
	uc := NewUsecase(repo, users, store, &fakeAIJobs{})
	uc.UseDemand(DemandDeps{Seekers: demand.NewRepository(pool)})

	// 買った服の一覧：1 件・探している人の札がある（手元の DB のほかの需要も入るので人数は見ない）・まだ再出品していない
	list, err := uc.ListPurchased(ctx, uids["buyer"], nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != source || list.Items[0].Price != 6000 || list.Items[0].ThumbnailURL == nil ||
		list.Items[0].DemandPeopleLabel == nil || list.Items[0].RelistStatus != "" {
		t.Fatalf("purchased = %+v", list.Items)
	}

	// 買っていない人・出品者は再出品できない
	for _, who := range []string{"other", "seller"} {
		if _, err := uc.Relist(ctx, uids[who], source.String()); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s relist: err = %v, want ErrNotFound", who, err)
		}
	}

	// ワンタップで下書き：中身が写り、写真は新しい場所に写る
	res, err := uc.Relist(ctx, uids["buyer"], source.String())
	if err != nil {
		t.Fatal(err)
	}
	d := res.Item
	if !res.Created || d.Status != StatusStandby || !d.IsMine || !d.Inherited || d.Title != "黒のテーラードジャケット" ||
		d.Description != "2回着ました" || *d.Brand != "UA" || *d.SizeLabel != "M" || d.FitHeight == nil || d.FitHeight.Min != 165 ||
		d.Price != nil || len(d.Media) != 1 {
		t.Fatalf("draft = %+v", d)
	}
	var newPath string
	if err := pool.QueryRow(ctx, `SELECT storage_path FROM item_media WHERE item_id = $1`, d.ID).Scan(&newPath); err != nil {
		t.Fatal(err)
	}
	if newPath == srcKey {
		t.Error("photo was shared, want copied")
	}
	if b, err := store.Read(ctx, newPath, 100); err != nil || string(b) != "jpeg" {
		t.Errorf("copied photo = %q %v", b, err)
	}

	// もう一度押すと同じ下書き（増えない）
	again, err := uc.Relist(ctx, uids["buyer"], source.String())
	if err != nil || again.Created || again.Item.ID != d.ID {
		t.Fatalf("second relist = %+v %v", again, err)
	}

	// 出品する（standby → listed）。そのあとは再出品できない（409）
	price, ship := 5500, "postal"
	if _, err := uc.UpdateItem(ctx, uids["buyer"], d.ID.String(), ItemInput{Status: ptr(StatusListed), Price: &price, ShippingMethod: &ship}); err != nil {
		t.Fatal(err)
	}
	var cerr *ConflictError
	if _, err := uc.Relist(ctx, uids["buyer"], source.String()); !errors.As(err, &cerr) || cerr.Code != "RELIST_ALREADY_LISTED" {
		t.Errorf("relist while listed: %v", err)
	}
	list, _ = uc.ListPurchased(ctx, uids["buyer"], nil, 20)
	if list.Items[0].RelistStatus != StatusListed {
		t.Errorf("relist status = %q", list.Items[0].RelistStatus)
	}

	// 抜け道：出品中のあいだに 2 つめの下書きを DB に作っても、出品はできない
	var second uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO items (seller_id, status, title, category_code, condition, relisted_from_item_id)
		VALUES ($1, 'standby', '2つめ', 'jacket', 2, $2) RETURNING id`, ids["buyer"], source).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO item_media (owner_id, item_id, media_type, storage_path, content_type, size_bytes, position, upload_status)
		VALUES ($1, $2, 'photo', $3, 'image/jpeg', 4, 0, 'uploaded')`, ids["buyer"], second, "media/"+ids["buyer"].String()+"/"+uuid.NewString()+".jpg"); err != nil {
		t.Fatal(err)
	}
	_, err = uc.UpdateItem(ctx, uids["buyer"], second.String(), ItemInput{Status: ptr(StatusListed), Price: &price, ShippingMethod: &ship})
	if !errors.As(err, &cerr) || cerr.Code != "RELIST_ALREADY_LISTED" {
		t.Errorf("publish second draft: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
