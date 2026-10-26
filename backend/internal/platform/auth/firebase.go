// Package auth は「このリクエストは誰からか」を確かめる道具。
// Firebase の ID トークンを確かめ、本人の Firebase uid を context に入れる（docs/api-design.md 1 章）。
// users テーブルのことは知らない（uid → アプリのユーザーを探すのは user モジュールの仕事）。
package auth

import (
	"context"
	"errors"
	"fmt"
	"os"

	firebase "firebase.google.com/go/v4"
	fbauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

// Identity はトークンから分かった「誰か」。
type Identity struct {
	UID   string // Firebase の uid（users.firebase_uid と同じ値）
	Email string // メールアドレス。電話番号ログインなどでは空のこともある
}

// ErrInvalidToken は「トークンが偽物・期限切れ・形がおかしい」こと（→ 401）。
// それ以外のエラー（Google の公開鍵を取りに行けなかった等）はサーバー側の問題として 500 にする。
var ErrInvalidToken = errors.New("invalid id token")

// Verifier は ID トークンを確かめるもの。テストでは偽物（fake）に差し替える。
type Verifier interface {
	Verify(ctx context.Context, idToken string) (Identity, error)
}

// FirebaseVerifier は公式ライブラリ（firebase.google.com/go/v4）の VerifyIDToken で確かめる。
//
// option.WithoutAuthentication() を使う理由：ID トークンの確認に必要なのは
// 「Google が公開している鍵（securetoken の公開証明書）」と「プロジェクト ID」だけで、
// こちらから Google にログインする（サービスアカウントの鍵や gcloud の設定）必要がない。
// そのため手元でも `gcloud auth application-default login` なしで動く。
// 公式ライブラリは iss（https://securetoken.google.com/<プロジェクトID>）・aud（プロジェクトID）・
// exp / iat・sub（uid）が空でないこと・署名を確かめ、公開鍵のキャッシュもしてくれるので、自分で JWT を
// 確かめるより間違いが少ない。
//
// 注意：VerifyIDTokenAndCheckRevoked（ログアウト済み・無効化したユーザーの確認）は Google への
// 問い合わせに認証が必要なので、この設定では使えない。必要になったら Cloud Run のサービスアカウントで
// 認証する形に変える。
type FirebaseVerifier struct {
	client *fbauth.Client
}

// NewFirebaseVerifier はプロジェクト ID を指定して Verifier を作る。
func NewFirebaseVerifier(ctx context.Context, projectID string) (*FirebaseVerifier, error) {
	if projectID == "" {
		return nil, errors.New("firebase project id is empty")
	}
	// FIREBASE_AUTH_EMULATOR_HOST があると、公式ライブラリは署名の確認を飛ばしてしまう（エミュレーター用）。
	// 本番で間違って設定されると誰でもログインできてしまうので、このアプリでは起動を止める。
	if os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != "" {
		return nil, errors.New("FIREBASE_AUTH_EMULATOR_HOST is set; the auth emulator is not supported")
	}

	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID}, option.WithoutAuthentication())
	if err != nil {
		return nil, fmt.Errorf("init firebase app: %w", err)
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("init firebase auth: %w", err)
	}
	return &FirebaseVerifier{client: client}, nil
}

func (v *FirebaseVerifier) Verify(ctx context.Context, idToken string) (Identity, error) {
	tok, err := v.client.VerifyIDToken(ctx, idToken)
	if err != nil {
		if fbauth.IsIDTokenInvalid(err) {
			return Identity{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
		}
		// 公開鍵の取得に失敗したときなど。利用者のせいではないので 500 にする
		return Identity{}, fmt.Errorf("verify id token: %w", err)
	}
	if tok.UID == "" {
		return Identity{}, ErrInvalidToken
	}

	id := Identity{UID: tok.UID}
	if email, ok := tok.Claims["email"].(string); ok {
		id.Email = email
	}
	return id, nil
}
