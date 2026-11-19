package storage

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gcs "cloud.google.com/go/storage"
)

const testKey = "media/11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222.jpg"

func newTestLocal(t *testing.T) *Local {
	t.Helper()
	l, err := NewLocal(t.TempDir(), "http://localhost:8080/")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// put は UploadURL が作った URL に、ルーティングと同じ形で PUT する。
func put(l *Local, rawURL, contentType, body string) int {
	u, _ := url.Parse(rawURL)
	req := httptest.NewRequest(http.MethodPut, u.RequestURI(), strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.SetPathValue("key", strings.TrimPrefix(u.Path, localPathPrefix))
	rec := httptest.NewRecorder()
	l.HandlePut(rec, req)
	return rec.Code
}

func TestValidKey(t *testing.T) {
	for _, k := range []string{
		"", "demo/../x.jpg", "demo/a/b.jpg", "demo/x.png", "demo/x.mov", "demo/a/jpg", "demo/xjpg", "media/../etc/passwd", "media/x/y.jpg", testKey + "/..", "/" + testKey,
		strings.Replace(testKey, ".jpg", ".exe", 1), strings.Replace(testKey, "media/", "other/", 1),
	} {
		if ValidKey(k) {
			t.Errorf("ValidKey(%q) = true, want false", k)
		}
	}
	if !ValidKey(testKey) {
		t.Errorf("ValidKey(%q) = false", testKey)
	}
	if !ValidKey("demo/jacket-leather-1.jpg") {
		t.Error("demo の写真の key が通らない")
	}
	if !ValidKey("demo/v-jacket-leather.mp4") {
		t.Error("demo の動画の key が通らない")
	}
}

func TestLocalUploadRoundTrip(t *testing.T) {
	l := newTestLocal(t)
	ctx := context.Background()

	if _, err := l.Stat(ctx, testKey); err != ErrNotFound {
		t.Fatalf("Stat before upload: got %v, want ErrNotFound", err)
	}

	target, err := l.UploadURL(ctx, testKey, "image/jpeg", 100, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(target.URL, "http://localhost:8080/api/dev-media/"+testKey+"?") {
		t.Errorf("upload url: %s", target.URL)
	}
	if target.Headers["Content-Type"] != "image/jpeg" {
		t.Errorf("headers: %v", target.Headers)
	}

	if code := put(l, target.URL, "image/jpeg", "jpeg-bytes"); code != http.StatusOK {
		t.Fatalf("PUT: got %d", code)
	}
	info, err := l.Stat(ctx, testKey)
	if err != nil || info.Size != int64(len("jpeg-bytes")) {
		t.Fatalf("Stat after upload: %+v %v", info, err)
	}
	if got := l.PublicURL(testKey); got != "http://localhost:8080/api/dev-media/"+testKey {
		t.Errorf("PublicURL: %s", got)
	}

	// 読み出し
	req := httptest.NewRequest(http.MethodGet, "/api/dev-media/"+testKey, nil)
	req.SetPathValue("key", testKey)
	rec := httptest.NewRecorder()
	l.HandleGet(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "jpeg-bytes" {
		t.Errorf("GET: %d %q", rec.Code, rec.Body.String())
	}
}

func TestLocalPutRejectsBadRequests(t *testing.T) {
	l := newTestLocal(t)
	ctx := context.Background()
	target, err := l.UploadURL(ctx, testKey, "image/jpeg", 5, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	otherKey := strings.Replace(testKey, "2222", "3333", 1)

	tests := []struct {
		name        string
		url         string
		contentType string
		body        string
		want        int
	}{
		{"wrong content type", target.URL, "image/png", "abc", http.StatusForbidden},
		{"tampered signature", strings.Replace(target.URL, "sig=", "sig=x", 1), "image/jpeg", "abc", http.StatusForbidden},
		{"raised size limit", strings.Replace(target.URL, "max=5", "max=500", 1), "image/jpeg", "abc", http.StatusForbidden},
		{"other key with same signature", strings.Replace(target.URL, testKey, otherKey, 1), "image/jpeg", "abc", http.StatusForbidden},
		{"no signature", "http://localhost:8080/api/dev-media/" + testKey, "image/jpeg", "abc", http.StatusForbidden},
		{"too large", target.URL, "image/jpeg", "123456", http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := put(l, tt.url, tt.contentType, tt.body); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
	if _, err := l.Stat(ctx, testKey); err != ErrNotFound {
		t.Errorf("nothing should have been written: %v", err)
	}
}

func TestLocalPutRejectsExpiredURL(t *testing.T) {
	l := newTestLocal(t)
	start := time.Now()
	l.now = func() time.Time { return start }
	target, err := l.UploadURL(context.Background(), testKey, "image/jpeg", 100, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return start.Add(2 * time.Minute) }
	if got := put(l, target.URL, "image/jpeg", "abc"); got != http.StatusForbidden {
		t.Errorf("expired url: got %d, want 403", got)
	}
}

func TestLocalSignatureDiffersPerProcess(t *testing.T) {
	// 鍵は起動のたびにランダム：別のサーバーが作った URL は使えない
	a, b := newTestLocal(t), newTestLocal(t)
	target, _ := a.UploadURL(context.Background(), testKey, "image/jpeg", 100, time.Minute)
	if got := put(b, target.URL, "image/jpeg", "abc"); got != http.StatusForbidden {
		t.Errorf("url from another process: got %d, want 403", got)
	}
}

func TestLocalGetRejectsOddPaths(t *testing.T) {
	l := newTestLocal(t)
	// フォルダの外にファイルを置いておき、それが読めないことを確かめる
	if err := os.WriteFile(filepath.Join(filepath.Dir(l.dir), "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../secret.txt", "media/../../secret.txt"} {
		req := httptest.NewRequest(http.MethodGet, "/api/dev-media/x", nil)
		req.SetPathValue("key", key)
		rec := httptest.NewRecorder()
		l.HandleGet(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %q: got %d, want 404", key, rec.Code)
		}
	}
}

func TestGCSUploadURLAndPublicURL(t *testing.T) {
	pk, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(pk)})
	// ライブラリは署名の時刻に本物の時計を使うので、テストでも本物の時刻にする
	now := time.Now().Truncate(time.Second)
	g := &GCS{
		bucket:   "test-bucket",
		now:      func() time.Time { return now },
		testSign: &gcs.SignedURLOptions{GoogleAccessID: "sa@example.iam.gserviceaccount.com", PrivateKey: pemKey},
	}

	target, err := g.UploadURL(context.Background(), testKey, "image/jpeg", 100, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "storage.googleapis.com" || u.Path != "/test-bucket/"+testKey {
		t.Errorf("url: %s", target.URL)
	}
	if q.Get("X-Goog-Algorithm") != "GOOG4-RSA-SHA256" || q.Get("X-Goog-Signature") == "" ||
		(q.Get("X-Goog-Expires") != "900" && q.Get("X-Goog-Expires") != "899") || !strings.Contains(q.Get("X-Goog-SignedHeaders"), "content-type") {
		t.Errorf("signed query: %v", q)
	}
	if !target.ExpiresAt.Equal(now.Add(15*time.Minute)) || target.Headers["Content-Type"] != "image/jpeg" {
		t.Errorf("target: %+v", target)
	}

	if got := g.PublicURL(testKey); got != "https://storage.googleapis.com/test-bucket/"+testKey {
		t.Errorf("PublicURL: %s", got)
	}
}

func TestLocalRead(t *testing.T) {
	l := newTestLocal(t)
	ctx := context.Background()
	if _, err := l.Read(ctx, testKey, 100); err != ErrNotFound {
		t.Fatalf("Read before upload: got %v, want ErrNotFound", err)
	}
	target, _ := l.UploadURL(ctx, testKey, "image/jpeg", 100, time.Minute)
	if code := put(l, target.URL, "image/jpeg", "jpeg-bytes"); code != http.StatusOK {
		t.Fatalf("PUT: got %d", code)
	}
	b, err := l.Read(ctx, testKey, 100)
	if err != nil || string(b) != "jpeg-bytes" {
		t.Fatalf("Read: %q %v", b, err)
	}
	if _, err := l.Read(ctx, testKey, 3); err != ErrTooLarge {
		t.Errorf("Read over limit: got %v, want ErrTooLarge", err)
	}
	if _, err := l.Read(ctx, "../secret.txt", 100); err != ErrNotFound {
		t.Errorf("Read odd key: got %v, want ErrNotFound", err)
	}
}

func TestLocalCopy(t *testing.T) {
	l, err := NewLocal(t.TempDir(), "http://localhost:8080")
	if err != nil {
		t.Fatal(err)
	}
	src := "media/11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222.jpg"
	dst := "media/33333333-3333-3333-3333-333333333333/44444444-4444-4444-4444-444444444444.jpg"
	if err := l.Copy(context.Background(), src, dst); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing src: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(l.path(src)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.path(src), []byte("photo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := l.Copy(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	b, err := l.Read(context.Background(), dst, 100)
	if err != nil || string(b) != "photo" {
		t.Errorf("copied = %q %v", b, err)
	}
	if err := l.Copy(context.Background(), "../etc/passwd", dst); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad key: %v", err)
	}
}
