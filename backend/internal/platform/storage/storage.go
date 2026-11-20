// Package storage は写真・動画のファイルを置く場所（docs/api-design.md 4.3）。
// 業務のことは知らない。「書き込み用の URL を出す」「ファイルがあるか確かめる」「表示用の URL を作る」
// 「中身を読む」（AI の下書きで写真を Gemini に渡すため）の 4 つだけ。
//
// 実装は 2 つ：
//   - Local：手元の開発用。ファイルは backend/.local-media/ に置き、Go のサーバー自身が受け取り・配る
//   - GCS：本番用。Cloud Storage の署名付き URL（V4）で、ブラウザから直接アップロードする
//
// どちらを使うかは環境変数 STORAGE_BACKEND で選ぶ（main.go）。
package storage

import (
	"context"
	"errors"
	"regexp"
	"time"
)

// ErrNotFound は「その場所にファイルがない」こと（まだアップロードされていない）。
var ErrNotFound = errors.New("object not found")

// ErrTooLarge は Read で読もうとしたファイルが上限より大きいこと。
var ErrTooLarge = errors.New("object too large")

// UploadTarget はブラウザがファイルを送る先。
type UploadTarget struct {
	URL       string            // この URL に PUT で送る
	Headers   map[string]string // PUT のときに必ず付けるヘッダー（Content-Type など）
	ExpiresAt time.Time         // この時刻を過ぎると URL は使えない
}

// ObjectInfo はアップロード済みのファイルの情報。
type ObjectInfo struct {
	Size int64 // バイト数
}

// Storage は item モジュールなどが使う「ファイル置き場」。テストでは偽物に差し替える。
type Storage interface {
	// UploadURL は key に 1 回分のファイルを書き込める、期限つきの URL を作る。
	// contentType と違う種類・maxBytes より大きいファイルは受け付けない（GCS は Content-Type だけを確かめる。
	// 大きさは complete のときに Stat で確かめる）。
	UploadURL(ctx context.Context, key, contentType string, maxBytes int64, ttl time.Duration) (UploadTarget, error)
	// Stat はファイルがあるか確かめる。なければ ErrNotFound。
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// PublicURL は画面に表示するための URL（誰でも読める）。
	PublicURL(key string) string
	// Read はファイルの中身を読む。なければ ErrNotFound、maxBytes より大きければ ErrTooLarge。
	// 中身をまるごとメモリに読むので、写真（10MB まで）にだけ使う。
	Read(ctx context.Context, key string, maxBytes int64) ([]byte, error)
}

// keyPattern は、このアプリが作る保存場所の形（media/{ownerId}/{mediaId}.{拡張子}）。
// デモ用の写真・動画（db/seed/demo。demo/{英小文字・数字・ハイフン}.jpg / .mp4）も受け付ける。
// Local では URL の一部をそのままファイルの場所に使うので、この形以外（../ など）は必ず断る。
var keyPattern = regexp.MustCompile(`^(media/[0-9a-f-]{36}/[0-9a-f-]{36}\.(jpg|png|webp|mp4|mov|webm)|demo/[a-z0-9-]{1,60}\.(jpg|mp4))$`)

// ValidKey は key がこのアプリの作る形かどうか。
func ValidKey(key string) bool {
	return keyPattern.MatchString(key)
}

// Copier はファイルを同じ置き場の中で写すもの（Local・GCS が満たす。テストの偽物は満たさなくてよい）。
// ワンタップ再出品（このアプリで買った服をもう一度出品する）で、元の商品の写真を新しい持ち主の場所に写すのに使う。
// 同じファイルを 2 つの商品で共有しないのは、item_media.storage_path が UNIQUE で、片方の商品を消したときに
// もう片方の写真まで消える心配をなくすため（写真は小さく、GCS の中の写しはサーバーを通らない）。
type Copier interface {
	// Copy は srcKey のファイルを dstKey に写す。srcKey がなければ ErrNotFound。
	Copy(ctx context.Context, srcKey, dstKey string) error
}
