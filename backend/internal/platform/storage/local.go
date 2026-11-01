package storage

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Local は手元の開発用のファイル置き場。Cloud Storage の代わりに、Go のサーバー自身がファイルを受け取って配る。
//
//	書き込み：PUT /api/dev-media/{key}?ct=...&max=...&exp=...&sig=...（UploadURL が作った URL だけが通る）
//	読み出し：GET /api/dev-media/{key}
//
// sig は「key・Content-Type・大きさの上限・期限」に、起動のたびにランダムに作る秘密の鍵で付けた署名（HMAC-SHA256）。
// URL の一部を書きかえると署名が合わなくなるので、誰でも好きな場所に書き込めるわけではない。
// サーバーを再起動すると鍵が変わり、それまでに出した URL は使えなくなる（開発用なので問題ない）。
//
// 注意：Cloud Run では使わない（ファイルはインスタンスが止まると消え、複数台で共有もされない）。main.go で止める。
type Local struct {
	dir     string // ファイルを置くフォルダ（backend/.local-media）
	baseURL string // このサーバーの URL（例：http://localhost:8080）
	secret  []byte
	now     func() time.Time
}

// localPathPrefix は Local の書き込み・読み出しの URL の頭の部分（main.go のルーティングと同じ）。
const localPathPrefix = "/api/dev-media/"

// NewLocal はフォルダを作り、署名用の鍵をランダムに作る。
func NewLocal(dir, baseURL string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create local media dir: %w", err)
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate local media secret: %w", err)
	}
	return &Local{dir: dir, baseURL: strings.TrimRight(baseURL, "/"), secret: secret, now: time.Now}, nil
}

func (l *Local) UploadURL(_ context.Context, key, contentType string, maxBytes int64, ttl time.Duration) (UploadTarget, error) {
	if !ValidKey(key) {
		return UploadTarget{}, fmt.Errorf("invalid storage key %q", key)
	}
	exp := l.now().Add(ttl).Truncate(time.Second)
	q := url.Values{}
	q.Set("ct", contentType)
	q.Set("max", strconv.FormatInt(maxBytes, 10))
	q.Set("exp", strconv.FormatInt(exp.Unix(), 10))
	q.Set("sig", l.sign(key, contentType, maxBytes, exp.Unix()))
	return UploadTarget{
		URL:       l.baseURL + localPathPrefix + key + "?" + q.Encode(),
		Headers:   map[string]string{"Content-Type": contentType},
		ExpiresAt: exp.UTC(),
	}, nil
}

func (l *Local) Stat(_ context.Context, key string) (ObjectInfo, error) {
	if !ValidKey(key) {
		return ObjectInfo{}, ErrNotFound
	}
	fi, err := os.Stat(l.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return ObjectInfo{}, ErrNotFound
	}
	if err != nil {
		return ObjectInfo{}, err
	}
	return ObjectInfo{Size: fi.Size()}, nil
}

func (l *Local) Read(_ context.Context, key string, maxBytes int64) ([]byte, error) {
	if !ValidKey(key) {
		return nil, ErrNotFound
	}
	f, err := os.Open(l.path(key))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, maxBytes)
}

// readLimited は r を最大 maxBytes まで読む。それより長ければ ErrTooLarge。
func readLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1)) // 1 バイト多く読めたら「大きすぎる」とわかる
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, ErrTooLarge
	}
	return b, nil
}

func (l *Local) PublicURL(key string) string {
	return l.baseURL + localPathPrefix + key
}

// sign は署名を作る。項目の区切りに改行を使い、「key の終わりと Content-Type の始まり」を取りちがえないようにする。
func (l *Local) sign(key, contentType string, maxBytes, exp int64) string {
	mac := hmac.New(sha256.New, l.secret)
	fmt.Fprintf(mac, "%s\n%s\n%d\n%d", key, contentType, maxBytes, exp)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// errBadUpload は署名・期限・Content-Type・大きさのどれかが合わないこと（理由は利用者に細かく見せない）。
var errBadUpload = errors.New("bad upload request")

// verify は PUT の URL とヘッダーが UploadURL の作ったものと合うかを確かめ、大きさの上限を返す。
func (l *Local) verify(key string, q url.Values, contentType string) (int64, error) {
	if !ValidKey(key) {
		return 0, errBadUpload
	}
	maxBytes, err1 := strconv.ParseInt(q.Get("max"), 10, 64)
	exp, err2 := strconv.ParseInt(q.Get("exp"), 10, 64)
	if err1 != nil || err2 != nil || maxBytes <= 0 {
		return 0, errBadUpload
	}
	want := l.sign(key, q.Get("ct"), maxBytes, exp)
	// 署名の比べ方で時間差が出ないように、hmac.Equal で比べる
	if !hmac.Equal([]byte(want), []byte(q.Get("sig"))) {
		return 0, errBadUpload
	}
	if l.now().Unix() > exp {
		return 0, errBadUpload
	}
	if contentType != q.Get("ct") {
		return 0, errBadUpload
	}
	return maxBytes, nil
}

// HandlePut は PUT /api/dev-media/{key...}。署名つき URL でだけファイルを受け取る。
func (l *Local) HandlePut(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	maxBytes, err := l.verify(key, r.URL.Query(), r.Header.Get("Content-Type"))
	if err != nil {
		http.Error(w, "upload url is invalid or expired", http.StatusForbidden)
		return
	}
	if r.ContentLength > maxBytes {
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	}

	dst := l.path(key)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		slog.Error("local media mkdir", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// 途中で切れたファイルが残らないように、一時ファイルに書いてから名前を変える
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		slog.Error("local media create temp", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer os.Remove(tmp.Name()) // 名前を変えたあとは何もしない

	_, copyErr := io.Copy(tmp, http.MaxBytesReader(w, r.Body, maxBytes))
	closeErr := tmp.Close()
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(copyErr, &tooLarge):
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
		return
	case copyErr != nil || closeErr != nil:
		slog.Error("local media write", "err", errors.Join(copyErr, closeErr))
		http.Error(w, "upload failed", http.StatusBadRequest)
		return
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		slog.Error("local media rename", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// HandleGet は GET /api/dev-media/{key...}。保存したファイルを誰でも読めるように返す（本番の「公開読み取り」と同じ）。
func (l *Local) HandleGet(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !ValidKey(key) {
		http.NotFound(w, r)
		return
	}
	// ブラウザが中身から種類を推測して、画像を HTML として開いたりしないようにする
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, l.path(key))
}

// path は key をフォルダの中の場所にする。key は ValidKey で形を確かめたものだけが来る。
func (l *Local) path(key string) string {
	return filepath.Join(l.dir, filepath.FromSlash(key))
}

// Copy はフォルダの中でファイルを写す（Copier）。
func (l *Local) Copy(_ context.Context, srcKey, dstKey string) error {
	if !ValidKey(srcKey) || !ValidKey(dstKey) {
		return ErrNotFound
	}
	src, err := os.Open(l.path(srcKey))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(filepath.Dir(l.path(dstKey)), 0o755); err != nil {
		return err
	}
	dst, err := os.Create(l.path(dstKey))
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
