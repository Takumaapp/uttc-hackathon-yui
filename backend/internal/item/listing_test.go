package item

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

// call は uid でログインしているつもりでハンドラーを呼ぶ（uid が空なら未ログイン）。
// pathValues は {itemId} などの URL の中の値。
func call(t *testing.T, hf http.HandlerFunc, method, uid, body string, pathValues map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/test", strings.NewReader(body))
	for k, v := range pathValues {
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

// errorOf は共通のエラー形式から code と fields を取り出す。
func errorOf(t *testing.T, body map[string]any) (string, map[string]any) {
	t.Helper()
	e, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("not an error response: %v", body)
	}
	fields, _ := e["fields"].(map[string]any)
	return e["code"].(string), fields
}

// listedBody は出品（listed）の正しいリクエスト。mediaIds を入れて使う。
func listedBody(mediaIDs ...uuid.UUID) string {
	ids := make([]string, len(mediaIDs))
	for i, id := range mediaIDs {
		ids[i] = `"` + id.String() + `"`
	}
	return `{"status":"listed","title":"黒のジャケット","description":"2回着用","categoryCode":"jacket",
		"colorCode":"black","materialCode":"leather","brand":"UA","sizeLabel":"M","condition":3,"price":4800,
		"shippingMethod":"anonymous_small","genderTarget":"mens","fitHeight":{"min":165,"max":175},
		"mediaIds":[` + strings.Join(ids, ",") + `]}`
}

func TestMediaUploadFlow(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)

	status, body := call(t, h.RequestUploads, "POST", "uid-alice",
		`{"files":[{"mediaType":"photo","contentType":"image/jpeg","sizeBytes":1234}]}`, nil)
	if status != http.StatusCreated {
		t.Fatalf("upload-urls: %d %v", status, body)
	}
	up := body["uploads"].([]any)[0].(map[string]any)
	mediaID := up["mediaId"].(string)
	if up["method"] != "PUT" || up["headers"].(map[string]any)["Content-Type"] != "image/jpeg" ||
		!strings.HasPrefix(up["uploadUrl"].(string), "https://upload.example/media/"+e.alice.String()+"/"+mediaID+".jpg") {
		t.Errorf("upload: %v", up)
	}

	// まだファイルを送っていない → 409 UPLOAD_NOT_FOUND
	status, body = call(t, h.CompleteUpload, "POST", "uid-alice", "", map[string]string{"mediaId": mediaID})
	if code, _ := errorOf(t, body); status != http.StatusConflict || code != "UPLOAD_NOT_FOUND" {
		t.Fatalf("complete before upload: %d %v", status, body)
	}

	// 他人が complete を呼ぶ → 404（存在を隠す）
	status, _ = call(t, h.CompleteUpload, "POST", "uid-bob", "", map[string]string{"mediaId": mediaID})
	if status != http.StatusNotFound {
		t.Errorf("complete by someone else: %d", status)
	}

	// ファイルが届いた → uploaded（大きさは実物の値に直る）
	path := e.repo.media[uuid.MustParse(mediaID)].StoragePath
	e.store.uploaded[path] = 999
	status, body = call(t, h.CompleteUpload, "POST", "uid-alice", "", map[string]string{"mediaId": mediaID})
	media, _ := body["media"].(map[string]any)
	if status != http.StatusOK || media["uploadStatus"] != "uploaded" || media["url"] != "https://cdn.example/"+path {
		t.Fatalf("complete: %d %v", status, body)
	}
	if e.repo.media[uuid.MustParse(mediaID)].SizeBytes != 999 {
		t.Errorf("size should be the real size")
	}
	// 2 回呼んでも 200
	if status, _ = call(t, h.CompleteUpload, "POST", "uid-alice", "", map[string]string{"mediaId": mediaID}); status != http.StatusOK {
		t.Errorf("second complete: %d", status)
	}
}

func TestCompleteRejectsTooLargeFile(t *testing.T) {
	e := newTestEnv()
	ups, err := e.uc.RequestUploads(context.Background(), "uid-alice",
		[]UploadFile{{MediaType: MediaPhoto, ContentType: "image/png", SizeBytes: 10}})
	if err != nil {
		t.Fatal(err)
	}
	e.store.uploaded[e.repo.media[ups[0].MediaID].StoragePath] = maxPhotoBytes + 1
	_, err = e.uc.CompleteUpload(context.Background(), "uid-alice", ups[0].MediaID.String())
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Fields["file"] != "too_large" {
		t.Errorf("got %v, want file too_large", err)
	}
}

func TestUploadURLsValidation(t *testing.T) {
	ten := `{"mediaType":"photo","contentType":"image/jpeg","sizeBytes":1}`
	photos11 := strings.TrimSuffix(strings.Repeat(ten+",", 11), ",")
	video := `{"mediaType":"video","contentType":"video/mp4","sizeBytes":1,"durationSec":30}`

	tests := []struct {
		name      string
		body      string
		wantField string
		wantCode  string
	}{
		{"no files", `{"files":[]}`, "files", "required"},
		{"gif is not allowed", `{"files":[{"mediaType":"photo","contentType":"image/gif","sizeBytes":1}]}`, "files[0].contentType", "invalid"},
		{"photo over 10MB", `{"files":[{"mediaType":"photo","contentType":"image/jpeg","sizeBytes":10485761}]}`, "files[0].sizeBytes", "too_large"},
		{"video over 100MB", `{"files":[{"mediaType":"video","contentType":"video/mp4","sizeBytes":104857601,"durationSec":10}]}`, "files[0].sizeBytes", "too_large"},
		{"video over 180s", `{"files":[{"mediaType":"video","contentType":"video/webm","sizeBytes":1,"durationSec":181}]}`, "files[0].durationSec", "out_of_range"},
		{"video without duration", `{"files":[{"mediaType":"video","contentType":"video/quicktime","sizeBytes":1}]}`, "files[0].durationSec", "required"},
		{"unknown media type", `{"files":[{"mediaType":"audio","contentType":"audio/mp3","sizeBytes":1}]}`, "files[0].mediaType", "invalid"},
		{"11 photos", `{"files":[` + photos11 + `]}`, "files", "too_many_photos"},
		{"2 videos", `{"files":[` + video + `,` + video + `]}`, "files", "too_many_videos"},
		{"unknown field", `{"files":[],"x":1}`, "x", "unknown_field"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(newTestEnv().uc)
			status, body := call(t, h.RequestUploads, "POST", "uid-alice", tt.body, nil)
			code, fields := errorOf(t, body)
			if status != http.StatusBadRequest || code != "VALIDATION_ERROR" || fields[tt.wantField] != tt.wantCode {
				t.Errorf("got %d %v", status, body)
			}
		})
	}
}

func TestUnregisteredUserGets403(t *testing.T) {
	h := NewHandler(newTestEnv().uc)
	status, body := call(t, h.RequestUploads, "POST", "uid-nobody",
		`{"files":[{"mediaType":"photo","contentType":"image/jpeg","sizeBytes":1}]}`, nil)
	if code, _ := errorOf(t, body); status != http.StatusForbidden || code != "USER_NOT_REGISTERED" {
		t.Errorf("got %d %v", status, body)
	}
}

func TestCreateItemAndGetDetail(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	p1, p2 := e.repo.addUploadedMedia(e.alice, MediaPhoto), e.repo.addUploadedMedia(e.alice, MediaPhoto)

	status, body := call(t, h.Create, "POST", "uid-alice", listedBody(p2, p1), nil)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, body)
	}
	item := body["item"].(map[string]any)
	media := item["media"].([]any)
	if item["status"] != "listed" || item["isMine"] != true || len(media) != 2 ||
		media[0].(map[string]any)["id"] != p2.String() || item["listedAt"] == nil {
		t.Fatalf("created item: %v", item)
	}
	itemID := item["id"].(string)

	// 他人・未ログインからも見える（isMine は false）
	for _, uid := range []string{"uid-bob", ""} {
		status, body = call(t, h.Get, "GET", uid, "", map[string]string{"itemId": itemID})
		if status != http.StatusOK || body["item"].(map[string]any)["isMine"] != false {
			t.Errorf("get as %q: %d %v", uid, status, body)
		}
	}

	// 同じ写真をもう一度使う → 409 MEDIA_ALREADY_ATTACHED
	status, body = call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	if code, _ := errorOf(t, body); status != http.StatusConflict || code != "MEDIA_ALREADY_ATTACHED" {
		t.Errorf("reuse media: %d %v", status, body)
	}
}

func TestCreateItemMediaRules(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	bobPhoto := e.repo.addUploadedMedia(e.bob, MediaPhoto)
	pending := e.repo.addUploadedMedia(e.alice, MediaPhoto)
	m := e.repo.media[pending]
	m.UploadStatus = uploadStatusPending
	e.repo.media[pending] = m
	v1, v2 := e.repo.addUploadedMedia(e.alice, MediaVideo), e.repo.addUploadedMedia(e.alice, MediaVideo)
	photo := e.repo.addUploadedMedia(e.alice, MediaPhoto)

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{"someone else's photo", listedBody(bobPhoto), 403, "FORBIDDEN", ""},
		{"unknown media id", listedBody(uuid.New()), 403, "FORBIDDEN", ""},
		{"upload not finished", listedBody(pending), 409, "MEDIA_NOT_UPLOADED", ""},
		{"no photo for listed", listedBody(), 400, "VALIDATION_ERROR", "mediaIds"},
		{"video only is not enough", listedBody(v1), 400, "VALIDATION_ERROR", "mediaIds"},
		{"two videos", listedBody(photo, v1, v2), 400, "VALIDATION_ERROR", "mediaIds"},
		{"same id twice", listedBody(photo, photo), 400, "VALIDATION_ERROR", "mediaIds"},
		{"not a uuid", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"mediaIds":["x"]}`, 400, "VALIDATION_ERROR", "mediaIds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := call(t, h.Create, "POST", "uid-alice", tt.body, nil)
			code, fields := errorOf(t, body)
			if status != tt.wantStatus || code != tt.wantCode || (tt.wantField != "" && fields[tt.wantField] == nil) {
				t.Errorf("got %d %v", status, body)
			}
		})
	}
}

func TestCreateItemFieldValidation(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantField string
		wantCode  string
	}{
		{"missing required", `{}`, "title", "required"},
		{"missing status", `{"title":"a","categoryCode":"jacket","condition":1}`, "status", "required"},
		{"bad status", `{"status":"sold","title":"a","categoryCode":"jacket","condition":1}`, "status", "invalid"},
		{"title too long", `{"status":"standby","title":"` + strings.Repeat("あ", 41) + `","categoryCode":"jacket","condition":1}`, "title", "too_long"},
		{"blank title", `{"status":"standby","title":"  ","categoryCode":"jacket","condition":1}`, "title", "required"},
		{"parent category", `{"status":"standby","title":"a","categoryCode":"outerwear","condition":1}`, "categoryCode", "invalid"},
		{"unknown color", `{"status":"standby","title":"a","categoryCode":"jacket","colorCode":"bordeaux","condition":1}`, "colorCode", "invalid"},
		{"unknown material", `{"status":"standby","title":"a","categoryCode":"jacket","materialCode":"silk","condition":1}`, "materialCode", "invalid"},
		{"condition 7", `{"status":"standby","title":"a","categoryCode":"jacket","condition":7}`, "condition", "out_of_range"},
		{"price too low", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"price":299}`, "price", "out_of_range"},
		{"listed needs price", `{"status":"listed","title":"a","categoryCode":"jacket","condition":1,"shippingMethod":"postal"}`, "price", "required"},
		{"listed needs shipping", `{"status":"listed","title":"a","categoryCode":"jacket","condition":1,"price":300}`, "shippingMethod", "required"},
		{"bad shipping", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"shippingMethod":"drone"}`, "shippingMethod", "invalid"},
		{"bad gender", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"genderTarget":"kids"}`, "genderTarget", "invalid"},
		{"fit height reversed", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"fitHeight":{"min":180,"max":170}}`, "fitHeight", "min_greater_than_max"},
		{"fit height out of range", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"fitHeight":{"min":90,"max":170}}`, "fitHeight", "out_of_range"},
		{"fit height half", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"fitHeight":{"min":170}}`, "fitHeight", "min_and_max_required"},
		{"brand too long", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"brand":"` + strings.Repeat("b", 51) + `"}`, "brand", "too_long"},
		{"bad ai job id", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1,"aiJobId":"x"}`, "aiJobId", "invalid"},
		{"price as string", `{"price":"4800"}`, "price", "invalid_type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(newTestEnv().uc)
			status, body := call(t, h.Create, "POST", "uid-alice", tt.body, nil)
			code, fields := errorOf(t, body)
			if status != http.StatusBadRequest || code != "VALIDATION_ERROR" || fields[tt.wantField] != tt.wantCode {
				t.Errorf("got %d %v", status, body)
			}
		})
	}
}

func TestStandbyItemIsOnlyVisibleToOwner(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	// スタンバイは写真・価格なしでも登録できる
	status, body := call(t, h.Create, "POST", "uid-alice", `{"status":"standby","title":"黒ジャケット","categoryCode":"jacket","condition":2}`, nil)
	if status != http.StatusCreated {
		t.Fatalf("create standby: %d %v", status, body)
	}
	item := body["item"].(map[string]any)
	if item["price"] != nil || item["listedAt"] != nil || item["genderTarget"] != "unisex" {
		t.Errorf("standby item: %v", item)
	}
	id := map[string]string{"itemId": item["id"].(string)}

	if status, _ = call(t, h.Get, "GET", "uid-alice", "", id); status != http.StatusOK {
		t.Errorf("owner: %d", status)
	}
	for _, uid := range []string{"uid-bob", ""} {
		if status, _ = call(t, h.Get, "GET", uid, "", id); status != http.StatusNotFound {
			t.Errorf("as %q: got %d, want 404", uid, status)
		}
	}
	// 他人のスタンバイ品は編集しようとしても 404（403 だと存在がわかってしまう）
	if status, _ = call(t, h.Update, "PATCH", "uid-bob", `{"title":"x"}`, id); status != http.StatusNotFound {
		t.Errorf("patch by other: got %d, want 404", status)
	}
	if status, _ = call(t, h.Get, "GET", "", "", map[string]string{"itemId": "not-a-uuid"}); status != http.StatusNotFound {
		t.Errorf("bad id: %d", status)
	}
}

func TestUpdateItem(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	p1, p2 := e.repo.addUploadedMedia(e.alice, MediaPhoto), e.repo.addUploadedMedia(e.alice, MediaPhoto)
	_, body := call(t, h.Create, "POST", "uid-alice", listedBody(p1), nil)
	id := map[string]string{"itemId": body["item"].(map[string]any)["id"].(string)}

	// 他人は 403
	status, body := call(t, h.Update, "PATCH", "uid-bob", `{"price":100000}`, id)
	if code, _ := errorOf(t, body); status != http.StatusForbidden || code != "FORBIDDEN" {
		t.Errorf("other: %d %v", status, body)
	}

	// 価格を変え、ブランドを消し、写真を入れかえる
	status, body = call(t, h.Update, "PATCH", "uid-alice",
		`{"price":4200,"brand":"","mediaIds":["`+p2.String()+`","`+p1.String()+`"]}`, id)
	item := body["item"].(map[string]any)
	media := item["media"].([]any)
	if status != http.StatusOK || item["price"] != float64(4200) || item["brand"] != nil || item["title"] != "黒のジャケット" ||
		len(media) != 2 || media[0].(map[string]any)["id"] != p2.String() {
		t.Fatalf("patch: %d %v", status, body)
	}

	// 出品の取り下げ（listed → standby）
	status, body = call(t, h.Update, "PATCH", "uid-alice", `{"status":"standby"}`, id)
	if status != http.StatusOK || body["item"].(map[string]any)["status"] != "standby" {
		t.Fatalf("withdraw: %d %v", status, body)
	}
	// 写真を全部はずしたまま出品はできない
	status, body = call(t, h.Update, "PATCH", "uid-alice", `{"status":"listed","mediaIds":[]}`, id)
	if _, fields := errorOf(t, body); status != http.StatusBadRequest || fields["mediaIds"] != "photo_required" {
		t.Errorf("relist without photo: %d %v", status, body)
	}
	// もう一度出品
	if status, body = call(t, h.Update, "PATCH", "uid-alice", `{"status":"listed"}`, id); status != http.StatusOK {
		t.Errorf("relist: %d %v", status, body)
	}
	// sold にはできない
	status, body = call(t, h.Update, "PATCH", "uid-alice", `{"status":"sold"}`, id)
	if _, fields := errorOf(t, body); status != http.StatusBadRequest || fields["status"] != "invalid" {
		t.Errorf("to sold: %d %v", status, body)
	}

	// 売り切れの商品は編集できない
	e.repo.records[uuid.MustParse(id["itemId"])].Detail.Status = StatusSold
	status, body = call(t, h.Update, "PATCH", "uid-alice", `{"price":5000}`, id)
	if code, _ := errorOf(t, body); status != http.StatusConflict || code != "ITEM_NOT_EDITABLE" {
		t.Errorf("sold: %d %v", status, body)
	}
}

func TestDeleteItem(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	create := func() (uuid.UUID, map[string]string) {
		_, body := call(t, h.Create, "POST", "uid-alice", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1}`, nil)
		s := body["item"].(map[string]any)["id"].(string)
		return uuid.MustParse(s), map[string]string{"itemId": s}
	}

	// 履歴なし → 行ごと消える
	plain, pv := create()
	if status, _ := call(t, h.Delete, "DELETE", "uid-alice", "", pv); status != http.StatusNoContent || len(e.repo.deleted) != 1 || e.repo.deleted[0] != plain {
		t.Errorf("delete plain: %d %v", status, e.repo.deleted)
	}

	// DM あり → 消さずに非表示。そのあとは本人にも 404
	withDM, dv := create()
	e.repo.history[withDM] = ItemHistory{HasDM: true}
	if status, _ := call(t, h.Delete, "DELETE", "uid-alice", "", dv); status != http.StatusNoContent || len(e.repo.hidden) != 1 {
		t.Errorf("delete with DM: %d hidden=%v", status, e.repo.hidden)
	}
	if status, _ := call(t, h.Get, "GET", "uid-alice", "", dv); status != http.StatusNotFound {
		t.Errorf("hidden item should be 404: %d", status)
	}

	// 取引中 → 409
	active, av := create()
	e.repo.history[active] = ItemHistory{HasTransaction: true, HasActiveTransaction: true}
	status, body := call(t, h.Delete, "DELETE", "uid-alice", "", av)
	if code, _ := errorOf(t, body); status != http.StatusConflict || code != "ITEM_IN_TRANSACTION" {
		t.Errorf("active transaction: %d %v", status, body)
	}

	// 他人の出品中の商品 → 403
	e.repo.records[active].Detail.Status = StatusListed
	if status, _ := call(t, h.Delete, "DELETE", "uid-bob", "", av); status != http.StatusForbidden {
		t.Errorf("delete by other: %d", status)
	}
}

func TestListMyItems(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	for range 3 {
		call(t, h.Create, "POST", "uid-alice", `{"status":"standby","title":"a","categoryCode":"jacket","condition":1}`, nil)
	}
	call(t, h.Create, "POST", "uid-bob", `{"status":"standby","title":"b","categoryCode":"jacket","condition":1}`, nil)

	r := httptest.NewRequest("GET", "/api/users/me/items?status=standby&limit=2", nil)
	r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{UID: "uid-alice"}))
	rec := httptest.NewRecorder()
	h.ListMine(rec, r)
	var got MyItemsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(got.Items) != 2 || got.NextCursor == nil {
		t.Errorf("want 2 items and a cursor: %+v", got)
	}

	r = httptest.NewRequest("GET", "/api/users/me/items?status=deleted", nil)
	r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{UID: "uid-alice"}))
	rec = httptest.NewRecorder()
	h.ListMine(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad status filter: %d", rec.Code)
	}
}

func TestCategoryTree(t *testing.T) {
	p := "outerwear"
	tree := CategoryTree([]Category{{Code: "outerwear"}, {Code: "jacket", ParentCode: &p}, {Code: "tops"}})
	if len(tree) != 2 || len(tree[0].Children) != 1 || tree[0].Children[0].Code != "jacket" {
		t.Errorf("tree: %+v", tree)
	}
}

// AI の安全チェックが block の下書きでの出品は 422 で止まり、商品は作られない
func TestCreateItemBlockedBySafety(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	blocked, fine := uuid.New(), uuid.New()
	e.aiJobs.usable[blocked], e.aiJobs.usable[fine] = e.alice, e.alice
	e.aiJobs.blocked = map[uuid.UUID]uuid.UUID{blocked: e.alice}
	e.aiJobs.blockNote = "使用済みの下着は出品できません。"

	body := func(jobID uuid.UUID) string {
		return strings.TrimSuffix(listedBody(e.repo.addUploadedMedia(e.alice, MediaPhoto)), "}") + `,"aiJobId":"` + jobID.String() + `"}`
	}

	status, resp := call(t, h.Create, "POST", "uid-alice", body(blocked), nil)
	if code, _ := errorOf(t, resp); status != http.StatusUnprocessableEntity || code != "LISTING_BLOCKED" {
		t.Fatalf("blocked: %d %v", status, resp)
	}
	if msg, _ := resp["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "使用済みの下着は出品できません。") {
		t.Errorf("message should include the AI note: %q", msg)
	}
	if len(e.repo.created) != 0 {
		t.Fatalf("blocked listing must not be created: %d", len(e.repo.created))
	}

	// block ではない下書きは通る
	if status, resp := call(t, h.Create, "POST", "uid-alice", body(fine), nil); status != http.StatusCreated {
		t.Fatalf("fine: %d %v", status, resp)
	}
}

func TestCreateItemWithAIJob(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	mine, others := uuid.New(), uuid.New()
	e.aiJobs.usable[mine] = e.alice
	e.aiJobs.usable[others] = e.bob

	withJob := func(jobID string) string {
		body := listedBody(e.repo.addUploadedMedia(e.alice, MediaPhoto))
		return strings.TrimSuffix(body, "}") + `,"aiJobId":"` + jobID + `"}`
	}

	// 他人のジョブ・ない ID は、存在を教えないよう同じ 400
	for name, id := range map[string]uuid.UUID{"other's job": others, "unknown job": uuid.New()} {
		status, body := call(t, h.Create, "POST", "uid-alice", withJob(id.String()), nil)
		if code, fields := errorOf(t, body); status != http.StatusBadRequest || code != "VALIDATION_ERROR" || fields["aiJobId"] != "invalid" {
			t.Errorf("%s: %d %v", name, status, body)
		}
	}
	if len(e.repo.created) != 0 {
		t.Fatalf("nothing should be created: %d", len(e.repo.created))
	}

	// 本人の成功したジョブ → 作られ、source_ai_job_id に入る
	status, body := call(t, h.Create, "POST", "uid-alice", withJob(mine.String()), nil)
	if status != http.StatusCreated {
		t.Fatalf("create with own job: %d %v", status, body)
	}
	if got := e.repo.created[0].SourceAIJobID; got == nil || *got != mine {
		t.Errorf("SourceAIJobID = %v, want %v", got, mine)
	}

	// aiJobId なし → 紐づけなし
	if status, body := call(t, h.Create, "POST", "uid-alice", listedBody(e.repo.addUploadedMedia(e.alice, MediaPhoto)), nil); status != http.StatusCreated {
		t.Fatalf("create without job: %d %v", status, body)
	}
	if e.repo.created[1].SourceAIJobID != nil {
		t.Errorf("SourceAIJobID should be nil without aiJobId")
	}
}

func TestUploadCoverPhotoAndVideoTogether(t *testing.T) {
	// しゃべるだけ出品：画面は「表紙の写真（動画の 1 コマ）＋ 動画」を 1 回で頼む。動画は 100MB・長さつきで受け付け、
	// complete のときに 100MB を超えていたら断る（写真の 10MB の上限は動画には当てはめない）
	e := newTestEnv()
	d := 42
	ups, err := e.uc.RequestUploads(context.Background(), "uid-alice", []UploadFile{
		{MediaType: MediaPhoto, ContentType: "image/jpeg", SizeBytes: 200_000},
		{MediaType: MediaVideo, ContentType: "video/quicktime", SizeBytes: 60 << 20, DurationSec: &d},
	})
	if err != nil {
		t.Fatal(err)
	}
	cover, video := e.repo.media[ups[0].MediaID], e.repo.media[ups[1].MediaID]
	if !strings.HasSuffix(cover.StoragePath, ".jpg") || !strings.HasSuffix(video.StoragePath, ".mov") ||
		video.DurationSec == nil || *video.DurationSec != 42 || video.Type != MediaVideo {
		t.Fatalf("media rows: %+v %+v", cover, video)
	}

	e.store.uploaded[video.StoragePath] = 60 << 20 // 写真の上限（10MB）より大きいが、動画なので OK
	if _, err := e.uc.CompleteUpload(context.Background(), "uid-alice", ups[1].MediaID.String()); err != nil {
		t.Fatalf("complete video: %v", err)
	}
	ups2, _ := e.uc.RequestUploads(context.Background(), "uid-alice",
		[]UploadFile{{MediaType: MediaVideo, ContentType: "video/mp4", SizeBytes: 1, DurationSec: &d}})
	e.store.uploaded[e.repo.media[ups2[0].MediaID].StoragePath] = maxVideoBytes + 1
	_, err = e.uc.CompleteUpload(context.Background(), "uid-alice", ups2[0].MediaID.String())
	var verr *ValidationError
	if !errors.As(err, &verr) || verr.Fields["file"] != "too_large" {
		t.Errorf("got %v, want file too_large", err)
	}
}
