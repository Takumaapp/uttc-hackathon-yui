package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	gcs "cloud.google.com/go/storage"
)

// GCS は本番用のファイル置き場（Cloud Storage）。
//
// ※ 本物の Cloud Storage では まだ一度も動かしていない（この PR ではクラウドの準備をしていないため）。
// 単体テストで確かめているのは「URL の形」と「署名の入れ方」だけ。デプロイの前に、次の準備と動作確認が必要：
//   - バケットを作り、読み取りを公開にする（allUsers に「Storage オブジェクト閲覧者」）
//   - バケットの CORS 設定で、画面のドメインからの PUT（Content-Type ヘッダーつき）を許可する
//   - Cloud Run の実行用サービスアカウントに、バケットへの書き込み権限と
//     「サービス アカウント トークン作成者」（自分自身への署名。署名付き URL を作るのに必要）を付ける
//
// 署名付き URL は、Cloud Run 上では鍵ファイルなしで作れる（ライブラリが IAM の signBlob を呼んで署名する）。
type GCS struct {
	bucket string
	client *gcs.Client
	now    func() time.Time

	// testSign はテストで「鍵ファイルを使って署名する」ためのもの。本番では nil（ライブラリに任せる）。
	testSign *gcs.SignedURLOptions
}

// NewGCS は Cloud Storage のクライアントを作る。認証は Cloud Run のサービスアカウント
// （手元なら gcloud auth application-default login）を使う。
func NewGCS(ctx context.Context, bucket string) (*GCS, error) {
	if bucket == "" {
		return nil, errors.New("GCS_BUCKET is required when STORAGE_BACKEND=gcs")
	}
	client, err := gcs.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("create storage client: %w", err)
	}
	return &GCS{bucket: bucket, client: client, now: time.Now}, nil
}

func (g *GCS) UploadURL(_ context.Context, key, contentType string, _ int64, ttl time.Duration) (UploadTarget, error) {
	if !ValidKey(key) {
		return UploadTarget{}, fmt.Errorf("invalid storage key %q", key)
	}
	// 大きさの上限は署名に入れていない（x-goog-content-length-range はブラウザから付けにくいため）。
	// その代わり、complete のときに Stat で大きさを確かめ、上限を超えていたら受け付けない（item usecase）。
	opts := g.signOptions(contentType, ttl)
	var (
		u   string
		err error
	)
	if g.testSign != nil {
		u, err = gcs.SignedURL(g.bucket, key, opts)
	} else {
		u, err = g.client.Bucket(g.bucket).SignedURL(key, opts)
	}
	if err != nil {
		return UploadTarget{}, fmt.Errorf("sign upload url: %w", err)
	}
	return UploadTarget{
		URL:       u,
		Headers:   map[string]string{"Content-Type": contentType},
		ExpiresAt: opts.Expires.UTC(),
	}, nil
}

// signOptions は「PUT だけ・この Content-Type だけ・期限つき」の V4 署名の設定を作る。
func (g *GCS) signOptions(contentType string, ttl time.Duration) *gcs.SignedURLOptions {
	opts := &gcs.SignedURLOptions{
		Scheme:      gcs.SigningSchemeV4,
		Method:      "PUT",
		ContentType: contentType, // 署名に入るので、ほかの種類のファイルは送れない
		Expires:     g.now().Add(ttl).Truncate(time.Second),
	}
	if g.testSign != nil {
		opts.GoogleAccessID = g.testSign.GoogleAccessID
		opts.PrivateKey = g.testSign.PrivateKey
	}
	return opts
}

func (g *GCS) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	attrs, err := g.client.Bucket(g.bucket).Object(key).Attrs(ctx)
	if errors.Is(err, gcs.ErrObjectNotExist) {
		return ObjectInfo{}, ErrNotFound
	}
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("stat object: %w", err)
	}
	return ObjectInfo{Size: attrs.Size}, nil
}

// Read はバケットからファイルを読む（AI の下書きで写真を Gemini に渡すため）。
// ※ 本物の Cloud Storage ではまだ試していない（実行用サービスアカウントにバケットの読み取り権限が必要）。
func (g *GCS) Read(ctx context.Context, key string, maxBytes int64) ([]byte, error) {
	r, err := g.client.Bucket(g.bucket).Object(key).NewReader(ctx)
	if errors.Is(err, gcs.ErrObjectNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open object: %w", err)
	}
	defer r.Close()
	return readLimited(r, maxBytes)
}

// PublicURL は公開読み取りのバケットの普通の URL（署名なし。api-design.md 4.3）。
func (g *GCS) PublicURL(key string) string {
	return "https://storage.googleapis.com/" + g.bucket + "/" + (&url.URL{Path: key}).EscapedPath()
}

// GSURI は gs://バケット/場所 の形の住所（動画を Gemini に渡すため。Go はダウンロードしない）。
// Vertex AI がこの住所からファイルを読む（バケットは読み取りが公開なので、追加の権限はいらない）。
// Local にはこのメソッドがない（ai モジュールは「GSURI があるか」で、場所を渡すか中身を渡すかを決める）。
func (g *GCS) GSURI(key string) string {
	return "gs://" + g.bucket + "/" + key
}

// Copy はバケットの中でファイルを写す（Copier。GCS のサーバーの中で写すので、Cloud Run はファイルを読まない）。
// ※ 本物の Cloud Storage ではまだ試していない。実行用サービスアカウントのバケットの roles/storage.objectAdmin
// （読み取り・作成）で足りるはず。
func (g *GCS) Copy(ctx context.Context, srcKey, dstKey string) error {
	if !ValidKey(srcKey) || !ValidKey(dstKey) {
		return ErrNotFound
	}
	b := g.client.Bucket(g.bucket)
	_, err := b.Object(dstKey).CopierFrom(b.Object(srcKey)).Run(ctx)
	if errors.Is(err, gcs.ErrObjectNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("copy object: %w", err)
	}
	return nil
}
