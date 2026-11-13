# API 設計書：需要が見えるフリマ

最終更新：2026-11-03（受け取り評価の催促 4.9。その前：2026-10-31 公開の「質問・コメント」4.13 を追加。その前：動画で出品の同期 API／動画フィード `GET /feed/videos`） ／ 関連：`docs/db-design.md`、`docs/architecture.md`

---

## 0. 共通のきまり

| 項目 | きまり |
| --- | --- |
| ベース URL | 本番 `https://<Cloud Run の URL>/api`、手元 `http://localhost:8080/api` |
| 形式 | リクエストもレスポンスも JSON（`Content-Type: application/json`）。キーは camelCase |
| 認証 | `Authorization: Bearer <Firebase の ID トークン>`（1 章） |
| ID | UUID の文字列 |
| 時刻 | ISO 8601 の UTC（例：`"2026-10-26T03:00:00Z"`）。日本時間への変換は画面側 |
| お金 | 整数（円） |
| 一覧の続き | `?limit=20&cursor=<前回の nextCursor>`。レスポンスは `{ "items": [...], "nextCursor": "..." }`、最後なら `nextCursor: null` |
| CORS | Vercel のドメイン（本番・プレビュー）と `http://localhost:5173` だけ許可 |

### エラーの形（全 API 共通）

```json
{ "error": { "code": "VALIDATION_ERROR", "message": "価格は300円以上にしてください", "fields": { "price": "min_300" } } }
```

| HTTP | code | いつ |
| --- | --- | --- |
| 400 | `VALIDATION_ERROR` | 入力がおかしい（`fields` にどの項目か） |
| 401 | `UNAUTHENTICATED` | トークンがない・期限切れ・偽物 |
| 403 | `USER_NOT_REGISTERED` | Firebase にはログインしたが、まだ `POST /auth/register` していない |
| 403 | `FORBIDDEN` | 権限がない（他人の商品を編集など） |
| 404 | `NOT_FOUND` | 見つからない（他人の非公開データも 404 にして存在を隠す） |
| 409 | `CONFLICT` | 状態が合わない（売り切れを買う、二重発送など）。`code` はより具体的な名前にすることもある |
| 429 | `RATE_LIMITED` | AI API の使いすぎ・コメントの書きすぎ（1 人 1 時間 20 件） |
| 422 | `COMMENT_REJECTED` | 公開の「質問・コメント」を投稿の前のチェックで止めた（`message` はそのまま画面に出せる文、`fields.body` に理由。4.13） |
| 429 | `DAILY_LIMIT_REACHED` | アプリ全体の 1 日の回数の上限（公式の情報の検索・新品の参考価格の検索） |
| 502 | `AI_UNAVAILABLE` | Gemini が失敗・時間切れ |
| 500 | `INTERNAL` | サーバーのバグ（中身は返さずログにだけ出す） |

以下、各 API の「エラー」には、上の 401・500 以外で特に起きるものだけ書きます。

### よく出てくる JSON の形

**UserPublic**（他人から見えるプロフィール。身長・性別は**出さない**）

```json
{ "id": "u-1", "displayName": "たくま", "avatarUrl": null, "bio": "",
  "reviewSummary": { "good": 12, "normal": 1, "bad": 0 } }
```

**ItemSummary**（一覧用）

```json
{ "id": "i-1", "title": "黒のテーラードジャケット", "price": 4800, "status": "listed",
  "thumbnailUrl": "https://storage.googleapis.com/<bucket>/media/u-1/m-1.jpg",
  "hasVideo": true, "likeCount": 3, "likedByMe": false, "savedByMe": false, "listedAt": "2026-10-26T03:00:00Z" }
```

`likedByMe`・`savedByMe` は見ている人がいいね・保存しているか（未ログインなら false。需要の PR で追加）。

**ItemDetail**（詳細用。ItemSummary に足したもの）

```json
{ "id": "i-1", "title": "黒のテーラードジャケット", "description": "2回着用しました。",
  "status": "listed", "price": 4800,
  "category": { "code": "jacket", "nameJa": "ジャケット" },
  "color": { "code": "black", "nameJa": "ブラック" },
  "brand": "UNITED ARROWS", "sizeLabel": "M", "condition": 3,
  "genderTarget": "mens", "fitHeight": { "min": 165, "max": 175, "source": "ai" },
  "shippingMethod": "anonymous_small",
  "media": [
    { "id": "m-1", "type": "photo", "url": "https://...", "position": 0 },
    { "id": "m-9", "type": "video", "url": "https://...", "thumbnailUrl": "https://...", "durationSec": 42, "position": 1 }
  ],
  "seller": { "id": "u-1", "displayName": "たくま", "avatarUrl": null, "reviewSummary": { "good": 12, "normal": 1, "bad": 0 } },
  "likeCount": 3, "likedByMe": false, "savedByMe": false, "isMine": false, "transactionId": null,
  "listedAt": "2026-10-26T03:00:00Z" }
```

**DemandGenre**（需要の 1 行。人数は 3 人未満なら隠す）

```json
{ "rank": 1, "previousRank": 3,
  "category": { "code": "jacket", "nameJa": "ジャケット" },
  "color": { "code": "black", "nameJa": "ブラック" },
  "heightBucket": 170, "genderTarget": "mens",
  "label": "ブラック／ジャケット／170cm前後／メンズ",
  "peopleCount": 12, "peopleLabel": "12人",
  "budgetCenter": 5000, "conditionMin": 3 }
```

3 人未満のとき：`"peopleCount": null, "peopleLabel": "少数", "budgetCenter": null`。この置きかえは demand usecase の 1 か所だけで行います。

---

## 1. 認証のしかた（採用：Firebase Authentication）

**Firebase Authentication を使い、Go では ID トークンを確かめるだけにします。** 自分で JWT を作る方式だと、パスワードのハッシュ化・トークンの期限と更新・パスワード再設定メール・Google ログインなどを全部自分で正しく作る必要があり、1 つでも間違えるとそのまま穴になります。Firebase なら、ログイン画面の仕組みは React 側の Firebase SDK が持ち、Go 側は公式ライブラリ（`firebase.google.com/go/v4` の `VerifyIDToken`）で「このトークンは本物か・誰のものか」を確かめる数行だけで済みます。Cloud Run と同じ Google Cloud のプロジェクトで使え、無料枠で足り、Vercel（別ドメイン）からでも `Authorization` ヘッダーで送るだけなので Cookie のドメイン問題も起きません。初心者が限られた時間で「安全なログイン」を作る方法として、いちばん事故が少ない選択です。

流れ：

1. React：Firebase SDK でメール＋パスワード（または Google）でログイン → `getIdToken()` で ID トークンを取る（1 時間で切れるが SDK が自動で更新）。
2. React：毎回 `Authorization: Bearer <IDトークン>` をつけて API を呼ぶ。
3. Go：認証ミドルウェア（`internal/platform/auth`）がトークンを確かめ → Firebase の uid（とメールアドレス）を `context` に入れる。`firebase_uid` で `users` を探すのは各 API の側（いまは user モジュール）。`platform` は業務のテーブルを知らない決まりのため。
4. 初回だけ `users` に行がないので `GET /users/me` が `403 USER_NOT_REGISTERED` → 画面が初期設定画面を出す → `POST /auth/register`（表示名）→ `PATCH /users/me`（身長・性別）。

匿名ログイン（ゲスト）：画面の「ゲストで試す」は `signInAnonymously` で得た ID トークンを同じように送る。トークンには `email` がなく `firebase.sign_in_provider` が `anonymous` になるが、Go 側はメールもプロバイダも要求しない（uid だけを使う）ので **API は変わらない**。画面が初回の `403 USER_NOT_REGISTERED` を受けたら、表示名「ゲスト＋数字 4 桁」で `POST /auth/register` し、`PATCH /users/me` で身長 170・性別 `unspecified` を送って初期設定を終える。あとから Google・メールをひも付けても uid は変わらないので、データはそのまま残る。

ミドルウェアは 2 種類（2 章の「認証」列）：

| 列 | ミドルウェア | トークンなし | トークンがおかしい（期限切れ・偽物・形が違う） |
| --- | --- | --- | --- |
| ○ | `RequireAuth` | 401 `UNAUTHENTICATED` | 401 `UNAUTHENTICATED` |
| △ | `OptionalAuth` | 未ログインとして続ける | 401 `UNAUTHENTICATED`（黙って未ログイン扱いにすると、画面が期限切れに気づけないため） |

- Go 側は `firebase.google.com/go/v4` の `VerifyIDToken` を `option.WithoutAuthentication()` で使う。確認に要るのは Google の公開鍵とプロジェクト ID（環境変数 `FIREBASE_PROJECT_ID`）だけなので、鍵ファイルや `gcloud auth` はいらない。
- Google の公開鍵を取りに行けないなど、サーバー側の理由で確かめられないときは 401 ではなく 500 `INTERNAL`。

ログアウトは React 側で Firebase SDK の `signOut()` を呼ぶだけ（API はいらない）。

### JSON の入力の共通ルール

- 知らない項目は 400 `VALIDATION_ERROR`（`fields` に `"項目名": "unknown_field"`）。項目名の書き間違いに早く気づくため。
- 型が違う（`"heightCm": "170"` など）は `"invalid_type"`、JSON として読めないときは `"body": "invalid_json"`。
- 空のボディは `{}` とみなす。

---

## 2. エンドポイント一覧

「認証」列：○ = 必須、△ = なくても使えるがあると中身が変わる、× = 不要。
「需要ログ」列：★ = `search_events` に記録する（詳細は 3 章）。

| グループ | メソッド・パス | 認証 | 需要ログ |
| --- | --- | --- | --- |
| ヘルスチェック | `GET /health` | × | |
| 出品の分析 | `GET /users/me/insights`、`GET /items/{itemId}/insights`（4.17） | ○ | |
| 認証 | `POST /auth/register` | ○ | |
| 自分 | `GET /users/me` | ○ | |
| | `PATCH /users/me` | ○ | |
| | `PATCH /users/me/settings` | ○ | |
| ユーザー | `GET /users/{userId}` | △ | |
| | `GET /users/{userId}/items` | △ | |
| | `GET /users/{userId}/reviews` | △ | |
| マスタ | `GET /categories`、`GET /colors`、`GET /materials` | × | |
| メディア | `POST /media/upload-urls` | ○ | |
| | `POST /media/{mediaId}/complete` | ○ | |
| 商品 | `POST /items` | ○ | |
| | `GET /items`（検索・一覧） | △ | ★ filtered_search / zero_result |
| | `GET /items/{itemId}` | △ | ★ view |
| | `GET /items/{itemId}/recommendations`（おすすめ。2026-11-02） | △ | |
| | `GET /items/similar-search`（0 件のときの似た商品。2026-11-02） | △ | |
| | `PATCH /items/{itemId}` | ○ | |
| | `DELETE /items/{itemId}` | ○ | |
| | `GET /users/me/items` | ○ | |
| | `GET /items/{itemId}/demand` | ○（出品者のみ） | |
| | `GET /feed/from-my-searches` | ○ | |
| | `GET /feed/videos`（動画フィード） | △ | |
| | `POST /items/{itemId}/views`（フィードで見た。閲覧数だけ） | ○ | |
| いいね | `PUT /items/{itemId}/like` | ○ | ★ like |
| | `DELETE /items/{itemId}/like` | ○ | |
| | `GET /users/me/likes` | ○ | |
| 商品の保存（需要の PR で追加） | `PUT /items/{itemId}/save` | ○ | ★ item_save |
| | `DELETE /items/{itemId}/save` | ○ | |
| | `GET /users/me/saved-items` | ○ | |
| 保存した検索 | `GET /users/me/saved-searches` | ○ | |
| | `POST /users/me/saved-searches` | ○ | ★ save |
| | `PATCH /users/me/saved-searches/{id}` | ○ | |
| | `DELETE /users/me/saved-searches/{id}` | ○ | |
| 需要 | `GET /demand/rankings` | △ | |
| | `GET /demand/map?dim=&gender=`（需要マップ。2026-11-01 追記） | △ | |
| | `GET /users/me/likely-items` | ○ | |
| 通知 | `GET /notifications` | ○ | |
| | `GET /notifications/unread-count` | ○ | |
| | `POST /notifications/read`（ids か all） | ○ | |
| 取引 | `POST /items/{itemId}/purchase`（承認済みの値下げ交渉があれば、その値段で買う。4.18） | ○ | |
| 値下げ交渉（4.18。016） | `POST /items/{itemId}/offers`、`GET /items/{itemId}/offers/mine` | ○ | ★ price_offer（POST） |
| | `GET /items/{itemId}/offers`（出品者だけ）、`GET /users/me/offers/received` | ○ | |
| | `GET /offers/{offerId}`、`POST /offers/{offerId}/approve`、`POST /offers/{offerId}/decline` | ○ | |
| 探している人へのオファー（4.19。018） | `GET /items/{itemId}/seeker-offers`（送る前の画面と履歴）、`POST /items/{itemId}/seeker-offers`（送る） | ○（出品者のみ） | |
| 取引 | `GET /users/me/balance` | ○ | 売上金と出入りの履歴（015） |
| | `GET /users/me/transactions` | ○ | |
| | `GET /transactions/{txId}` | ○ | |
| | `POST /transactions/{txId}/ship`（運送会社・追跡番号は任意） | ○ | |
| | `PUT /transactions/{txId}/tracking`（出品者だけ。014） | ○ | |
| | `POST /transactions/{txId}/remind-receive`（出品者だけ。受け取り評価のお願い。017） | ○ | |
| | `POST /transactions/{txId}/receive` | ○ | |
| | `POST /transactions/{txId}/seller-review` | ○ | |
| DM | `POST /items/{itemId}/dm-threads` | ○ | |
| | `GET /users/me/dm-threads` | ○ | |
| | `GET /dm-threads/{threadId}`（追加） | ○ | |
| | `GET /dm-threads/{threadId}/messages` | ○ | |
| | `POST /dm-threads/{threadId}/messages` | ○ | |
| | `POST /dm-threads/{threadId}/read` | ○ | |
| 質問・コメント（公開。4.13） | `GET /items/{itemId}/comments` | △ | |
| | `POST /items/{itemId}/comments` | ○ | ★ comment |
| | `DELETE /comments/{commentId}` | ○ | |
| | `POST /comments/{commentId}/report` | ○ | |
| | `PUT /comments/{commentId}/like`・`DELETE /comments/{commentId}/like` | ○ | （記録しない） |
| AI | `POST /ai/listing-drafts/photos` | ○ | |
| | `POST /ai/listing-drafts/video` | ○ | |
| | `GET /ai/jobs/{jobId}`（作らない。動画の下書きを同期にしたため） | ○ | |
| | `POST /ai/normalize-search` | ○ | |
| | `POST /ai/voice-search` | ○ | 声で探す（短い音声 → 文字起こしと絞り込み条件。音声は保存しない） |
| | `POST /ai/official-info`（公式の情報を調べる） | ○ | |
| | `POST /ai/reference-price`（新品の参考価格を調べる） | ○ | |
| 内部ジョブ | `POST /internal/jobs/refresh-demand` | Cloud Scheduler | |
| | `POST /internal/jobs/send-demand-digest` | Cloud Scheduler | |
| | `POST /internal/jobs/cleanup` | Cloud Scheduler | |

---

## 3. どの API が需要ログ（search_events）を記録するか

| API | event_type | 記録する条件 | 記録しない場合 |
| --- | --- | --- | --- |
| `GET /items` | `zero_result`（重み 3） | ログイン中 ＋ 何か条件（キーワードか絞り込み）がある ＋ 結果 0 件 | 未ログイン、条件なし（ただの新着一覧）、2 ページ目以降（`cursor` あり） |
| `GET /items` | `filtered_search`（重み 2） | 同上で結果 1 件以上 | 同上 |
| `POST /users/me/saved-searches` | `save`（重み 3） | 保存に成功したとき | |
| `PUT /items/{id}/like` | `like`（重み 2） | 新しくいいねしたとき | すでにいいね済み、自分の商品、フィードからの 1 回きりのいいね（下） |
| `PUT /items/{id}/save` | `item_save`（重み 3） | 新しく保存したとき（需要の PR で追加） | すでに保存済み、自分の商品、フィードからの 1 回きりの保存 |
| `GET /items/{id}` | `view`（重み 1） | ログイン中、他人の商品、**同じ人・同じ商品で 1 日（日本時間）1 回** | 自分の商品、未ログイン、その日 2 回目以降 |
| `POST /items/{itemId}/offers` | `price_offer`（重み 4。016） | 値下げ交渉を出したとき（出し直しも。同じ人は 1 人と数える）。商品詳細からの行動として、その商品のジャンルで記録 | 「需要に含めない」の人、提案が検査で止まったとき |
| `POST /items/{id}/comments` | `comment`（重み 2。010） | 出品者以外の、いちばん上の段の質問を書けたとき（フィードからでもそのまま数える。打って書くもので偶然ではないため） | 出品者の書き込み、返信、チェックで止めた投稿 |

- どの行動も「需要に含めない」（`users.demand_opt_out`）の人は記録しない。
- 1 回の検索で記録するのは 1 行だけ（0 件なら `zero_result`、それ以外なら `filtered_search`）。**色・素材を複数選んだ検索も 1 行**で、`search_events.color_codes`・`material_codes`（配列）に全部入れる。集計のときに色ごとのジャンルに 1 人ずつ数え、順位用の重みは「選んだ色の数」で割る（db-design.md 追記 2026-10-30）。
- カテゴリ・色・素材・対象・身長は「絞り込み ＋ キーワードの正規化結果」から埋める（キーワードから読み取った分は、画面で選んでいない項目だけ）。身長が絞り込みにもキーワードにもなければ本人のプロフィール（`height_source = profile`）、対象がなければ本人の性別（男性→`mens`、女性→`womens`、それ以外は空）から補う。
- いいね・保存・閲覧は、その商品のカテゴリ・色・素材・対象で記録する。身長は「本人の身長が商品の合う身長の幅に入る（または幅がない）なら本人の身長（`profile`）、入らないなら幅のまん中（`item`）」。
- **フィードからのいいね・保存**（`source: "feed"`）は、同じ人が過去 30 日に**同じカテゴリ・同じ色の別の商品**にもいいね・保存・詳細の閲覧をしていたときだけ数える（requirements.md 5 章「いいねの扱い」の簡単な版。画像の近さで見る「見た目の需要」は段階3）。いいね自体は成功する。
- 記録は**応答を返す前に**同じリクエストの中で行い（3 秒で打ち切り）、失敗してもログに出すだけ。検索・いいねを失敗させない（Cloud Run は応答のあと CPU を絞るので、応答のあとの goroutine では書かない）。

---

## 4. 各 API の詳細

### 4.1 認証・自分

#### `POST /auth/register` — アプリのユーザーを作る

Firebase でログインした直後に 1 回呼ぶ。2 回目以降に呼んでも同じユーザーを返す（何度呼んでも安全。表示名も変えない）。
同時に 2 回呼ばれても 1 行しか作らない（`INSERT ... ON CONFLICT (firebase_uid) DO NOTHING`）。

```json
// リクエスト
{ "displayName": "たくま" }
// レスポンス 201（作った）／ 200（すでにあった）。中身は GET /users/me と同じ形
{ "user": { "id": "u-1", "displayName": "たくま", "avatarUrl": null, "bio": "",
            "heightCm": null, "gender": "unspecified", "notificationFrequency": "weekly",
            "demandOptOut": false, "onboarded": false, "createdAt": "2026-10-26T03:00:00Z" } }
```

エラー：400 `VALIDATION_ERROR`（表示名が空・30 文字超・改行などの制御文字。前後の空白は取ってから数える）

#### `GET /users/me` — 自分のプロフィール

```json
// レスポンス 200
{ "user": { "id": "u-1", "displayName": "たくま", "avatarUrl": null, "bio": "",
            "heightCm": 171, "gender": "male", "prefecture": "東京都", "notificationFrequency": "weekly",
            "demandOptOut": false, "onboarded": true, "createdAt": "2026-10-26T03:00:00Z" } }
```

エラー：403 `USER_NOT_REGISTERED`

#### `PATCH /users/me` — プロフィールを直す（初期設定もこれ）

送った項目だけ変わる（`null` も「送っていない」と同じ扱い。身長を消す操作はいまはない）。
身長と性別がそろった時点で `onboarded_at` を入れる。性別は既定値が `unspecified`（回答しない）なので、「今回 `gender` を送った」か「前に `unspecified` 以外を選んでいた」ときに「性別を選んだ」とみなす。一度入った `onboarded_at` は消さない。

```json
// リクエスト
{ "heightCm": 171, "gender": "male", "displayName": "たくま", "bio": "古着が好き", "prefecture": "東京都" }
// レスポンス 200
{ "user": { "...": "GET /users/me と同じ形" } }
```

エラー：400（身長が 100〜230 の外、性別が `male/female/other/unspecified` 以外、表示名が 1〜30 文字の外、自己紹介が 500 文字超、都道府県が 47 の名前以外）、403 `USER_NOT_REGISTERED`

`prefecture`（2026-11-02 追加、014）：任意の都道府県の名前（`東京都`・`北海道`・`京都府` など 47 のどれか。住所は受け付けない）。荷物の到着日の目安にだけ使う。**`""`（空文字）を送ると未設定に戻る**（送らない・`null` は変えない）。本人にだけ見え、他のユーザーの API・取引の相手には出さない。

> 画面の初期設定では、性別は「メンズ」（`male`）・「レディース」（`female`）・「回答しない」（`unspecified`）の 3 つから選び、身長は 120〜220cm に絞って入力させる（API は 100〜230 を受け付ける）。

#### `PATCH /users/me/settings` — 通知・需要の設定

「あなたが持っていそうな物」通知の頻度と、自分の行動を需要に含めるかを選ぶ。どちらも送った項目だけ変わる。

| 値 | 意味 |
| --- | --- |
| `weekly` | 週1回（初期設定）。毎週月曜 9:00 に、合うジャンルの一番上位を 1 件 |
| `daily` | 毎日 9:00 に 1 件 |
| `on_rank_in` | 自分の身長・性別に合うジャンルがランキング（20 位以内）に入るたび。同じジャンルは 1 日 1 回まで |
| `off` | 送らない |

`demandOptOut`（既定 `false`）：`true` にすると、自分の検索・いいね・閲覧を需要（`search_events`）に記録しない。「あなたの検索から生まれた新着」も届かなくなる（requirements.md「需要に含めない設定」。DB は `users.demand_opt_out`、003 のマイグレーションで追加）。

```json
// リクエスト（どちらか片方だけでもよい）
{ "notificationFrequency": "on_rank_in", "demandOptOut": false }
// レスポンス 200
{ "settings": { "notificationFrequency": "on_rank_in", "demandOptOut": false } }
```

エラー：400（`notificationFrequency` が上の 4 つ以外、`demandOptOut` が true/false 以外）、403 `USER_NOT_REGISTERED`

> 身長が未登録のあいだは、どの頻度でも通知は届きません（合うジャンルを決められないため）。画面で「身長を登録すると通知が届きます」と案内する。

### 4.2 他のユーザー・マスタ

#### `GET /users/{userId}` — 公開プロフィール

```json
{ "user": { "id": "u-2", "displayName": "はなこ", "avatarUrl": null, "bio": "",
            "reviewSummary": { "good": 5, "bad": 0 } } }
```

エラー：404

#### `GET /users/{userId}/items?status=listed|sold` — その人の出品

レスポンス：`{ "items": [ItemSummary...], "nextCursor": null }`（他人のスタンバイ品は出さない）

#### `GET /users/{userId}/reviews` — 受けた評価

```json
{ "items": [ { "id": "r-1", "rating": "good", "comment": "丁寧な梱包でした", "reviewerRole": "buyer",
               "reviewer": { "id": "u-3", "displayName": "じろう" }, "createdAt": "..." } ],
  "nextCursor": null }
```

#### `GET /categories`、`GET /colors` — 選択肢

```json
{ "categories": [ { "code": "outerwear", "nameJa": "アウター",
                    "children": [ { "code": "jacket", "nameJa": "ジャケット" } ] } ] }
{ "colors": [ { "code": "black", "nameJa": "ブラック", "hex": "#000000" } ] }
```

#### `GET /materials` — 素材の選択肢（出品の PR で追加）

```json
{ "materials": [ { "code": "cotton", "nameJa": "コットン" } ] }
```

3 つとも DB のマスタの並び順（`sort_order`）で返す。Go はマスタを起動後に 1 回だけ読んで覚えておく（マスタを変えるマイグレーションのあとはサーバーを再起動する）。

### 4.3 メディア（写真・動画のアップロード）

**ファイル本体は Go を通さず、ブラウザから Cloud Storage へ直接送ります**（署名付き URL）。Cloud Run は 1 リクエスト 32MB までという制限があり、動画を Go 経由で送ると重くて遅いためです。

```
① React → Go   : POST /media/upload-urls（「写真3枚上げたい」）
② Go → React   : 15分だけ有効な「書き込み専用 URL」を返す（item_media に pending で記録）
③ React → GCS  : その URL に PUT でファイルを直接送る
④ React → Go   : POST /media/{id}/complete（「送り終わった」）→ Go が GCS にファイルがあるか確認して uploaded に
⑤ React → Go   : POST /items または POST /ai/listing-drafts/... に mediaIds を渡す
```

読み出しは、商品の写真は誰でも見られるものなので**バケットを公開読み取り**にして普通の URL で表示します（署名は書き込みだけ）。
注意：Cloud Run で署名付き URL を作るには、実行用サービスアカウントに「サービス アカウント トークン作成者」の権限が必要です。

**動画で出品（しゃべるだけ出品）のとき**：出品には写真が 1 枚以上いるので、画面が動画の 1 秒目あたりの 1 コマを（`<canvas>` で）JPEG にし、**表紙の写真として動画と一緒に 1 回の `upload-urls` で頼む**（`files` は `[表紙の写真, 動画]`）。表紙は写真の 1 枚目になり、一覧のカードはこれを使う。ブラウザが読めない形式（パソコンの Chrome での一部の .mov など）で表紙を作れなかったときは、画面が写真を 1 枚足してもらう。動画の長さ（`durationSec`）は画面が動画を読み込んで調べた値（四捨五入、1〜180）。動画の変換（圧縮・形式の変換）はしない（有料のサービスを使わないため）。

#### `POST /media/upload-urls`

```json
// リクエスト（写真は 1 回 10 枚まで、動画は 1 本）
{ "files": [ { "mediaType": "photo", "contentType": "image/jpeg", "sizeBytes": 2345678 },
             { "mediaType": "video", "contentType": "video/mp4", "sizeBytes": 45678901, "durationSec": 42 } ] }
// レスポンス 201
{ "uploads": [ { "mediaId": "m-1", "method": "PUT",
                 "uploadUrl": "https://storage.googleapis.com/<bucket>/media/u-1/m-1.jpg?X-Goog-Signature=...",
                 "headers": { "Content-Type": "image/jpeg" }, "expiresAt": "2026-10-26T03:15:00Z" } ] }
```

エラー：400（写真は jpeg/png/webp で 10MB まで・1 回 10 枚まで、動画は mp4/quicktime/webm で 100MB・180 秒まで・1 回 1 本。`fields` は `"files[0].contentType": "invalid"` のように何番目かをつける。数が多すぎるときは `"files": "too_many_photos"`）、403 `USER_NOT_REGISTERED`

- 保存場所は `media/{ユーザーID}/{メディアID}.{jpg|png|webp|mp4|mov|webm}`。ブラウザは `headers` をそのまま付けて `uploadUrl` に PUT する（`Content-Type` は署名に入っているので、違う種類のファイルは送れない）。
- **手元の開発（`STORAGE_BACKEND=local`）**：`uploadUrl` は Go のサーバー自身（`PUT /api/dev-media/{保存場所}?ct=…&max=…&exp=…&sig=…`）。`sig` は起動のたびにランダムに作る鍵で付けた署名（HMAC-SHA256）なので、発行した URL 以外では書き込めない。表示用の URL は `GET /api/dev-media/{保存場所}`。この 2 つは local のときだけ登録される。Cloud Run（環境変数 `K_SERVICE` がある）では local のままだと起動しない。

#### `POST /media/{mediaId}/complete`

```json
// レスポンス 200
{ "media": { "id": "m-1", "type": "photo", "url": "https://...", "uploadStatus": "uploaded" } }
```

エラー：404（他人のメディア・ない ID）、409 `UPLOAD_NOT_FOUND`（GCS にまだファイルがない）、400（届いたファイルが上限より大きい：`"file": "too_large"`。署名付き URL では大きさを制限できないので、ここで確かめる）

何度呼んでも安全（すでに `uploaded` なら同じ中身を返す）。DB の `size_bytes` は、申告ではなく実際のファイルの大きさに直す。

### 4.4 商品

#### `POST /items` — 出品・スタンバイ登録

```json
// リクエスト
{ "status": "listed",                       // "listed" 出品 / "standby" スタンバイ登録
  "title": "黒のテーラードジャケット", "description": "2回着用しました。",
  "categoryCode": "jacket", "colorCode": "black", "materialCode": "wool",
  "brand": "UNITED ARROWS", "sizeLabel": "M",
  "condition": 3, "price": 4800, "shippingMethod": "anonymous_small",
  "genderTarget": "mens", "fitHeight": { "min": 165, "max": 175, "source": "ai" },
  "mediaIds": ["m-1", "m-2", "m-9"],        // この順番が表示順
  "aiJobId": "j-1" }                        // AI 下書きを使ったとき（任意）
// レスポンス 201
{ "item": { "...": "ItemDetail" } }
```

| 項目 | 必須 | きまり |
| --- | --- | --- |
| `status` | ○ | `listed`（出品）か `standby`（スタンバイ登録） |
| `title` | ○ | 前後の空白を取って 1〜40 文字。改行などの制御文字は不可 |
| `description` | | 1000 文字まで（改行は可） |
| `categoryCode` | ○ | **子カテゴリだけ**（`jacket` など。需要は子カテゴリの粒度で集計するため。`outerwear` などの親は `invalid`） |
| `colorCode`・`materialCode` | | マスタにあるコード（`materialCode` は出品の PR で追加） |
| `brand`・`sizeLabel` | | 50 文字・20 文字まで |
| `condition` | ○ | 1〜6 |
| `price` | 出品なら ○ | 300〜9,999,999 |
| `shippingMethod` | 出品なら ○ | `anonymous_small` / `anonymous_large` / `postal` / `courier` |
| `genderTarget` | | `mens` / `womens` / `unisex`（省略すると `unisex`） |
| `fitHeight` | | `min`・`max` は両方 100〜230 で `min <= max`。`source` は `ai` / `seller`（省略すると `seller`） |
| `mediaIds` | 出品なら写真 1 枚以上 | 写真 10 枚・動画 1 本まで。自分の・`uploaded` の・まだどの商品にも使っていないものだけ |
| `aiJobId` | | AI の下書き（`POST /ai/listing-drafts/photos`・`/video`）の `jobId`。**本人の・成功した下書きのジョブ**だけ受け付け、`items.source_ai_job_id` に入れる。形が違う・他人の・ない・失敗したジョブはどれも `"aiJobId": "invalid"`（400。他人のジョブがあるかを教えないため同じにする）。編集（PATCH）では送れない（`not_allowed`） |
| `referencePriceJobId` | | 新品の参考価格（`POST /ai/reference-price`）の `jobId`（2026-11-02 追加）。**本人の・成功した・価格のある参考価格のジョブ**なら、その記録の価格・出典・時刻を `items.reference_price*` に入れる。画面から価格そのものは送れない。形が違うときだけ `"referencePriceJobId": "invalid"`（400）。他人の・ない・価格が null のジョブは、出品を止めずに**参考価格なしで保存**する（AI の補助が出品の邪魔をしないため）。編集（PATCH）では変えない |

エラー：400（上の表のとおり。写真の数は `"mediaIds": "photo_required"`・`"too_many_photos"`・`"too_many_videos"`）、403 `FORBIDDEN`（他人のメディア ID・存在しない ID）、409 `MEDIA_NOT_UPLOADED`（`complete` がまだ）、409 `MEDIA_ALREADY_ATTACHED`、403 `USER_NOT_REGISTERED`

保存後、通知オンの保存条件と照合して `saved_search_match` 通知を出す（非同期でもよい）。

#### `GET /items` — 検索・一覧

クエリ：

| パラメータ | 例 | 意味 |
| --- | --- | --- |
| `q` | `黒 ジャケット 170cm` | キーワード（正規化してから使う。下） |
| `category` | `jacket` | カテゴリ（親コードなら子も含む） |
| `color` | `black,navy` | 色（`colors` マスタのコード）。カンマ区切りで複数選べて、どれか 1 つに当てはまる商品が出る。知らないコードは `invalid`（需要の PR で複数選択に） |
| `size` | `M` | サイズ表記 |
| `height` | `170` | 身長（`fit_height_min <= 170 <= fit_height_max` の商品） |
| `gender` | `mens` | 対象（`mens` を選ぶと `unisex` も出る） |
| `material` | `leather,suede` | 素材（`materials` マスタのコード）。カンマ区切りで複数選べて、どれか 1 つに当てはまる商品が出る。最大 13 個、同じものはまとめる。素材が未登録の商品は、素材を選ぶと出ない |
| `conditionMin` | `3` | 状態が 3 以上に良い（`condition <= 3`） |
| `priceMin` / `priceMax` | `3000` / `6000` | 価格帯 |
| `sort` | `new`（既定）/ `price_asc` / `price_desc` / `likes` / `views` / `demand` / `rec` | 並び替え（下の表） |
| `includeSold` | `false`（既定） | 売り切れも出すか |
| `limit` / `cursor` | | 続き |

| `sort` | 並び順 | keyset のカーソルに入る値 |
| --- | --- | --- |
| `new` | 新着順（**API の既定のまま**。いまの画面を変えないため。さがす画面は最初に `rec` を送る） | 出品時刻・ID |
| `price_asc` / `price_desc` | 安い順・高い順 | 価格・ID |
| `likes` | いいねの多い順 | いいね数・ID |
| `views` | 閲覧数の多い順（見た人の数。**同じ人は 1 回**。`item_views` の行の数） | 閲覧数・ID |
| `demand` | 探している人が多い順（最新の需要の集計回で、その商品に合うジャンル（カテゴリ・色・対象・合う身長 ±2cm。指定なしのジャンルも合う）の人数のいちばん大きい値） | 人数・ID・`asOf` |
| `rec` | おすすめ順。点数 =「体に合う 1.0（見ている人の身長が合う身長の幅に入る）」＋「対象が合う 0.5」＋「需要 0〜1.5（20 人で頭打ち）」＋「新しさ 0〜1.0（14 日で半分）」。需要の重みを新しさより大きくして、**需要がある古い商品を埋もれさせない**（requirements.md「並び替え」）。未ログインなら体の分はなし | 点数（小数 6 桁の文字列）・ID・`asOf` |

- `demand`・`rec` の点数は計算で出す値なので、1 ページ目を読んだ時刻（`asOf`）をカーソルに入れ、2 ページ目以降も同じ時刻・同じ集計回（`asOf` 以前でいちばん新しい回）で計算する。こうすると、途中で集計が更新されても・時間がたっても、ページの間で点数が変わらず、抜けや重複が出ない。いいね数・閲覧数は（いままでの `likes` と同じく）ページの間で変わることがあり、そのときは多少ずれる。
- 正確な人数は一覧に出さない。**2026-11-01 からはどの並び順でも**（以前は `sort=demand` のときだけ）、各商品に `"demandPeopleLabel": "8人"`（3 人未満は `"少数"`、探している人がいなければ項目ごと省く）を付ける。言葉にするのは demand の `PeopleLabel` の 1 か所だけ（画面の「探している人 N人」チップ用。需要のフロントの PR で追加）。

```json
// レスポンス 200
{ "items": [ { "...": "ItemSummary" } ],
  "nextCursor": "eyJ...",
  "normalized": {                          // キーワードをどう読み取ったか（q がなければ null）
    "categoryCode": "knit", "colorCodes": ["red"], "materialCodes": [], "heightCm": null, "genderTarget": null,
    "remainingKeyword": "",                // 絞り込みにできなかった残りの言葉（タイトル・ブランドの部分一致に使う）
    "from": "ai",                          // rule（辞書）/ cache（前に AI が読み取った結果）/ ai（いま Gemini が読み取った）/ none（読み取れなかった）
    "applied": ["category", "color"] },    // 実際に絞り込みに足した項目（画面で選んでいた項目は足さない）
  "totalApprox": 23 }
```

- キーワードの正規化（ai モジュールの `Normalizer`）：
  1. **ルール**：全角半角・大文字小文字・ひらがな/カタカナをそろえ、マスタの名前と少しの言いかえ（黒・くろ・ブラック・black、革・レザー、ダウン、メンズ、「170cm」「170センチ」など）で読み取る。全部わかれば Gemini は呼ばない（`from: "rule"`）
  2. **キャッシュ**：わからない言葉が残ったら、`search_keyword_normalizations` に同じキーワード（整えた形）があればそれを使う（`from: "cache"`）。**同じキーワードで Gemini を 2 回呼ばない**
  3. **Gemini**：なければ Gemini（考える量を最小にして）に聞く。**2 秒で打ち切り**、失敗・時間切れならルールで読めた分だけで続ける（残りの言葉は部分一致）。呼んだ記録は `ai_jobs`（`search_normalize`）、結果はキャッシュへ。Gemini を呼ぶのは**ログインしている人だけ**（1 人 1 時間 60 回まで。未ログインはルールとキャッシュだけ）
  - ボルドー→レッド、キャメル→ブラウンのような「近い色」は、あえて辞書に入れず Gemini にまとめてもらう（requirements.md「色の選択肢」）
- 読み取った項目は、**画面で選んでいない項目だけ**絞り込みに足す（画面の選択が優先）。画面は `applied` が空でなければ「AIが表記をそろえて検索しました」と、読み取った項目のチップを出せる（チップを外したときの動き（例：その言葉を `q` から消して検索し直す）は画面の PR で決める）。
- ★ 需要ログ：3 章のとおり（画面の条件 ＋ キーワードから読み取った条件で 1 行）。
- `cursor` には並び順の値だけが入り、絞り込みの条件は入らない。続きを読むときも、画面は同じ絞り込み（`material` など）を毎回つけて送る。以前の `interpretedAs`（案）は `normalized` に置きかえた。

エラー：400（`priceMin > priceMax`、`material`・`color` に知らないコードがある → `fields.material = "invalid"` など）

#### `GET /items/{itemId}` — 商品詳細

レスポンス：`{ "item": ItemDetail }`。スタンバイ品・停止中の商品は出品者本人にしか見えない（他人には 404）。非表示にした商品（`hidden_at`）は本人にも 404。★ ログイン中・他人の商品なら、応答の前に閲覧数（`item_views`。同じ人は 1 回）を数え、その日はじめてなら `view` を記録する（3 章）。

ItemDetail には `material`（`{ code, nameJa }` か null）・`color.hex`・`createdAt` も入る。スタンバイ品は `price`・`shippingMethod`・`listedAt` が null のことがある。`seller.reviewSummary` は reviews の数。

#### `GET /items/{itemId}/recommendations` — おすすめ（商品詳細の下の 2 つの列。2026-11-02 追加）

認証 △（商品詳細と同じ。ログイン中なら、本人の商品と本人の行動を除く）。需要ログは書かない。

レスポンス：`{ "coViewed": [ItemSummary...], "similar": [ItemSummary...] }`。どちらも最大 10 件・出品中・非表示でない・X 以外。一覧と同じ ItemSummary の形で、`demandPeopleLabel`（探している人。2 つの列をまとめて 1 回の SQL で数える）も入る。出せない列は `[]`（画面はその列を隠す）。X が非表示・他人のスタンバイ品・ないときは 404。

- **coViewed**「この商品を見た人は、こんな商品も見ています」：X を見た（`item_views`。動画フィードで見ただけの行も含む）・いいねした・保存した人を「一緒に見た人」とする（本人・X の出品者・「需要に含めない」の人は除く。閲覧は新しい順に 1000 人まで）。その人たちが見た・いいねした・保存したほかの商品を、一緒に見た人の数（同じ人は 1 人）の多い順 → 新しい順に並べる。X の出品者の商品は出さない（いろいろな出品者の商品を見せるため）。**一緒に見た人が 2 人以上の商品だけ**を出し、それが **2 件以上ないときは列ごと `[]`**（1 人の行動がそのまま見えないようにする。`recommend.go` の `coViewPrivacy`）
- **similar**「似た商品」：X と同じ親カテゴリの中（同じカテゴリ＋兄弟のカテゴリ）から、点数の高い順 → 新しい順。点数：同じカテゴリ 4（兄弟のカテゴリなら 2）・同じ色 2・同じブランド 2（大文字・小文字・前後の空白は無視）・どちら向けが同じかどちらかが男女兼用 1・合う身長の幅が重なる 1・価格が X の ±40% 以内 1（最大 11）

#### `GET /items/similar-search` — 検索が 0 件のときの「条件を少しゆるめた似た商品」（2026-11-02 追加）

認証 △。クエリは `GET /items` と同じ（`sort`・`limit`・`cursor`・`includeSold` は使わない）。キーワードは検索と同じく正規化してから使う。需要ログは書かない（0 件の検索のほうで記録済み）。

条件を次の順に 1 段ずつ外し（前の段で外した条件は外したまま）、最初に見つかった段の商品を新しい順に最大 10 件返す。入れていない条件の段は飛ばす。どちら向けの服は外さない。

1. サイズ・身長（`size` / `height`）
2. 色・素材（`color` / `material`）
3. 価格・状態（`price` / `condition`）
4. 子カテゴリを親カテゴリに広げる（`category`。例：ジャケット → アウター）
5. キーワードのうち絞り込みにできなかった残りの言葉（`keyword`）

レスポンス：`{ "items": [ItemSummary...], "relaxed": ["size", "color"] }`（`relaxed` は外した条件を外した順に）。どの段でも見つからなければ `{ "items": [], "relaxed": [] }`。画面は「サイズ・色の条件を外しています」「カテゴリを「アウター」に広げています」のように出す。

#### `PATCH /items/{itemId}` — 編集・出品・出品取りやめ

送った項目だけ変わる。`status` は `standby ⇄ listed` だけ変えられる（`standby → listed` のとき価格・配送方法が必要、`listed_at` を入れる）。

```json
// リクエスト
{ "price": 4200, "status": "listed" }
// レスポンス 200
{ "item": { "...": "ItemDetail" } }
```

エラー：403（他人の商品。ただし他人のスタンバイ品は存在を隠すため 404）、409 `ITEM_NOT_EDITABLE`（売り切れ・停止中）、400

- 項目のきまりは `POST /items` と同じ。「いまの中身 ＋ 送った項目」の全体で確かめる（例：`standby → listed` で価格がまだなければ `"price": "required"`、写真がなければ `"mediaIds": "photo_required"`）。
- **出品の取り下げ ＝ `{ "status": "standby" }`**（スタンバイ＝持ち物に戻す。あとで `listed` に戻せる）。
- `brand`・`sizeLabel` は `""` を送ると消える。`null` は「送っていない」と同じ。
- `mediaIds` を送ると、写真・動画をその並びに入れかえる（並べ替え・追加・削除）。はずした写真は商品から離れ、掃除のジョブが消す。`aiJobId` は送れない（`not_allowed`）。

#### `DELETE /items/{itemId}` — 削除

レスポンス：204。エラー：403、404、409 `ITEM_IN_TRANSACTION`（取引が終わっていない）

- 取引・DM の履歴がない商品は行ごと消す。
- 履歴がある商品は**消さずに非表示**にする（`items.hidden_at`、005 のマイグレーション）。requirements.md「出品の取り下げ」の決定に合わせ、以前の案の 409 `ITEM_HAS_HISTORY` はやめた。非表示の商品は検索・詳細・自分の出品一覧に出ない。
- 写真・動画のファイルはまだ消さない（掃除のジョブで消す。TODO）。

#### `GET /users/me/items?status=listed|standby|sold` — 自分の出品

`status` を省くと全部（非表示を除く）。作った順（新しい順）。`limit`（既定 20・最大 50）・`cursor` で続きを読む。

レスポンス：`{ "items": [ItemSummary + "demandPeopleLabel" + "createdAt"], "nextCursor": null }`（スタンバイ品は `price`・`listedAt` が null のことがある。2026-11-01 から `demandPeopleLabel`（探している人。いなければ null）と、出品者本人にだけ `viewCount`・`saveCount` が入る）

#### `GET /items/{itemId}/demand` — この商品を探している人（出品者だけ）

商品のカテゴリ・色・対象・合う身長の幅に当てはまる需要を数える。スタンバイ品に「出品すると良さそう」を見せる画面で使う。

```json
// レスポンス 200
{ "peopleCount": 7, "peopleLabel": "7人", "budgetCenter": 5000,
  "matchedGenres": [ { "...": "DemandGenre" } ] }
```

エラー：403（自分の商品ではない）、404

#### `GET /feed/from-my-searches` — あなたの検索から生まれた新着

自分の過去 30 日の検索条件に合い、**検索したあとに出品された**商品。

```json
{ "items": [ { "item": { "...": "ItemSummary" },
               "becauseOf": { "label": "ブラック・ジャケット・170cm前後", "searchedAt": "2026-10-20T10:00:00Z" } } ],
  "nextCursor": null }
```

#### `GET /feed/videos?limit=10&cursor=...` — 動画フィード（ホームの「動画で探す」。2026-10-31 追加）

出品中で動画のある商品を、リール・ショートのように 1 本ずつ流すための一覧。`GET /items` の ItemSummary には動画の URL がなく、並び順も検索とは違うので、専用の API にした。**見ている人の出品は出さない**。

並び順：**見ている人に合う商品が先** → 新しい順（出品時刻）→ ID。合う点数（0〜2）は次の合計：

| 点 | 条件 |
| --- | --- |
| 1 | 対象が合う：商品が男女兼用か、本人の好み（プロフィールの性別。男性→メンズ・女性→レディース）と同じ。好みが「どちらも」・未ログインなら全部 1 |
| 1 | 身長が合う：本人の身長が「合う身長の幅 ±5cm」に入る（幅のない商品・身長が未登録・未ログインは 0） |

点数は見ている人だけで決まり時間で変わらないので、カーソル（keyset）には「点数・出品時刻・ID」を入れる。`limit` は 1〜20（既定 10）。

```json
// レスポンス 200
{ "items": [ { "id": "i-1", "title": "デニム シャツジャケット", "price": 4800,
               "brand": "KARAKU", "sizeLabel": "L", "genderTarget": "mens",
               "fitHeight": { "min": 170, "max": 180 },
               "video": { "url": "https://storage.googleapis.com/<bucket>/media/u-1/m-9.mp4", "durationSec": 24 },
               "posterUrl": "https://storage.googleapis.com/<bucket>/media/u-1/m-1.jpg",
               "seller": { "displayName": "たくま" },
               "likeCount": 3, "likedByMe": false, "savedByMe": false,
               "fitsMe": true, "commentCount": 2,
               "listedAt": "2026-10-31T03:00:00Z" } ],
  "nextCursor": "eyJ..." }
```

- `commentCount`（2026-10-31 追加）は「コメント」ボタンの数：人が書いた・消していない公開のコメント（質問 ＋ 返信）。AI の回答・消したコメントは数えない（4.13 の `count` と同じ数え方）。
- `fitsMe` は「身長が合う」（画面の「✓ あなたに合う」）。`posterUrl` は 1 枚目の写真（動画で出品したときは動画の 1 コマ）。
- フィードから押すいいね・保存は `source: "feed"`（4.5・3 章：同じカテゴリ・同じ色の別の商品にも反応していたときだけ需要に数える）。
- 閲覧数は、2 秒見続けたら `POST /items/{itemId}/views` で数える（下）。AI 字幕・見どころは段階 2（TODO）。
- 需要ログ（search_events）は記録しない。

エラー：400（`limit` が範囲の外・`cursor` が壊れている / ほかの一覧のカーソル → `"cursor": "invalid"`）

#### `POST /items/{itemId}/views` — 動画フィードで見た（閲覧数だけを数える。2026-10-31 追加）

ログイン必須。ボディなし。成功は 204。

- 閲覧数（item_views。同じ人は 1 回）だけを数え、需要ログ（view）は書かない。フィードは流れてくる物を見ているだけで、探した記録ではないため。
- フィードだけで見た人の `last_viewed_at` は `-infinity` にしておく。あとで詳細（`GET /items/{id}`）を開けば、その日の view の需要ログがふつうに書かれる。
- 自分の商品は数えない（何もせずに 204）。

エラー：404（見られない商品・ない ID）、403 `USER_NOT_REGISTERED`

### 4.5 いいね・商品の保存

#### `PUT /items/{itemId}/like` — いいねする（何度呼んでも 1 回分）

```json
// リクエスト（ボディは省略してよい）
{ "source": "search" }   // どの画面から押したか：search（検索結果）/ feed（動画フィード）/ detail（商品詳細）
```

レスポンス 200：`{ "liked": true, "likeCount": 4 }`。★ 新しくいいねしたとき `like` を記録（`feed` は条件つき。3 章）。
エラー：400（`source` が選択肢にない）、404（ない・見えない商品）、409 `CANNOT_LIKE_OWN_ITEM`、403 `USER_NOT_REGISTERED`

#### `DELETE /items/{itemId}/like` — いいねを外す

レスポンス 200：`{ "liked": false, "likeCount": 3 }`（いいねしていなくても 200。需要ログは消さない）

#### `GET /users/me/likes` — いいねした商品

レスポンス：`{ "items": [ItemSummary], "nextCursor": null }`（いいねした順。出品中・売り切れだけ。`limit`（既定 20・最大 50）・`cursor`）

#### `PUT /items/{itemId}/save`・`DELETE /items/{itemId}/save` — 商品の保存（ブックマーク。需要の PR で追加）

いいね（出品者に数が見える）と違い、**本人にしか見えない**（requirements.md「保存（商品のブックマーク）」）。数は出さない。
リクエストはいいねと同じ（`source` は省略可）。レスポンス 200：`{ "saved": true }` / `{ "saved": false }`。★ 新しく保存したとき `item_save`（重み 3）を記録。
エラー：いいねと同じ（自分の商品は 409 `CANNOT_SAVE_OWN_ITEM`）

#### `GET /users/me/saved-items` — 保存した商品（マイページ「保存した商品」）

レスポンス：`{ "items": [ItemSummary], "nextCursor": null }`（保存した順。出品中・売り切れだけ。`limit`・`cursor`）。値下げ・売り切れ間近の通知はまだ（TODO）。

### 4.6 保存した検索

#### `POST /users/me/saved-searches`

```json
// リクエスト（GET /items のクエリと同じ項目）
{ "name": "黒ジャケット 170", "keyword": "黒 ジャケット", "category": "jacket", "color": "black",
  "height": 170, "gender": "mens", "conditionMin": 3, "priceMin": 3000, "priceMax": 6000,
  "notifyEnabled": true }
// レスポンス 201
{ "savedSearch": { "id": "s-1", "name": "黒ジャケット 170", "...": "...", "notifyEnabled": true,
                   "createdAt": "..." } }
```

★ `save` を記録。エラー：400、409 `TOO_MANY_SAVED_SEARCHES`（1 人 20 件まで）

#### `GET /users/me/saved-searches`

レスポンス：`{ "items": [SavedSearch] }`（件数が少ないので続きなし）

#### `PATCH /users/me/saved-searches/{id}` — 名前・通知オンオフ

```json
{ "notifyEnabled": false }
```

レスポンス 200：`{ "savedSearch": {...} }`。エラー：404

#### `DELETE /users/me/saved-searches/{id}`

レスポンス 204。エラー：404

### 4.7 需要（近日ホットなジャンル）

#### `GET /demand/rankings?gender=mens&category=jacket&limit=20&sort=people|growth&growthBase=7d|24h&forMe=true`

最新のスナップショットを返す（`gender`・`category` で絞り込める。メンズ・レディースを選んでも男女兼用は一緒に出す）。

| クエリ | 意味 |
| --- | --- |
| `sort` | `people`（既定。人気順＝スナップショットの順位）/ `growth`（急上昇：比べる前の回からの人数の伸び率が大きい順。**3 人以上のジャンルだけ**） |
| `growthBase` | 急上昇で比べる前の回：`7d`（既定。7 日前 ±2 日でいちばん近い回）/ `24h`（24 時間前 ±6 時間） |
| `forMe` | `true` なら自分に合う行（下の `matchesMe`）だけ。ログインが必要（未ログインは 401） |
| `limit` | 1〜50（既定 20） |

```json
// レスポンス 200
{ "snapshotAt": "2026-10-30T02:12:16Z", "sort": "people", "growthBase": "7d",
  "baseSnapshotAt": "2026-10-23T02:12:16Z",            // 急上昇で比べた前の回（なければ null）
  "items": [
    { "rank": 1, "previousRank": 1, "label": "ブラック／ジャケット／170cm前後／メンズ",
      "category": { "code": "jacket", "nameJa": "ジャケット" }, "color": { "code": "black", "nameJa": "ブラック" },
      "heightBucket": 170, "genderTarget": "mens",
      "peopleCount": 8, "peopleLabel": "8人", "budgetCenter": 6500, "conditionMin": 3,
      "materialBreakdown": [ { "code": "leather", "nameJa": "レザー", "peopleCount": 3 }, "..." ],
      "matchesMe": true,                                 // ログインしているときだけ
      "growth": { "percent": 60, "isNew": false } },     // sort=growth なら "growthRank": 1 もつく
    { "rank": 3, "label": "レッド／ニット・セーター／155cm前後／レディース", "peopleLabel": "5人",
      "growth": { "percent": null, "isNew": true }, "...": "..." },
    { "rank": 5, "label": "ブラック／ワンピース／160cm前後／レディース",
      "peopleCount": null, "peopleLabel": "少数", "budgetCenter": null, "growth": null, "...": "..." } ] }
```

- `matchesMe`：自分の身長のまとまり **±5cm**（170 の人なら 165・170・175）で、対象が自分の好みに合う（男性→メンズ・男女兼用・指定なし、女性→レディース・男女兼用・指定なし、**その他・回答しない＝「どちらも」→すべて**）。ジャンルに身長がない・自分の身長が未登録なら身長では外さない。
- `growth`（k-匿名性のため demand usecase の 1 か所で判断）：今 3 人未満 → `null`。前の回が 3 人未満・なかった → `{ "percent": null, "isNew": true }`（% を出すと前の人数が逆算できるため）。どちらも 3 人以上 → `percent`（人数の伸び %）。
- 並べ替え・絞り込み（`matchesMe`・急上昇）は Go で行うので、スナップショット 1 回分のジャンルをまとめて読む（最大 2,000 行）。

#### `GET /users/me/likely-items` — あなたが持っていそうな物

```json
// レスポンス 200
{ "heightBucket": 170, "genderTarget": "mens",
  "items": [ { "genre": { "...": "DemandGenre（matchesMe: true）" },
               "message": "あなたと同じ170cm前後・メンズ向けの「ブラック／ジャケット」が人気1位です",
               "myStandbyItems": [ { "id": "i-5", "title": "黒ジャケット" } ] } ] }
```

- 最新のスナップショットの**上位 50 位まで**から、身長のまとまりがあり `matchesMe` になるジャンルを順位順に **5 件**。`myStandbyItems` は自分のスタンバイ品のうちカテゴリ・色が合うもの（3 件まで）。
- 自分の過去の検索から生まれたジャンルも外さない（requirements.md の決定）。性別が「その他・回答しない」なら `genderTarget` は null（すべてが対象）。
- 身長が未登録なら `{ "heightBucket": null, "items": [], "reason": "HEIGHT_NOT_SET" }`。未登録のユーザーは 403 `USER_NOT_REGISTERED`。

### 4.8 通知

どれもログインが要り、**自分あての通知だけ**を読む・既読にする（ほかの人の通知の ID を送っても何もしない。あるかどうかも教えない）。
はじめの案の `/users/me/notifications`・`{id}/read`・`read-all` は、この 3 つにまとめた（2026-11-01）。
エラー：403 `USER_NOT_REGISTERED`、400 `VALIDATION_ERROR`。

#### `GET /notifications?limit=20&cursor=...` — 一覧（新しい順）

`limit` は 1〜50（初めは 20）。`cursor` は `(created_at, id)` の keyset（前回の `nextCursor`）。

```json
{ "items": [ { "id": "n-1", "type": "item_comment", "title": "商品に質問・コメントが届きました",
               "body": "「黒いジャケット」に：肩幅は何cmですか？",
               "linkPath": "/items/i-1", "payload": { "itemId": "i-1", "commentId": "c-1" },
               "item": { "id": "i-1", "title": "黒いジャケット" }, "actorName": "はなこ",
               "read": false, "createdAt": "..." },
             { "id": "n-2", "type": "transaction", "event": "purchased", "title": "商品が購入されました", "...": "..." } ],
  "nextCursor": null }
```

- `item`：通知に関わる商品の**いまの**タイトル（`payload.itemId`、なければ `linkPath` の取引の商品）。わからなければ `null`。
- `actorName`：相手の**表示名だけ**（ほかの個人情報は出さない）。わからなければ `""`（画面は名前なしの言い方にする）。
  - `item_comment`・`comment_reply`：`payload.commentId` のコメントを書いた人（消されたコメント・AI の回答では `""`）
  - `dm_message`：スレッドの相手。`dm_escalation`：スレッドの買い手
  - `transaction`・`review`：取引の相手
- `type = receive_reminder`（017）：買い手へ。出品者の「受け取り評価をお願いする」。`event` は付かない。
- `event`：`transaction`・`review` だけ。`dedupe_key`（`tx:{id}:purchased` など）の最後の部分 `purchased` / `shipped` / `tracking`（追跡番号の登録。014）/ `received` / `completed`。
- 画面の一言（「○○さんがあなたの商品『…』に質問しました」など）は画面で作る（requirements.md「お知らせの決定事項」）。`title`・`body` は名前を出さない予備の文。

#### `GET /notifications/unread-count` → `{ "count": 3 }`

ホームのベルの数字。

#### `POST /notifications/read` — 既読にする

```json
{ "ids": ["n-1", "n-2"] }   // そのうち自分の通知だけ（100 件まで）
{ "all": true }             // 自分の未読すべて
```

レスポンス 200：`{ "unreadCount": 0 }`（既読にしたあとの未読の数）。どちらもない・両方ある・ID の形がおかしい → 400。

これとは別に、商品のコメントを開く（4.13 `GET /items/{itemId}/comments`）・DM のスレッドを開く（`POST /dm-threads/{threadId}/read`）と、その画面の通知もまとめて既読になる。

### 4.9 取引

#### `POST /items/{itemId}/purchase` — 購入（疑似決済）

1 つの DB トランザクションの中で「商品を `listed → sold` に変える（`WHERE status = 'listed'` 付き）」と「取引を作る」を行う。同時に 2 人が押しても、商品の更新が 0 行になった方は 409 になる。

```json
// リクエスト
{ "paymentMethod": "balance" }   // card | konbini | balance。省略か "mock" なら card
// レスポンス 201
{ "transaction": { "id": "t-1", "status": "purchased", "price": 4800, "item": { "...": "ItemSummary" },
                   "buyer": { "id": "u-2", "displayName": "はなこ" }, "seller": { "id": "u-1", "displayName": "たくま" },
                   "purchasedAt": "...", "shippedAt": null, "receivedAt": null, "completedAt": null,
                   "myRole": "buyer", "nextAction": "wait_for_shipping" } }
```

エラー：404（ない・非表示・他人のスタンバイ品や停止中の商品。詳細 API と同じく存在を見せない）、409 `ITEM_NOT_AVAILABLE`（売り切れ）、409 `CANNOT_BUY_OWN_ITEM`、409 `INSUFFICIENT_BALANCE`（売上金払いで残高が商品代金に足りない。商品は売り切れにならない）、403 `USER_NOT_REGISTERED`、400（`paymentMethod` が `card`・`konbini`・`balance`・`mock` 以外）

- 出品者への `transaction` 通知（「商品が購入されました」）も同じ DB トランザクションの中で入れる。
- 配送先の住所はまだ持たない（画面にデモ用の固定の住所を出すだけ）。支払いは疑似決済だけ（実際のお金は動かない）。支払い方法は `card` / `konbini` / `balance`（015 から `transactions.payment_method` に保存。`mock` は 015 より前の取引の値で、入力の `mock` は `card` として扱う）。`balance`（売上金）のときは、同じ DB トランザクションの中で買い手の `users` の行をロックしてから残高を計算し、足りなければ 409 にする（同時に買っても使いすぎない）。

#### `GET /users/me/transactions?role=buyer|seller&status=active|completed`

レスポンス：`{ "items": [Transaction], "nextCursor": null }`

- `role` は必須（ないと 400 `"role": "required"`）。`status` を省くと全部。購入した時刻の新しい順。`limit`（既定 20・最大 50）・`cursor` で続きを読む。
- 非表示にした商品の取引もここと取引画面には出る。

#### `GET /transactions/{txId}` — 取引画面

レスポンス：`{ "transaction": Transaction, "reviews": [Review] }`。エラー：404（当事者以外）

`nextAction` の値：`ship`（出品者が発送する）/ `wait_for_shipping` / `receive_and_review`（買い手）/ `wait_for_receive` / `seller_review`（出品者）/ `wait_for_seller_review` / `none`

**`shipping`（2026-11-02 追加、014）**：Transaction に入る配送の情報。取引の当事者（買い手・出品者）だけが読める。

```json
"shipping": {
  "carrier": "japanpost", "carrierName": "日本郵便", "trackingNumber": "1234-5678-9012",
  "trackingUrl": "https://trackings.post.japanpost.jp/services/srv/search/direct?reqCodeNo1=123456789012&locale=ja",
  "trackingPrefilled": true,
  "eta": { "minDays": 1, "maxDays": 2, "earliestAt": "2026-11-03T03:00:00Z", "latestAt": "2026-11-04T03:00:00Z",
           "basis": "prefecture", "myPrefectureMissing": false },
  "timeline": [
    { "key": "shipped", "label": "発送済み", "state": "done", "at": "2026-11-02T03:00:00Z" },
    { "key": "in_transit", "label": "集荷・輸送中", "state": "current", "at": "..." },
    { "key": "nearby", "label": "配達エリアに到着", "state": "upcoming", "at": "..." },
    { "key": "delivery", "label": "お届け予定", "state": "upcoming", "at": "..." } ]
}
```

- `carrier` は `yamato` / `sagawa` / `japanpost` / `other`。登録前は `carrier`・`carrierName`・`trackingNumber`・`trackingUrl` が null。`trackingUrl` は公式の追跡ページ（`other` は null）。`trackingPrefilled` が false なら URL に番号が入っていない（ヤマト運輸。画面は「番号をコピー」を目立たせる）。URL の定義は `backend/internal/shipping/carriers.go`。
- `eta` は**目安**で、実際の到着日ではない。`basis` は `prefecture`（出品者・買い手の都道府県から計算）か `generic`（どちらかが未設定。2〜4 日）。`earliestAt`・`latestAt` は発送前は null。`myPrefectureMissing` は見ている人自身が未設定のとき true（画面が設定をすすめる）。相手の都道府県は返さない。日数の表は requirements.md「配送の追跡と到着の目安の決定事項」。
- `timeline` は**目安**（実際の荷物の位置ではない）。`state` は `done` / `current` / `upcoming`。実際の状態が優先：発送前は全部 `upcoming`、受取評価以降は全部 `done`、それまで `delivery` は `done` にならない。

#### `POST /transactions/{txId}/ship` — 発送した（出品者）

リクエスト（省略できる。2026-11-02 に追跡番号を追加）：`{ "carrier": "yamato", "trackingNumber": "1234-5678-9012" }`。`carrier`・`trackingNumber` は**2 つそろえて**送る（片方だけは 400）。番号は前後・途中の空白を取り、全角の数字・ハイフンを半角にして、数字とハイフンだけ・数字 8〜20 個かを確かめる。送らなければ追跡番号なしで発送し、あとから `PUT .../tracking` で入れられる。

レスポンス 200：`{ "transaction": {..., "status": "shipped"} }`。買い手に `transaction` 通知（運送会社を入れたときは本文と `payload.carrier` / `payload.carrierName` に運送会社が入る）。
エラー：400（`carrier` が 4 つ以外、番号の形が違う、片方だけ）、403（買い手が呼んだ）、409 `INVALID_TRANSACTION_STATE`（すでに発送済みなど）。発送と追跡番号の保存・通知は 1 つの DB トランザクションで行い、400 のときは発送もしない。

#### `PUT /transactions/{txId}/tracking` — 運送会社と追跡番号を入れる・直す（出品者だけ。2026-11-02 追加）

リクエスト：`{ "carrier": "sagawa", "trackingNumber": "123456789012" }`（2 つとも必須。上の `ship` と同じ確かめ方）。

レスポンス 200：`{ "transaction": {...} }`。はじめて入れたときだけ、買い手に `transaction` 通知（`event` は `tracking`）を入れる（直したときは入れない。`dedupe_key` は `tx:{id}:tracking`）。
エラー：400、401、403（買い手が呼んだ）、404（当事者以外。追跡番号の存在も見せない）、409 `INVALID_TRANSACTION_STATE`（まだ発送されていない）。

**`reminder`（2026-11-03 追加、017）**：Transaction に入る受け取り評価の催促の情報。見ている人の立場で中身が変わる。

```json
"reminder": { "count": 1, "max": 3, "lastSentAt": "2026-11-05T03:00:00Z",
              "pending": false, "canSend": false,
              "blockedReason": "cooldown", "availableAt": "2026-11-06T03:00:00Z" }
```

- 発送済み（`shipped`）以外では、`pending`・`canSend` は false、`blockedReason` は ""、`availableAt` は null。`count`・`max`（3）・`lastSentAt` は常に入る。
- 買い手：`pending` が true なら、催促が届いていて未受取（画面がバナーを出す）。
- 出品者：`canSend` が true なら押せる。押せないときは `blockedReason` が `not_arrived`（到着の予定日の前）/ `cooldown`（前回から 24 時間以内）/ `limit`（3 回送り済み）で、`availableAt` が次に押せる時刻（`limit` は null）。

#### `POST /transactions/{txId}/remind-receive` — 受け取り評価をお願いする（出品者だけ。2026-11-03 追加）

リクエストの本文はなし。買い手に `receive_reminder` 通知（`linkPath` は `/transactions/{id}`、`payload.count` は何回目か、`dedupe_key` は `tx:{id}:receive_reminder:{n}`）を入れる。

レスポンス 200：`{ "transaction": {..., "reminder": {...}} }`

押せる条件（すべてサーバーで確かめる）：状態が `shipped`、到着の目安の最大の日（発送 + `eta.maxDays`。目安が出せなければ発送の 2 日後）をすぎている、前回から 24 時間以上、合計 3 回未満。

エラー：403 `FORBIDDEN`（買い手）、404（当事者以外）、409 `INVALID_TRANSACTION_STATE`（発送前・受け取り済みなど）、409 `REMINDER_TOO_EARLY`（到着の予定日の前）、**429** `REMINDER_COOLDOWN`（前回から 24 時間以内。`Retry-After` ヘッダつき）、409 `REMINDER_LIMIT_REACHED`（3 回送り済み）。`REMINDER_*` の 3 つは `error.fields.availableAt`（次に押せる時刻。ISO 8601。`REMINDER_LIMIT_REACHED` は入らない）を返す。チェックの順番：当事者か（404）→ 立場（403）→ 状態（409）→ 3 回・予定日・24 時間（409/429）。

- **二重送信の防止**：回数・最後の送信時刻を進める「条件つきの UPDATE 1 本」（`WHERE status = 'shipped' AND receive_reminder_count < 3 AND 予定日 <= now AND (last_receive_reminder_at IS NULL OR last_receive_reminder_at <= now - 24 時間)`）が 1 行更新できた 1 つのリクエストだけが、同じ DB トランザクションの中で通知を入れる。同時に来たほかのリクエストは行のロックを待ち、最新の値で条件を見直して 0 行になり、上のエラーを返す。通知は応答の前にすべて入れる（Cloud Run は応答のあと CPU を絞る）。

#### `POST /transactions/{txId}/receive` — 受け取った ＋ 出品者を評価（買い手）

```json
// リクエスト
{ "rating": "good", "comment": "丁寧な梱包でした" }
// レスポンス 200
{ "transaction": { "...": "...", "status": "received" }, "review": { "id": "r-1", "rating": "good" } }
```

エラー：403（出品者が呼んだ）、409 `INVALID_TRANSACTION_STATE`（まだ発送されていない・評価済み）、400（`rating` がない・`good/normal/bad` 以外 → `"rating": "required"/"invalid"`、`comment` が 300 文字より長い → `"too_long"`）

- 評価は 3 段階（`good` 良い / `normal` 普通 / `bad` 悪い。requirements.md）。`comment` は省略できる（前後の空白は取る）。
- 出品者に `review` 通知（「購入者から評価が届きました」）。チェックの順番：当事者か（404）→ 立場（403）→ 入力（400）→ 状態（409）。

#### `POST /transactions/{txId}/seller-review` — 買い手を評価して取引完了（出品者）

```json
{ "rating": "good", "comment": "ありがとうございました" }
```

レスポンス 200：`{ "transaction": {..., "status": "completed"}, "review": {...} }`。エラー：同上（403 は買い手が呼んだとき、409 は受取評価の前）。買い手に `review` 通知（「出品者から評価が届きました」）。

**Transaction の形**（購入の例に足したもの）：`shippingMethod`（購入時の配送方法）、`paymentMethod`（`card` / `konbini` / `balance`。015 より前の取引は `mock`）、`sellerReviewedAt`。`item.price` は取引の価格（購入時のもの）。

**Review の形**：`{ "id", "rating": "good|normal|bad", "comment", "reviewerRole": "buyer|seller", "reviewer": { "id", "displayName" }, "createdAt" }`

**通知**（4.8。一覧は `GET /notifications`）：購入 → 出品者に `transaction`、発送 → 買い手に `transaction`、受取評価 → 出品者に `review`、出品者評価 → 買い手に `review`。取引が完了したとき（出品者評価）は、出品者にも `transaction` の通知「売上金が入りました」（`linkPath` は `/mypage`、`dedupe_key` は `tx:{id}:balance`）。`linkPath` は `/transactions/{id}`、`dedupe_key` は `tx:{id}:purchased` などで、同じ通知は 2 回入らない。

**商品詳細とのつながり**：`GET /items/{itemId}` の ItemDetail に `transactionId` を足した（見ている人がその商品の取引の買い手か出品者なら取引 ID、それ以外は null）。`seller.reviewSummary` は `{ good, normal, bad }`。

#### `GET /users/me/balance` — 売上金と出入りの履歴（015）

売上金 ＝ 自分が出品者の `completed` の取引の価格の合計 − 自分が `balance` で払った購入の価格の合計（保存せず取引から計算。手数料なし。振込はない）。

```json
// レスポンス 200
{ "balance": 4800,
  "history": [ { "transactionId": "t-1", "kind": "sale", "amount": 4800, "itemTitle": "...", "at": "..." },
               { "transactionId": "t-2", "kind": "purchase", "amount": 1000, "itemTitle": "...", "at": "..." } ] }
```

- `kind`：`sale`（＋。`at` は取引の完了時刻）／`purchase`（−。`at` は購入時刻）。`amount` は常に正。新しい順で最新 30 件。
- エラー：401、403 `USER_NOT_REGISTERED`。

### 4.10 DM（買い手からのみ開始）

DM は「購入前の非公開の相談」と「購入後のやりとり」に使う（requirements.md。公開の「質問・コメント」は別に作る）。**始められるのは買い手だけ**で、出品者から先に連絡する方法はない。どの API も、ログインして登録済みの人だけ（`RequireAuth`。未登録は 403 `USER_NOT_REGISTERED`）。

#### `POST /items/{itemId}/dm-threads` — 商品について質問を始める

呼んだ人が必ず買い手になる。1 つの商品・1 人の買い手につきスレッドは 1 つ。**すでにあれば新しく作らず、そのスレッドに `firstMessage` を足して 200 で返す**（同時に 2 回押されても 1 つ。DB の `UNIQUE (item_id, buyer_id)`）。空のスレッドは作らない（最初のメッセージと一緒に作る）。

```json
// リクエスト
{ "firstMessage": "肩幅を教えてください" }
// レスポンス 201（作った）／ 200（すでにあった）
{ "thread": { "id": "d-1", "item": { "id": "i-1", "title": "…", "price": 4800, "status": "listed", "thumbnailUrl": "…", "listedAt": "…" },
              "partner": { "id": "u-1", "displayName": "たくま" },
              "myRole": "buyer", "lastMessageAt": "...", "lastMessage": { "body": "肩幅を教えてください", "mine": true }, "unreadCount": 0 },
  "message": { "id": "dm-1", "senderId": "u-2", "body": "肩幅を教えてください", "createdAt": "..." } }
```

チェックの順番：商品があるか（404）→ 出品者本人か（**403 `SELLER_CANNOT_START_DM`**）→ 見てよい商品か（404）→ 本文（400：空・空白だけ → `"firstMessage": "required"`、1000 文字超 → `"too_long"`。前後の空白は取る）

- **見てよい商品**：出品中（非表示でない）か、売り切れで自分がその取引の買い手。スタンバイ・停止中・非表示・他人に売れた商品は 404（存在を見せない）。
- **すでにスレッドがある人は**、商品が売れた・スタンバイに戻った・非表示になったあとも続けられる。

**Thread の形**：`partner` は相手（自分が買い手なら出品者、出品者なら買い手）。`lastMessage`（追加）は一覧に出す最後のメッセージの先頭 60 文字と、自分が送ったものか。`unreadCount` は相手のメッセージのうち、自分が最後に読んだ時刻より新しいものの数。`item.price` はスタンバイに戻った商品では null。

#### `GET /users/me/dm-threads?itemId=&limit=20&cursor=` — DM 一覧

レスポンス：`{ "items": [Thread], "nextCursor": null }`（`last_message_at` の新しい順）。買い手・出品者の**両方の立場**のスレッドが入る。

- `itemId`（追加）：その商品のスレッドだけにする。商品詳細の「メッセージ（N）」（出品者）や「出品者とのメッセージ」（買い手）に使う。
- `limit` は既定 20・最大 50。

#### `GET /dm-threads/{threadId}` — スレッド 1 件（追加）

レスポンス：`{ "thread": Thread }`。チャット画面の上の商品カードと相手の名前に使う。エラー：404（当事者以外）

#### `GET /dm-threads/{threadId}/messages?before=<messageId>|after=<messageId>&limit=30`

```json
{ "items": [ { "id": "dm-1", "senderId": "u-2", "body": "肩幅を教えてください", "createdAt": "..." } ],
  "nextCursor": null }
```

`items` は**いつも古い順**（チャットの上から下）。`limit` は既定 30・最大 100。

- 何もつけない：最新の `limit` 件。`before=<id>`：その ID より古いもの（さかのぼって読む）。このときの `nextCursor` は「次に `before` に渡す ID」（返した中でいちばん古いもの）。
- `after=<id>`（追加）：その ID より新しいものだけ（**画面が 5 秒ごとに新着を読みに行くのに使う**）。このときの `nextCursor` は「次に `after` に渡す ID」（返した中でいちばん新しいもの。まだ続きがあるときだけ）。
- エラー：404（当事者以外）、400（`before` と `after` を両方つけた → `"after": "conflicts_with_before"`、そのスレッドにない ID → `"before"/"after": "invalid"`、`limit` が範囲外）

#### `POST /dm-threads/{threadId}/messages`

```json
// リクエスト
{ "body": "肩幅は46cmです" }
// レスポンス 201
{ "message": { "id": "dm-2", "senderId": "u-1", "body": "肩幅は46cmです", "createdAt": "..." } }
```

エラー：404（当事者以外）、400（空・1000 文字超。前後の空白は取る）

- 送った人は「ここまで読んだ」ことになる（自分側の `*_last_read_at` も進める）。
- 相手に `dm_message` 通知（下の「通知」）。

#### `POST /dm-threads/{threadId}/read` → 204

自分側の `*_last_read_at` を今にする。**このスレッドの未読の `dm_message` 通知もまとめて既読にする**。エラー：404（当事者以外）

**通知**（4.8。一覧は `GET /notifications`）：新しいメッセージ → 相手に `dm_message`（見出し「メッセージが届きました」、本文「「商品名」について：メッセージの先頭」、`linkPath` は `/dm/{threadId}`、`payload` は `{ threadId, itemId }`）。

- **連投しても通知は 1 件**：`dedupe_key` は `dm:{threadId}:{相手が最後に読んだ時刻（まだなら never）}`。相手が読む（`/read` を呼ぶか、返信する）までは同じキーなので、2 件目以降は入らない。相手が読んだあとの次のメッセージで、また 1 件入る。

**画面**：`/dm/{threadId}` がチャット画面（自分は右・相手は左の吹き出し、上に商品カード、開いたら既読、5 秒ごとに `after` で新着を読む。パソコンは Enter で送信・Shift+Enter で改行）。`/items/{itemId}/dm` はまだスレッドがないときの入口（最初のメッセージで作る）。`/messages` が一覧。リアルタイムは段階2 で WebSocket（5 章）に置きかえる。

**今回はまだ作っていないもの**：AI の自動回答と「出品者本人にも聞く」、詐欺的なメッセージの警告（requirements.md 段階2）、メッセージの削除・通報。

### 4.11 AI（Gemini / Vertex AI）

共通：

- すべて `ai_jobs` に記録（モデル名・プロンプトの版・入出力・トークン数・かかった時間）。
- Gemini には**構造化出力（JSON スキーマ指定）**を使い、カテゴリ・色はマスタのコードの中からしか選べないようにする（`enum` 指定）。
- **写真**は Go が置き場所（`platform/storage` の `Read`）から読んで、画像のバイトとして Gemini に渡す（画面で長い辺 1600px に縮めてあり小さいため。手元の `local` でも同じ形で動く）。**動画**は大きいので、本番は Cloud Storage の `gs://` の場所をそのまま渡す（Go がダウンロードしない）。手元の `local` だけ、20MB までの動画を中身で渡す。
- 使いすぎ防止：1 人 1 時間あたり写真の下書き 30 回・動画の下書き 10 回まで（超えたら 429。`ai_jobs` の行数で数える。失敗した回も数える）。
- モデルは環境変数 `GEMINI_MODEL`（既定 `gemini-3.5-flash`）、リージョンは `GOOGLE_CLOUD_LOCATION`（既定 `asia-northeast1`）。1 回 15 秒（動画の下書きだけ 110 秒）で打ち切り、一時的な失敗（429・5xx・通信切れ）か打ち切りなら、別のリージョン（`GEMINI_FALLBACK_LOCATION`、既定 `global`）で 1 回だけやり直す。
- `GOOGLE_CLOUD_PROJECT` がない設定で起動したときは、AI の API は 502 `AI_UNAVAILABLE` を返す。

#### `POST /ai/listing-drafts/photos` — 写真から出品の下書き（同期）

数秒で終わるので、その場で結果を返す（手元の実測：写真 2 枚で約 3 秒）。

任意の `hint`（`genderTarget`・`fitHeightMin`・`fitHeightMax`）は出品者が決めた条件で、対象・身長を上書きし、文章もそれに合わせる。`hint.soft: true` は**プロフィール由来のゆるいヒント**（出品フォームに写真から直接入ったとき。プロフィールが「どちらも」・その他なら対象は送らない）：指示には足さず、AI が対象を `high` と言い切っているとき・身長に自信があるとき（`low` でない）はそのまま使い、そうでないときだけプロフィールの値で直す。`POST /ai/listing-drafts/video` も同じ `hint` を受ける。

```json
// リクエスト（写真の ID を 1〜10 個。Gemini に見せるのは先頭の 4 枚まで＝料金と待ち時間をおさえるため）
{ "mediaIds": ["m-1", "m-2"] }
// レスポンス 200
{ "jobId": "j-1",
  "draft": { "title": "UNITED ARROWS テーラードジャケット 黒 M", "description": "・黒のテーラードジャケットです\n…",
             "categoryCode": "jacket", "colorCode": "black", "containedColorCodes": [],
             "materialCode": "wool", "brand": "UNITED ARROWS", "sizeLabel": "M",
             "condition": 3, "conditionReason": "目立つ傷や汚れは見当たりません",
             "genderTarget": "mens", "fitHeight": { "min": 165, "max": 175, "source": "ai" },
             "suggestedPrice": 4800,
             "confidence": { "categoryCode": "high", "colorCode": "high", "materialCode": "low", "brand": "high",
                             "sizeLabel": "high", "condition": "medium", "genderTarget": "medium", "fitHeight": "medium" },
             "checkFields": ["materialCode"] },
  "usedMediaIds": ["m-1", "m-2"] }
```

| 項目 | 中身 |
| --- | --- |
| `categoryCode`・`colorCode`・`materialCode` | マスタのコードだけ（カテゴリは子カテゴリだけ）。Gemini にはスキーマの `enum` で選ばせ、さらにサーバーでマスタと照らす。わからない・マスタにないときは失敗にせず `null` |
| `containedColorCodes` | `colorCode` が `multi` のときだけ、含まれている色（`multi` 以外のコード）。それ以外は `[]`。**まだ商品には保存しない**（items に入れる場所がないため。画面で参考として見せるだけ） |
| `brand`・`sizeLabel` | タグ・ロゴで読めたときだけ。読めなければ `null`（作り話をさせない） |
| `condition` | 1〜6（範囲の外なら `null`）。`conditionReason` はその理由（1 文） |
| `fitHeight` | 服の種類・サイズ・丈からの大まかな推定。推定できない（靴など）なら `null`。`source` は必ず `ai` |
| `suggestedPrice` | 中古相場の大まかな目安（100 円単位・300〜9,999,999 円）。わからなければ `null` |
| `confidence` | 項目ごとの自信（`high` / `medium` / `low`） |
| `checkFields` | 出品者に確かめてほしい項目（自信が `low`・空になった・マスタにないコードを捨てた）。画面で黄色く目立たせる |
| `safety` | 出品してよい物かの AI の確認（同じ Gemini の呼び出しで一緒に答えさせる。動画の下書きも同じ）。`level` は `ok` / `caution`（疑い。出品はできる）/ `block`（使用済みの下着・武器・成人向け・服靴以外・明らかな偽物。出品できない）。`reasons` は `counterfeit_suspected` `used_underwear` `not_clothing` `weapon_or_dangerous` `personal_info_visible` `adult_content` `other` のうち当てはまるもの、`note` は短い日本語 1 文。答えがない・選択肢にない `level` は `ok`、選択肢にないコードは捨てる。個人情報・`other` だけの `block` は `caution` に下げる |
| `usedMediaIds` | 実際に Gemini に見せた写真 |

エラー：400（`mediaIds` が空 `photo_required`・11 個以上 `too_many_photos`・形が違う `invalid`・重複 `duplicate`・動画 `photo_only`・アップロード未完了 `not_uploaded`）、403 `FORBIDDEN`（他人の・ない写真）、403 `USER_NOT_REGISTERED`、429 `RATE_LIMITED`、502 `AI_UNAVAILABLE`（Gemini の失敗・時間切れ・読めない答え。画面は「もう一度」ボタンと手入力を出す）

- 呼ぶたびに `ai_jobs` に 1 行（`listing_draft_photo`）。Gemini を呼ぶ直前に `running` で作り、終わったら `succeeded` / `failed`、トークン数、かかった時間を書く（入力のチェックで断ったときは記録しない）。
- 下書きを使って出品するときは、画面が `jobId` を `POST /items` の `aiJobId` に入れる。
- `safety.level` が `block` の下書きの `jobId` で `POST /items` すると、**422 `LISTING_BLOCKED`**（商品は作らない）。判断は `ai_jobs.output.draft.safety` を読むだけで、DB の追加はない。`aiJobId` を付けずに API を直接呼べば止まらない（画面の出品ボタンを止める対策と合わせた、画面経由の出品を守るための仕組み）。

#### `POST /ai/listing-drafts/video` — しゃべるだけ出品（同期。2026-10-31 に非同期の案から変更）

出品者が商品を映しながら話した動画から、写真の下書きと同じ形の下書きを作る。映像に加えて**話した内容**（サイズ感・傷や汚れ・購入時期・着用回数・自分の身長で着たときの感じ など）も説明文などに入れる。映像にも話にもないことは作らない。

**解析が終わるまでこのリクエストの中で待ち、下書きをそのまま返す**（数秒〜数十秒。画面はその間「AIが解析中…」を出す）。

> 設計の変更：以前は「受け付けだけして 202 を返し、Go の goroutine で解析、画面は `GET /ai/jobs/{jobId}` を 2 秒おきに見る」案だった。
> しかし Cloud Run は**応答を返したあと CPU をほぼ止める**ので、応答のあとの goroutine は途中で止まる（DM の AI 回答で実際に起きた。`internal/dm/ai.go` のコメントと PR #15）。
> 「CPU を常に割り当てる」設定や Cloud Tasks は費用・手間が増えるので使わず、リクエストの中で終える。Cloud Run のリクエストの上限（300 秒）より十分短い **120 秒**で打ち切る（Gemini の 1 回の呼び出しは 110 秒まで）。
> 手元の実測（2026-10-31、約 16 秒の 720px の動画・手元のファイルを中身で渡す）：約 4 秒・入力 約 4,100 トークン。

```json
// リクエスト（アップロード済みの動画の ID）
{ "mediaId": "m-9" }
// レスポンス 200
{ "jobId": "j-2", "status": "succeeded",
  "draft": { "...": "写真の下書きと同じ項目（POST /ai/listing-drafts/photos の draft）" },
  "transcript": "これは去年買った紺色のデニムのシャツジャケットです。サイズはLで…",
  "mediaId": "m-9" }
```

- `transcript` は動画で話した内容の AI の聞き取り（話していなければ `""`）。画面は「AIが聞き取った内容」として折りたたんで見せる。`ai_jobs.output` にも残す。
- 説明文の見出しは写真と同じ順に【出品者のコメント】（話した内容。話していなければ見出しごとなし）を足したもの。話した内容は「（出品者より）」と付けて、映像で確かめたことと区別する。
- 動画の渡し方：**本番（`STORAGE_BACKEND=gcs`）は `gs://<バケット>/media/...` の場所をそのまま Gemini に渡す**（Go はダウンロードしない。Vertex AI がバケットから読む。バケットは読み取りが公開なので権限の追加はいらない）。**手元（`local`）は Gemini が手元のファイルを読めないので、20MB までの動画だけ中身（バイト）を渡す**（それより大きいと 502。手元では短い・小さい動画で試す）。
- 下書きを使って出品するときは、写真と同じく `jobId` を `POST /items` の `aiJobId` に入れる。
- 呼ぶたびに `ai_jobs` に 1 行（`listing_draft_video`、プロンプトの版 `listing_draft_video_v1`）。入力（`input`）には動画の ID・保存場所・長さ・渡し方（`gs_uri` / `inline`）だけを入れ、動画そのものは入れない。
- 使いすぎ防止：**1 人 1 時間 10 回まで**（写真より重いので少なめ。失敗した回も数える）。

エラー：400（`mediaId` が空 `required`・形が違う `invalid`・写真 `video_only`・アップロード未完了 `not_uploaded`）、403 `FORBIDDEN`（他人の・ない動画）、403 `USER_NOT_REGISTERED`、429 `RATE_LIMITED`、502 `AI_UNAVAILABLE`（Gemini の失敗・時間切れ・読めない答え・手元で 20MB を超える動画。画面は「もう一度」ボタンと手入力を出す）

#### `GET /ai/jobs/{jobId}` — AI ジョブの状態（作らない）

動画の下書きを同期にしたので、この API はいらなくなった（2026-10-31）。ジョブの記録は `ai_jobs` に残る。

#### `POST /ai/normalize-search` — キーワードの正規化（確認・デモ用）

検索（`GET /items`）の中でも同じ処理を呼ぶ。単体で呼べるのは、検索窓で入力中に「こう解釈します」を見せるため。

```json
// リクエスト
{ "keyword": "くろ じゃけっと 170くらい" }
// レスポンス 200（GET /items の normalized と同じ形。applied はいつも []）
{ "categoryCode": "jacket", "colorCodes": ["black"], "materialCodes": [], "heightCm": 170, "genderTarget": null,
  "remainingKeyword": "", "from": "rule", "applied": [] }
```

エラー：400（`fields.keyword = "invalid"`：空・100 文字超）、403 `USER_NOT_REGISTERED`。Gemini の失敗・時間切れ・使いすぎ（1 人 1 時間 60 回）は**エラーにせず**、ルールで読み取れた分を返す（`from: "rule"`。需要の PR で 502 をやめた）。ブランドは項目にせず `remainingKeyword` に残す。

#### `POST /ai/voice-search` — 声で探す

短い音声（日本語）を、Gemini 1 回で文字起こしと絞り込み条件にする。音声は保存しない（`ai_jobs` にも書かない）。需要は記録しない（画面が結果の条件で `GET /items` を呼んだときの 1 回だけ記録される）。

- リクエスト：`multipart/form-data` の `audio`、または `Content-Type: audio/*` の本文そのまま。形式は webm・mp4・aac・mpeg・wav・ogg。2MB まで
- レスポンス 200：

```json
{ "transcript": "黒のジャケットで170cmくらい、1万円まで",
  "filters": { "category": "jacket", "colors": ["black"], "materials": [], "gender": null, "height": 170,
               "conditionMin": null, "priceMin": null, "priceMax": 10000, "keyword": "" },
  "summary": "ブラック・ジャケット・170cm前後・1万円まで" }
```

エラー：400 `INVALID_AUDIO`、413 `AUDIO_TOO_LARGE`、422 `VOICE_NOT_UNDERSTOOD`（無音・雑音・条件なし）、429 `RATE_LIMITED`（1 人 1 分 10 回）、502 `AI_UNAVAILABLE`（Gemini の失敗・15 秒の時間切れ）。

### 4.12 内部ジョブ（Cloud Scheduler から呼ぶ）

画面からは呼べない。Cloud Scheduler が付ける **OIDC トークン**（Google が発行する「このリクエストはこのサービスアカウントから来た」という証明）を Go で確かめ、決めたサービスアカウント以外は 403。

| パス | いつ | やること |
| --- | --- | --- |
| `POST /internal/jobs/refresh-demand` | 15 分ごと | `demand_snapshots` に書き写す → `on_rank_in` の人に通知 → スタンバイ品への通知（段階2）→ 35 日より古いスナップショットを削除 |
| `POST /internal/jobs/send-demand-digest` | 毎日 9:00（日本時間） | `daily` の人に通知。月曜なら `weekly` の人にも通知 |
| `POST /internal/jobs/cleanup` | 毎日 1 回 | 24 時間紐づかなかったメディアを GCS と DB から削除、90 日より古い `search_events` を削除 |

レスポンス：`{ "ok": true, "snapshotAt": "...", "rows": 312, "notified": 18 }`

---

## 5. 段階2：WebSocket（DM と需要のリアルタイム表示）

段階0・1 は普通の REST ＋ 画面側の定期的な再読み込みで作り、段階2 で WebSocket を足します。REST はそのまま残し、WebSocket は「新しいことが起きたよ」と知らせるだけにします（データを書き込む操作は REST のまま）。

- 接続先：`wss://<Cloud Run の URL>/api/ws`（Cloud Run は WebSocket に対応。1 接続はリクエストのタイムアウト（既定 5 分）で切れるので、切れたら画面が自動でつなぎ直す。**需要のリアルタイム表示は 5.1 に作った**。DM などはまだ）
- ブラウザの WebSocket はヘッダーを付けられないので、**つないだ直後の最初のメッセージでトークンを送る**
- Cloud Run のインスタンスが複数になると「A のサーバーにつないだ人」に「B のサーバーで起きたこと」が届かないので、PostgreSQL の `LISTEN / NOTIFY` でサーバー同士に知らせる

メッセージの形（すべて `type` で見分ける）：

```json
// 画面 → サーバー
{ "type": "auth", "token": "<Firebase ID トークン>" }
{ "type": "subscribe", "channel": "dm:d-1" }          // DM スレッドを開いたとき
{ "type": "subscribe", "channel": "demand:rankings" } // ホットタブを開いたとき
{ "type": "unsubscribe", "channel": "dm:d-1" }
{ "type": "ping" }

// サーバー → 画面
{ "type": "auth.ok", "userId": "u-1" }
{ "type": "dm.message", "threadId": "d-1",
  "message": { "id": "dm-3", "senderId": "u-2", "body": "購入します", "createdAt": "..." } }
{ "type": "dm.read", "threadId": "d-1", "readerRole": "seller", "readAt": "..." }
{ "type": "demand.updated", "snapshotAt": "...", "top": [ { "rank": 1, "label": "…", "peopleLabel": "12人" } ] }
{ "type": "demand.genre", "genreKey": "jacket:black:170:mens", "peopleLabel": "13人" }  // 人数が変わった瞬間
{ "type": "notification.created", "notification": { "id": "n-9", "type": "likely_item", "title": "…" } }
{ "type": "pong" }
{ "type": "error", "code": "UNAUTHENTICATED" }
```

人数のリアルタイム表示でも **3 人未満は「少数」** のまま（`peopleCount` は送らず `peopleLabel` だけ送る）。

### 5.1 需要のリアルタイム表示（作った：2026-11-05）

`GET /api/ws`（WebSocket にアップグレード）。誰が探しているかは送らず、**REST と同じ言葉**（`peopleLabel`。3 人未満は「少数」、0 人は null）だけを送る。`peopleCount` は送らない。

接続の決まり

- Origin：ブラウザからの接続は、CORS と同じ許可リスト（`ALLOWED_ORIGINS`）にある Origin だけ（それ以外は 403）。Origin のない接続（ブラウザ以外）は通す（Cookie を使わず、トークンで守るため）
- 認証：**つないだ直後の最初のメッセージ**で `{"type":"auth","token":"<Firebase ID トークン>"}`（URL にトークンを載せない）。`token` を省くとゲスト（トークンなし）で、`item:` `items:` の購読だけできる。ゲストの Firebase 匿名ログインはトークンがあるので、ふつうに使える。トークンが正しくなければ `error` を送って閉じコード 4401。最初のメッセージが `auth` でない・10 秒来ないときも閉じる
- 上限：1 サーバー 200 本（超えると 503）。1 つの接続で見られる商品は 100 まで（1 回の subscribe は 50 まで）。10 秒に 40 通を超えると閉じる
- 費用の見張り：何も送らない（subscribe・unsubscribe・ping のどれも）まま 10 分で閉じコード 4408。サーバーから 30 秒ごとに WebSocket の ping（heartbeat）。1 接続は最長 270 秒で閉じコード 1001（Cloud Run のタイムアウトの手前。画面がつなぎ直す）

画面 → サーバー

```json
{ "type": "auth", "token": "<ID トークン。ゲストなら省く>" }   // 最初の 1 通だけ
{ "type": "subscribe", "topic": "item:<itemId>" }                 // 商品詳細
{ "type": "subscribe", "topic": "items:<id>,<id>,..." }          // 見えているカード（50 まで）
{ "type": "subscribe", "topic": "seller:me" }                     // 自分の出品中の商品と出品の分析の合計（ログイン必須）
{ "type": "unsubscribe", "topic": "..." }
{ "type": "ping" }
```

サーバー → 画面

```json
{ "type": "ready", "authenticated": true }
{ "type": "subscribed", "topic": "item:..." }  // unsubscribed も同じ形
{ "type": "demand", "itemId": "…", "peopleLabel": "8人" }   // 購読した直後（いまの値）と、変わったとき。0 人は peopleLabel: null
{ "type": "seller",
  "seekers": { "count": 11, "label": "11人" },               // 出品中の商品ごとの人数の合計（insight と同じ数え方）。count は 3 人以上のときだけ
  "items": [ { "itemId": "…", "count": null, "label": "少数" } ] }
{ "type": "pong" }
{ "type": "error", "code": "UNAUTHENTICATED | BAD_TOPIC | BAD_MESSAGE | TOO_MANY | AUTH_REQUIRED | INTERNAL", "topic": "…" }
```

閉じコード：4401（トークンが正しくない。同じトークンでは再接続しない）・4408（アイドル。次の操作があるまでつなぎ直さない）・1001（最長時間。すぐつなぎ直す）。

しくみ

1. 需要ログ（検索・0 件・いいね・保存・公開の質問など。閲覧は除く）を書いた**リクエストの中で** `NOTIFY demand_events`（db-design.md）
2. 画面が 1 つ以上つながっているサーバーだけが `LISTEN` する（サーバーごとに専用の接続 1 本）。受けると約 1 秒まとめてから、購読中の商品の人数を 1 回の SQL（`CountSeekersForItems`）で数え直す
3. 前に送った言葉から変わった商品だけ、**その商品の購読者にだけ**送る（`seller:me` は合計か商品ごとの人数が変わったときだけ）。Cloud Run が 2 台でも、どちらの台につないだ画面にも届く（NOTIFY は全台に届くため）
4. ホットのランキング・ホームのお誘いは 15 分ごとの集計なので、WebSocket では送らない（`rankings` トピックは作っていない）

## 追記（2026-10-30）：価格提案と DM の AI 自動回答（段階 2）

### 値下げ交渉の設定（4.4 の POST / PATCH /items と ItemDetail）

- 入力に `priceNegotiation`（`"ok"` / `"none"`、省略すると `"ok"`）と `priceNegotiationMin`（「〇円まで」。`ok` のときだけ・価格以下）。PATCH で `priceNegotiation` を送るときは `priceNegotiationMin` も一緒に置きかわる（送らなければ下限なし）。
- エラー：`priceNegotiation: invalid`、`priceNegotiationMin: not_allowed`（none なのに下限）/ `out_of_range` / `above_price`。
- ItemDetail に `priceNegotiation` と `priceNegotiationMin`（出品者本人にだけ値が入る。ほかの人には null）。
- 出品中の商品の価格を PATCH で下げると、いいね・保存した人に `price_drop` の通知（2026-11-01 から 1 人 1 商品・新しい価格ごとに 1 件。末尾の追記を参照）。価格提案の「¥X に変更」もこの PATCH を使う（専用の apply API は作らない）。

### `GET /items/{itemId}/price-suggestion`（○・出品者本人のみ・出品中のみ）

```json
{ "itemId": "...", "action": "lower", "currentPrice": 9800, "suggestedPrice": 8400,
  "timing": "今日の夜（21時ごろ）",
  "reasons": [ { "key": "people", "label": "この1週間で探している人", "value": "6人（その前の1週間 3人）" },
               { "key": "budget", "label": "探している人の予算の中心", "value": "¥6,250" }, "…" ],
  "message": "（Gemini が根拠だけから書いた 1〜3 文。失敗したら決まった文）", "messageSource": "ai",
  "confidence": "medium", "genre": "ブラック・ジャケット" }
```

- エラー：404（ない・他人の・非表示の商品）、409 `ITEM_NOT_LISTED`、403 `USER_NOT_REGISTERED`。
- 決め方はルール（backend/internal/ai/price.go の定数）。Gemini は説明文だけ。説明文に材料にない数字があれば使わず決まった文にする。同じ商品・同じ根拠なら 1 日 1 回だけ Gemini を呼ぶ（ai_jobs をキャッシュに使う）。1 人 1 時間 60 回を超えたら決まった文。
- 「このままにする」は画面の localStorage に 7 日覚える（サーバーには保存しない）。

### DM の AI 自動回答（4.10）

- Message に `senderKind`（`"user"` / `"ai"`）と `escalatedAt` を追加。AI のメッセージの `senderId` は出品者。
- 買い手がメッセージを送ると、保存のあとで裏で AI が「商品のデータ（タイトル・説明・サイズ・素材・色・状態・合う身長・配送・価格・値下げ交渉の設定）だけで答えられるか」を決め、答えられるときだけ AI のメッセージを入れる（答えられないときは何も入れない）。送信の応答は待たせない。画面は定期読み込みで受け取る。
- 値下げ交渉を受け付けない商品への値下げのお願いは、Gemini を呼ばずに決まった文で断る（言い回しが辞書にないときは Gemini の判定で断る）。「〇円まで」より低い希望の金額は断る（下限の金額は書かない）。それ以外の値下げの相談は出品者に任せる。
- AI のメッセージは出品者の未読・DM 通知に数えない。
- `POST /dm-threads/{threadId}/messages/{messageId}/escalate`（○）：「出品者本人にも聞く」。そのスレッドの買い手だけ（出品者は 403 `ONLY_BUYER_CAN_ESCALATE`、ほかの人・AI 以外のメッセージは 404）。レスポンス `{ "message": Message }`。出品者に `dm_escalation` の通知（同じメッセージで 1 回）。スレッドを開くと（POST .../read）この通知も既読になる。
- 1 人 1 時間 20 回まで Gemini で答える（超えたら答えない）。ai_jobs に `dm_auto_answer` で記録（output.decision に理由）。

## 追記（2026-10-30）：公式の情報をAIで調べる（4.11）

### `POST /ai/official-info`（○）

出品・編集の画面で、ブランドを入れると押せる「公式の情報をAIで調べる」。Gemini（`gemini-3.5-flash`・`asia-northeast1`）に **Google 検索（Grounding with Google Search）** を使わせ、その商品の「型（モデル）」の公式の情報を調べる。同期で 5〜15 秒ほど。

```json
// リクエスト（brand だけ必須）
{ "brand": "THE NORTH FACE", "title": "マウンテンライトジャケット", "categoryCode": "jacket", "modelNumber": "NP62236" }
// レスポンス
{ "jobId": "...",
  "facts": [ { "label": "素材", "value": "表地：ナイロン100%（裏側：ePTFE）、裏地：ポリエステル100%",
               "sourceTitle": "naturum.co.jp", "sourceUrl": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/..." } ],
  "searchSuggestions": { "renderedContent": "<style>…</style><div class=\"container\">…</div>", "webSearchQueries": ["NP62236 定価", "…"] } }
```

- `label` は「正式な商品名・型番・素材・定価・発売時期・シーズン・原産国・サイズ表・重さ・機能・特徴」のどれか（この順に並ぶ）。最大 8 つ、値は 120 文字まで。見つからなければ `facts: []`（Gemini が検索しなかったときは `searchSuggestions: null`）。
- **出典のない情報は返さない**：Gemini には 1 行に 1 つ「【項目】値」の形で書いてもらい、Google 検索の根拠（`groundingSupports`）が**値の部分**に重なっている行だけを残す。`sourceUrl`・`sourceTitle` は Gemini の文章からではなく根拠の情報（`groundingChunks`）から取る。形が違う行・決めた項目以外の行も捨てる。
- JSON で答えさせない理由：構造化出力（JSON スキーマ）と Google 検索を一緒に使うと、このモデルでは `groundingChunks`・`groundingSupports` が返ってこなかった。文章の中に JSON を書かせても同じだった（2026-10-30 に手元で確認）。
- プロンプトのきまり：その型の商品一般の情報だけ（出品される中古の 1 点のことは書かない）、推測しない、見つからなければ何も返さない、やさしい日本語。
- **画面のきまり**：「AIが調べた公式の情報（確認してください）」として、チェックボックス（最初は外れている）・出典のリンク（新しいタブ）つきで見せる。チェックしたものだけ「チェックしたものを説明文に足す」で説明文の最後に【公式の情報】として足す（1000 文字を超えるなら足さずに知らせる）。中古品は公式の情報と違うことがある、と 1 行添える。
- **Google 検索の候補**：根拠つきの答えを見せるときは、`searchSuggestions.renderedContent` を**中身を変えずに**、結果のカードと同じ幅で必ず見せる。画面の文書には入れず、`sandbox="allow-popups allow-popups-to-escape-sandbox"` の iframe（`srcdoc`）の中に出す（`allow-scripts` は付けない。中身は HTML と CSS だけ。タップすると Google の検索結果が新しいタブで開く）。
- 使いすぎ防止（無料の範囲で使うため）：1 人 1 時間 10 回まで（429 `RATE_LIMITED`）、アプリ全体で 1 日（日本時間）30 回まで（429 `DAILY_LIMIT_REACHED`）。どちらも `ai_jobs`（`job_type = 'official_info'`）の行数で数える。失敗した回も数える。Gemini 3 の Google 検索は月 5,000 回の検索まで無料で、1 回の呼び出しで 0〜5 回検索するため（30 回 × 31 日 × 5 ≒ 4,650 回）。
- `ai_jobs` に `official_info` で記録（入力・Gemini の生の答え・返した facts・捨てた行の数・検索した言葉）。
- エラー：400（`brand: required`・`too_long`、`title: too_long`、`modelNumber: too_long`、`categoryCode: invalid`）、403 `USER_NOT_REGISTERED`、429 `RATE_LIMITED` / `DAILY_LIMIT_REACHED`、502 `AI_UNAVAILABLE`。
- **DM の AI 自動回答はウェブを検索しない**（これまでどおり商品のデータだけで答える）。出品者が説明文に足した公式の情報は、説明文の一部として DM でも使われる。

## 追記（2026-10-31）：4.13 公開の「質問・コメント」

商品ページと動画フィード（「質問」のシート）に出る、**みんなに見える**質問・コメント（requirements.md「試作レビューからの追加」）。DM は「購入後のやりとり」と「非公開の相談」に使う。持ち主は comment モジュール（`internal/comment`、テーブルは db-design.md 追記 010）。

**Comment の形**

```json
{ "id": "c-1", "authorKind": "buyer", "author": { "displayName": "ゆか" }, "body": "肩幅は何cmですか？",
  "deleted": false, "createdAt": "2026-10-31T03:00:00Z", "mine": true, "canDelete": true, "likeCount": 2, "likedByMe": false,
  "replies": [ { "id": "c-2", "authorKind": "ai", "author": null, "body": "肩幅は46cmです。", "deleted": false,
                 "createdAt": "...", "mine": false, "canDelete": false, "likeCount": 0, "likedByMe": false } ] }
```

- `authorKind`：`buyer`（出品者以外）/ `seller`（その商品の出品者。画面は「出品者」の印）/ `ai`（AI の回答。画面は「AIの回答」）。
- 出すのは**表示名だけ**（ユーザー ID・身長・性別などは出さない）。`mine`・`canDelete` は見ている人から見た値。
- 返信は 1 段だけ（質問の `replies` に古い順。返信への返信はない）。
- 消したコメント：返信が残っている質問だけ `deleted: true`・`body: null`・`author: null` で残る（画面は「削除されたコメント」）。返信のない質問・消した返信は一覧から消える。質問を消すと、その質問への AI の回答も消える。

#### `GET /items/{itemId}/comments?limit=20&cursor=...`（△）

レスポンス：`{ "items": [Comment], "nextCursor": null, "count": 3 }`。`items` は質問（いちばん上の段）を**新しい順**に `limit` 件（既定 20・最大 50）、続きは `cursor`（keyset：作った時刻・ID）。`count` は人が書いた・消していないコメント（質問 ＋ 返信）の数。**AI の回答は数えない**（動画フィードの `commentCount` と同じ）。

- 見え方は商品詳細と同じ：出品中・売り切れは誰でも（ログインなしでも）読める。スタンバイ・停止中は出品者だけ。非表示・ない商品は 404。
- ログインして 1 ページ目を開くと、その商品の自分あての通知（出品者：`item_comment`、質問した人：`comment_reply`）を既読にする。
- エラー：400（`limit` が範囲の外・`cursor` が壊れている）、404。

#### `POST /items/{itemId}/comments`（○）

```json
// リクエスト（parentId は返信のときだけ。source は detail / feed で省略可）
{ "body": "肩幅は何cmですか？", "parentId": null, "source": "feed" }
// レスポンス 201（AI が答えたときは aiAnswer。comment.replies にも入っている）
{ "comment": Comment, "aiAnswer": Comment | null }
```

チェックの順番：登録済みか（403 `USER_NOT_REGISTERED`）→ 入力（400：`body` が空・空白だけ → `required`、300 文字超 → `too_long`、`parentId` の形 → `invalid`、`source` → `invalid`）→ 商品が見えて書けるか（出品中・売り切れだけ。ほかは 404）→ 返信先（同じ商品の・消していない・いちばん上の段の質問だけ。ほかは 404）→ 回数（1 人 1 時間 20 件。超えたら 429 `RATE_LIMITED`）→ **投稿の前のチェック**（422 `COMMENT_REJECTED`）→ 保存。

**投稿の前のチェック**（リクエストの中で行う。止めたコメントは保存しない）

| 止めるもの | `fields.body` | 画面に出す文（`message`） |
| --- | --- | --- |
| 電話番号・メールアドレス・LINE や SNS の ID・ほかのサイトの URL、アプリの外での取引の誘い（「直接取引」「振込」など） | `contact_info` | 連絡先や外部での取引のお誘いはできない、取引はアプリの中で |
| 値下げのお願い（値下げ交渉を**受け付けない**商品） | `discount_not_accepted` | 出品者が「値下げ交渉は受け付けない」と設定している |
| 値下げのお願い（値下げを**相談できる**商品） | `discount_ask_privately` | 値下げの相談はみんなに見えるコメントではなく、出品者へのメッセージ（非公開）で（画面はメッセージ（DM）へのリンクも出す） |
| 乱暴な言葉 | `abusive` | やわらかい言い方に書き直して |

1. まず**決まったルール**（正規表現。`internal/comment/moderation.go`）。全角の数字・英字も半角にしてから見る。ここで止まれば Gemini は呼ばない。ふつうの質問を誤って止めないよう、はっきりした言葉だけにしている（「おまけ」「〜したばかり」などは止めない）。
2. ルールで止まらなかったもののうち、**必要なときだけ Gemini**：
   - 出品者以外の**質問（いちばん上の段）**：いつも。チェックと「AIの回答」を **1 回の呼び出し**でまとめて行う（`ai_jobs.job_type = 'comment_answer'`）。
   - 出品者の書き込み・返信：長い数字・英字の並びや「連絡」「直接」「サイト」などの目印があるときだけ、チェックだけを頼む（`comment_moderation`）。
   - 出品者自身の書き込みは値下げの判定では止めない。
3. **Gemini が失敗・時間切れ（20 秒）・回数の上限**（`comment_answer` 1 人 1 時間 20 回、`comment_moderation` 30 回）なら、ルールの結果だけで**通す**（AI が止まっていても、みんなが書けなくならないように）。そのときは AI の回答も付かない。

**AI の回答**（DM の自動回答と同じ考え方。DM の AI はそのまま）：材料は**商品のデータだけ**（タイトル・説明・サイズ・素材・色・状態・合う身長・配送・価格・値下げ交渉の設定。ウェブは検索しない）。データにはっきり書かれているときだけ 1〜2 文で答え、材料にない数字が入った答えは出さない（作り話を出さない）。答えられなければ何も付けない（出品者の返事を待つ）。AI の回答は質問への返信（`author_kind = 'ai'`、`ai_job_id` つき）として保存し、通知はしない。

- **なぜ投稿の API の中で答えるか**：チェックはどうしても保存の前に要り、その同じ 1 回の呼び出しで答えも作れるため（DM のように別の API で答えると、Gemini を 2 回呼ぶことになる）。手元の計測で 1 回 0.6〜1.1 秒（入力 約 640 トークン・出力 約 20 トークン）。Cloud Run は応答のあと CPU をほぼ止めるので、裏の goroutine では答えない（DM と同じ理由）。

**通知**（`linkPath` はどちらも `/items/{itemId}`、`payload` は `{ itemId, commentId }`。`dedupe_key` はコメントの ID なので、同じコメントで 2 回は送らない。連投は 1 時間 20 件までに抑えている）

- 出品者以外が書いた → 出品者に `item_comment`（「商品に質問・コメントが届きました」）。AI の回答では送らない。
- 出品者が質問に返信した → 質問した人に `comment_reply`（「出品者が質問に答えました」）。

**需要ログ**：出品者以外の質問（いちばん上の段）は、その商品のジャンルで `comment`（重み 2）を書く（3 章）。

#### `DELETE /comments/{commentId}`（○）→ 204

書いた人と、その商品の出品者だけが消せる（ほかの人は 403 `FORBIDDEN`）。AI の回答は出品者だけ。ない・もう消した・見えない商品のコメントは 404。

#### `POST /comments/{commentId}/report`（○）→ 204

だれでも通報できる（`{ "reason": "..." }` は省略可・200 文字まで）。同じ人・同じコメントは何度押しても 1 回分。運営が見る画面はまだない（`item_comment_reports` に残るだけ）。エラー：400（`reason: too_long`）、404。

#### コメントへのいいね（2026-10-31 追加）

`PUT /comments/{commentId}/like`（○）でいいね、`DELETE /comments/{commentId}/like`（○）で外す。レスポンス 200：`{ "liked": true, "likeCount": 3 }`。何度呼んでも 1 回分（外すときは、いいねしていなくても 200）。

- 人が書いたコメントだけ（**自分のコメントは 409 `CANNOT_LIKE_OWN_COMMENT`、AI の回答は 409 `CANNOT_LIKE_AI_ANSWER`**）。消したコメント・見えない商品のコメントは 404。出品者も、自分の商品のほかの人のコメントにはいいねできる。
- Comment の `likeCount`・`likedByMe`（AI の回答・消したコメントはいつも 0・false）。商品詳細と動画フィードのシートの両方に出る。
- **需要ログには書かない**（コメントへの共感で、その商品・ジャンルを探している合図ではないため）。

#### 値下げのお願い（2026-10-31 見直し）

専用の「値下げをお願いする」ボタンは**作らない**（オーナー決定）。公開のコメントでの値下げのお願いは、どの商品でも投稿の前のチェックで止める。値下げ交渉を受け付けない商品は「受け付けない設定です」、相談できる商品は「出品者へのメッセージ（DM。非公開）で相談して」と出し、画面はメッセージの画面へのリンクを出す（DM の AI は「〇円まで」より低い希望をすでに断れる）。

## 追記（2026-11-01）：需要の見える化

「探している人」の数え方は db-design.md の追記（2026-11-01）。言葉にするのは demand の `SeekerLabel` だけ（0 人 → 出さない／null、1〜2 人 → `"少数"`、3 人以上 → `"8人"`）。正確な人数・誰が探しているかは、どの API でも出さない。数えるのは 1 回の SQL で、一覧でも商品ごとに SQL を投げない。

**既存の API に足した項目**

| API | 足した項目 |
| --- | --- |
| `GET /items`・`GET /users/me/likes`・`GET /users/me/saved-items` | 各商品に `demandPeopleLabel`（いなければ省く）。どの並び順でも |
| `GET /items/{itemId}` | `demandPeopleLabel`（いなければ null） |
| `GET /feed/videos` | 各動画に `demandPeopleLabel`（いなければ null） |
| `GET /users/me/items` | `demandPeopleLabel`、`viewCount`（見た人の数）、`saveCount`（保存した人の数）。出品者本人の一覧なので数を出してよい |
| `PUT /items/{itemId}/like` | `countedAsDemand`：このいいねを需要として数えたか（新しいいいねで、需要ログを書けたとき）。画面はこれが true のときだけ「需要として数えます」と出す |

#### `GET /users/me/demand-highlight`（○）— ホームの「あなた向けの需要（出品のお誘い）」

最新の集計回の 3 人以上のジャンルから 1 つ選ぶ（選び方は requirements.md の決定事項 2026-11-01）。なければ `{ "genre": null }`（画面はカードを出さない）。

```json
{ "genre": { "...": "DemandGenre" },
  "message": "12人が『ネイビーのジャケット 170cm前後・メンズ』を探しています",
  "reason": "history" }   // history（出品・購入に近い）/ body（身長・好みに合う）/ top（いちばん多い）
```

#### `GET /demand/seekers?category=jacket&color=navy&gender=mens&heightMin=165&heightMax=175`（○）— 出品フォームの「この条件を探している人」

`category` は必須。`gender` は省くと `unisex`。`heightMin`・`heightMax` は 100〜230（両方あるときだけ身長で絞る）。**自分の行動は数えない**。ただし `includeMe=true` を付けると自分も数える（さがす画面の「この条件を探している人」。検索した本人も需要の 1 人で、ホット・商品の札と同じ「出品者以外の全員」の数え方にそろえるため。2026-11）。

```json
{ "peopleCount": 7, "peopleLabel": "7人", "budgetCenter": 5000 }
// 3 人未満：{ "peopleCount": null, "peopleLabel": "少数", "budgetCenter": null }
// 0 人　　：{ "peopleCount": null, "peopleLabel": null,  "budgetCenter": null }
```

`budgetCenter` は 3 人以上で、かつ予算（価格帯）を入れていた人が 3 人以上のときだけ（500 円単位）。エラー：400（`category` がない・数字が範囲外）、401、403（未登録）。

#### `GET /feed/from-my-searches`（○）— 作った（形を簡単にした）

自分の過去 30 日の検索・0 件・検索条件の保存の条件（db-design.md の「当てはまる」と同じ決まり）に合い、**その検索のあとに出品された**出品中の他人の商品を、新しい順に最大 20 件。レスポンスは `{ "items": [ItemSummary], "nextCursor": null }`（4.4 の案の `becauseOf` はまだ付けない。続きの読み込みもなし）。「需要に含めない」の人は需要ログがないので空。

**記録のきまりは変えていない**：需要ログは今までどおり応答を返す**前に**同じリクエストの中で書く（Cloud Run は応答のあと CPU を絞るため、応答のあとの goroutine は使わない）。重み（`demand_event_weights`）も変えていない。Gemini は使わない。

## 追記（2026-11-01）：出品フォームの価格のグラフ・3 つの作戦・値下げのお知らせ

### `GET /demand/price-insight?category=jacket&color=navy&gender=mens&heightMin=165&heightMax=175&price=4000`（○）— 出品フォームの「価格の目安」

- 条件（category 必須、ほかは省略可）と合わせ方は `GET /demand/seekers` と同じ（見ただけの行動は数えない・**自分の行動と自分の出品は数えない**）。`price`（300〜9,999,999）は出品者が入れた価格で、送ると `budget.entered` を返す。
- 任意の `itemId`（商品詳細の「着なくなったら」・値下げ交渉のシート）：付けると、外す人を「見ている人」ではなく**その商品の出品者**にする。商品の札の「探している人」（`CountSeekersForItems`）と同じ数え方になり、同じ人数になる（付けないと見ている人の検索を外すので 1 人ずれることがある）。形が違う `itemId` は 400（`itemId: invalid`）、商品がなければ付けないときと同じ
- 数字はすべて SQL と Go で作る（**Gemini は呼ばない**。説明の文も決まった文）。1 回で SQL は 3 本（予算・日ごと・ライバル。どれも既存のインデックス）。マイグレーションなし。
- **k = 3**：探している人が 3 人未満、または予算を入れていた人が 3 人未満なら、予算のグラフと作戦は出さない（`budget.available: false`、`reason: few_people / few_budgets`）。グラフの各点・日ごとの人数・作戦の「届く人」でも、1〜2 人は `people: null`・`label: "少数"`。1 人ずつの予算は返さない。

```json
{
  "peopleCount": 9, "peopleLabel": "9人",
  "budget": {
    "available": true, "budgetPeople": 6, "center": 6500,
    "points": [{ "price": 3000, "people": 6, "label": "6人" }, { "price": 7000, "people": null, "label": "少数" }],
    "entered": { "price": 4000, "people": 5, "label": "5人" }
  },
  "outlook": {
    "available": true,
    "days": [{ "date": "2026-10-19", "people": 0, "value": null, "label": "0人" }],
    "forecast": [{ "date": "2026-11-02", "people": null, "value": 0.7, "label": "少数" }],
    "trend": "flat", "summary": "次の7日は、1日あたり 3人未満の見通しです（横ばい）", "note": "過去14日の…"
  },
  "rivals": { "count": 2, "priceMedian": 5300 },
  "strategies": [
    { "key": "fast", "label": "早く売る", "price": 5600, "reachPeople": 4, "reachLabel": "4人", "ease": "売れやすい", "note": "…" },
    { "key": "balanced", "label": "バランス", "price": 6300, "reachPeople": 3, "reachLabel": "3人", "ease": "ふつう", "note": "…" },
    { "key": "high", "label": "高めに粘る", "price": 7300, "reachPeople": null, "reachLabel": "少数", "ease": "時間がかかりそう", "note": "…" }
  ]
}
```

- `budget.points`：「予算がその価格以上の人」を、予算の 10%〜90% のあたり（入れた価格も入るように）をきりのよい刻みで約 12 点。予算は 1 人 1 つ（`/demand/seekers` の予算の中心と同じ作り方）。
- `outlook`：直近 14 日（日本時間。今日を含む）の「その日に探した人」と、次の 7 日の見通し。見通しは**ふつうの最小二乗法の直線**を伸ばしただけ（0 より下にしない）。`trend` は 1 週間の変化が平均の ±15% を超えるかで up / down / flat。探している人（30 日）が 3 人未満なら `available: false`。
- `rivals`：いま出品中の、カテゴリ・色が同じ（色の指定がなければ問わない）、対象が合う、合う身長の幅が重なる（±2cm）商品。出品中の価格はもともと公開なので件数が少なくても出す（中央値は 100 円単位）。
- `strategies`：予算の百分位（25%・50%・75%）→ それぞれ「予算のおよそ 4 人に 3 人／半分／4 人に 1 人に届く価格」。1 万円未満は 100 円、1 万円以上は 500 円単位に丸め、最低 300 円。似た商品が 5 件以上なら 5% 下げる。`ease` は届く割合（60% 以上「売れやすい」、35% 以上「ふつう」、それ未満「時間がかかりそう」。似た商品が 10 件以上なら 1 段下げる）。予算のデータが足りなければ空の配列（画面は AI の下書きの価格や似た商品の中央値を代わりに出す）。

### 値下げのお知らせ（4.4 の PATCH /items と ItemDetail。2026-10-30 の追記を置きかえ）

- 出品中のまま価格を**下げた**ときだけ、いいね・保存した人（出品者は除く）に `price_drop` の通知。値上げ・同じ価格・スタンバイとの行き来では出さない。
- 編集のリクエストの中で同期的に、**1 回の SQL でまとめて**入れる（返事のあとの goroutine は使わない）。送り先は多くても 500 人（保存した人 → 新しくいいね・保存した人 を先に）。
- 重複よけは **商品＋新しい価格**（dedupe_key = `price_drop:{itemId}:{newPrice}`）。下げて戻してまた同じ価格に下げても同じ人には 2 回届かない。もっと下げたら届く。
- 画面の一言は今までどおり「いいね／保存した商品『…』が値下げされました」＋「¥5,200 → ¥4,500」。押すと商品詳細。
- ItemDetail に `priceDropAudienceLabel`（出品者本人・出品中のときだけ。いいね・保存した人の数を「8人」／「少数」。0 人と他人には null）。編集画面に「値下げすると、いいね・保存した 8人にお知らせが届きます」と出す。

## 追記（2026-11-01）：出品者向けの需要マップ

### `GET /demand/map?dim=color|height&gender=mens|womens`（△）— ホットの「需要マップ」

「いま何を出品すれば売れそうか」を 1 画面で見せる。行 ＝ カテゴリ（子カテゴリ）、列 ＝ 色か身長、マス ＝ 探している人。

- **ログインしなくても見られる**（`GET /demand/rankings` と同じ OptionalAuth）。ログインしているときは**自分の行動と自分の出品を数えない**（出品フォームの `GET /demand/seekers` と同じ数になるように）。
- `dim`：`color`（既定。17 色）か `height`（〜155・160・165・170・175・180〜。需要ログの 5cm のまとまりを使い、155 以下と 180 以上はまとめる）。`gender`：`mens` / `womens`。省くと「すべて」。画面の既定は、プロフィールのよく着る服（メンズ → mens、レディース → womens、ほか → すべて）。
- マスの「探している人」の当てはめ方は `GET /demand/seekers` と同じ（過去 30 日・見ただけの行動は数えない・同じ人は 1 人）：同じ子カテゴリかその親カテゴリで探した人のうち、**色（身長）を指定していない人と、その列の色（身長）を選んだ人**。そのため「色の指定なし」の人はどの色の列にも入る（その色の商品を出せば、その人にも届くため）。
- 行は、カテゴリ全体の探している人（同じ人は 1 人）が多い順に**上位 8 つ**。列は、その 8 行のどこかに人がいる列だけ（マスタの順）。
- `listedCount`：いま出品中（`status = 'listed'`・非表示でない）の、同じ子カテゴリで、色が同じ（身長なら合う身長の幅 ±2cm がその列に届く。幅のない商品はどの列にも数える）、対象が合う商品の数。出品中の商品はもともと公開の情報なので、そのままの数を出す。
- **k = 3**：探している人が 3 人未満のマス・行は `peopleCount: null`、`peopleLabel: "少数"`（0 人は `null`）。`budgetCenter` は 3 人以上で、かつ予算を入れていた人が 3 人以上のマスだけ（500 円単位）。`level`（色の濃さ）：0 = いない、1 = 少数（いちばん薄い）、2〜4 = 3 人以上のマスを、いちばん多いマスに比べて 3 段階（1/3 まで・2/3 まで・それより上）。濃さからも 3 人未満の人数は分からない。
- `short`（品薄）：**探している人が 3 人以上で、探している人 ÷（出品中の数 ＋ 1）が 2 以上**。例：3 人・0 件 → 品薄、4 人・1 件 → 品薄、5 人・2 件 → ちがう。
- SQL は 2 本（マスごとの探している人 `DemandMapPeople`・マスごとの出品中の数 `DemandMapSupply`）。インデックスは今あるもの（`search_events_created_idx`、`items_listed_filter_idx`）を使う。**マイグレーションなし**。Gemini は使わない。

```json
{
  "dim": "color",
  "gender": null,
  "columns": [{ "code": "black", "label": "ブラック", "hex": "#000000" }, { "code": "navy", "label": "ネイビー", "hex": "#1F2A44" }],
  "rows": [
    {
      "category": { "code": "down_jacket", "nameJa": "ダウンジャケット" },
      "peopleCount": 6, "peopleLabel": "6人",
      "cells": [
        { "column": "black", "peopleCount": null, "peopleLabel": null, "listedCount": 0, "budgetCenter": null, "level": 0, "short": false },
        { "column": "navy", "peopleCount": 6, "peopleLabel": "6人", "listedCount": 1, "budgetCenter": 12000, "level": 3, "short": true }
      ]
    }
  ]
}
// 身長の列：{ "code": "155", "label": "〜155cm", "hex": null } … { "code": "180", "label": "180cm〜", "hex": null }
```

- `cells` は `columns` と同じ順・同じ数。エラー：400（`dim`・`gender` が決まった値でない）。
- 画面：マスを押すとシートで「探している人 ○人／出品中 ○件／予算の中心 ¥○（あるときだけ）」と「この条件で出品する」（カテゴリ・色または身長・対象を出品フォームに入れる。身長はそのまとまりの前後 5cm）。

## 追記（2026-11-01）：4.14 「探してます」投稿

買い手が「こういう服を探しています」を条件・予算・ひとことで公開する。投稿は需要（`search_events` の `wanted_post`、重み 4）になり、このアプリで似た服を買った人に「持っていませんか」が届き、合う服が出品されたら書いた人に届く（需要が出品を生む）。持ち主は `internal/wanted`（依存の向きは wanted → item, demand, notification, comment）。**書いた人の名前・ID はどの API でも返さない**（本人にだけ `mine: true`）。Gemini は使わない。

#### `GET /wanted-posts?category=jacket&limit=20&cursor=...`（△）— ホットの「探してます」

- 受付中（閉じていない・期限が来ていない）を新しい順に。keyset（`created_at, id`）。`limit` は 1〜50（既定 20）。
- `category`：そのカテゴリ・その子カテゴリ・その親カテゴリの投稿（「アウター」で絞ると「ジャケット」の投稿も、「ジャケット」で絞ると「アウター（すべて）」の投稿も出る）。

```json
{
  "items": [
    {
      "id": "…",
      "label": "ブラック・ネイビー／ジャケット／170cm前後／メンズ",
      "category": { "code": "jacket", "nameJa": "ジャケット" },
      "colors": [{ "code": "black", "nameJa": "ブラック" }, { "code": "navy", "nameJa": "ネイビー" }],
      "genderTarget": "mens",
      "heightCm": 170, "sizeLabel": "M", "budgetMax": 8000,
      "note": "通学で着られるもの",
      "status": "open",
      "createdAt": "2026-11-01T03:00:00Z", "expiresAt": "2026-12-01T03:00:00Z",
      "seekersLabel": "12人", "seekersCount": 12,
      "mine": false
    }
  ],
  "nextCursor": null
}
```

- `seekersLabel` ＝「同じ条件を探している人」（過去 30 日・見ただけは数えない・同じ人は 1 人・**書いた本人も 1 人**）。当てはめ方は出品フォームの `GET /demand/seekers` と同じ考え方を投稿の条件に当てたもの（色は 1 つでも重なれば・対象と身長はどちらかが指定なしなら合う。カテゴリは同じ・親・子）。**k = 3**：1〜2 人は `"少数"`・`seekersCount: null`、0 人は `null`。
- `genderTarget: null` は「どちらでも」。`status` は `open` / `closed`（閉じた）/ `expired`（30 日たった。DB の行は変えず、読むときに決める）。

#### `POST /wanted-posts`（○）→ 201

```json
{ "categoryCode": "jacket", "colorCodes": ["black", "navy"], "genderTarget": "mens", "heightCm": 170, "sizeLabel": "M", "budgetMax": 8000, "note": "通学で着られるもの" }
```

- 必須は `categoryCode`（子カテゴリか親カテゴリ）。`colorCodes` は 0〜17 色（空 ＝ 色は問わない）、`genderTarget` は `mens` / `womens` / `unisex`（省略 ＝ どちらでも）、`heightCm` 100〜230、`sizeLabel` 20 文字まで、`budgetMax` 300〜9,999,999 円、`note` 100 文字まで（前後の空白は消す）。
- **連絡先・URL・アプリの外での取引の誘い**（`note`・`sizeLabel`）は、公開のコメントと同じ決まったルール（`comment.ContainsContact`。電話番号・メール・URL・LINE や SNS・直接取引など）で止める → 422 `WANTED_POST_REJECTED`（`fields.note: "contact_info"`、`message` はコメントと同じやさしい文）。AI は使わない。
- 回数：受付中は 1 人 **5 件**まで → 409 `TOO_MANY_OPEN_POSTS`。新しい投稿は 1 人 1 日（日本時間）**10 件**まで → 429 `RATE_LIMITED`。同時に送られても超えないよう、数えて入れるまでを 1 つのトランザクションで、本人ごとの `pg_advisory_xact_lock` の中で行う。
- 期限：作ってから **30 日**（`expiresAt`）。
- 投稿のリクエストの中で（応答の前に。Cloud Run は応答のあと CPU を絞るので goroutine は使わない）：
  1. 需要ログ：`search_events` に `event_type = 'wanted_post'` を 1 行（demand の `Recorder.RecordWantedPost`。身長・対象がなければ検索と同じくプロフィールから補う。予算は `price_max`。「需要に含めない」の人は書かない。3 秒まで・失敗はログだけ）。
  2. 「似た服を買った人」へのお知らせ（`wanted_owner`）：下の決まり。失敗はログだけ（投稿は成功させる）。
- レスポンス：`{ "post": { …上と同じ形… }, "notifiedLabel": "少数" }`。`notifiedLabel` は実際に知らせた人数（k = 3：1〜2 人は「少数」、0 人は `null`）。だれに届いたかは出さない。

**「似た服を買った人」へのお知らせ（`wanted_owner`）の決まり**

| 項目 | 決まり |
| --- | --- |
| だれに | このアプリで、投稿の条件に合う服を**買って取引が完了した人**（`transactions.status = 'completed'` の買い手）。カテゴリ：投稿と同じか、その子カテゴリ／色：投稿が色を問わない、または買った服の色が投稿の色のどれか／対象：投稿が「どちらでも」・男女兼用、または買った服が同じ対象か男女兼用 |
| 除く人 | 投稿した本人、「持っていそうな物」のお知らせをオフにした人（`users.notification_frequency = 'off'`）、今日（日本時間）すでにこの種類のお知らせを受け取った人、この投稿でもう受け取った人 |
| 上限 | 1 回の投稿で **50 人**まで（新しく受け取った人から）。1 人 1 日 **1 件**まで（`dedupe_key = day:YYYY-MM-DD`）。同じ投稿・同じ人は 1 回（SQL で `payload.postId` を見て除く） |
| 1 人に 1 件 | 合う服を何着も買った人には、いちばん新しく受け取った 1 着について知らせる |
| 見出し | 「あなたが前に買った『{買った服のタイトル}』に似た服を探している人がいます（予算 ¥8,000）」（予算がなければ括弧なし） |
| 本文 | 「探している条件：{label}「{ひとこと}」」 |
| 開く先 | 買った服のカテゴリ・色・対象・合う身長のまん中を入れた出品フォーム（`/sell?category=…&color=…&gender=…&height=…&from=…`）。売りどき・再出品の PR でワンタップ再出品（`/relist/{itemId}`）に変わる |
| `payload` | `{ postId, itemId（買った服）, budgetMax }` |

#### `POST /wanted-posts/{postId}/close`（○）→ 200 `{ "post": … }`

- 書いた人だけ。ほかの人の投稿・ない投稿は 404（あるかどうかも教えない）。もう閉じた・期限切れの投稿はそのまま返す（何度押しても同じ）。

#### `GET /users/me/wanted-posts?limit=20&cursor=...`（○）— マイページの「自分の探してます」

- 自分の投稿を、受付中・閉じた・期限切れのすべて、新しい順に。形は上と同じ（`mine: true`）。

#### 出品されたら書いた人に知らせる（`wanted_match`。4.4 の POST・PATCH `/items`）

- **新しく出品されたとき**（`POST /items` で `listed`、または `PATCH /items/{id}` で `standby → listed`）、出品のリクエストの中で、条件の合う受付中の投稿の書き手に「探していた条件の服が出品されました」（本文「『{商品名}』 ¥7,800」、`linkPath` は `/items/{id}`、`payload` は `{ postId, itemId, price }`）。失敗はログだけ（出品は成功させる）。出品中のままの編集・値下げでは送らない。
- 合う ＝ カテゴリ：投稿が商品と同じか、その親カテゴリ／色：投稿が色を問わない、または商品の色が投稿の色のどれか／対象：どちらかが「どちらでも」・男女兼用、または同じ／身長：投稿に身長がない・商品に幅がない、または投稿の身長が幅 ±2cm に入る／**予算：投稿に予算がない、または商品の価格が予算の上限以下**。出品者本人の投稿は除く。
- 上限：1 回の出品で **50 人**まで（新しい投稿の人から）。書いた人ごとに 1 件（合う投稿が複数あっても 1 件）。同じ人・同じ商品は 1 回だけ（`dedupe_key = item:{itemId}`。「投稿＋商品ごとに 1 回」より強い）。1 回の SQL で入れる（notification の `NotifyEach` ＝ `CreateNotificationsEach`）。

#### 通知の種類（4.8 に足す）

| type | だれに | 押したとき |
| --- | --- | --- |
| `wanted_owner` | 似た服を買った人 | 出品フォーム（売りどき・再出品の PR からワンタップ再出品） |
| `wanted_match` | 探してますを書いた人 | 商品詳細 |

お知らせ画面の一言：`wanted_owner` は見出しのまま＋「持っていれば、出品してみませんか？」、`wanted_match` は「探していた条件の服が出品されました」＋『商品名』 ¥価格。アイコンは `wanted_owner` がオレンジの炎（需要）、`wanted_match` が虫めがね。

## 追記（2026-11-01）：4.15 買った服・ワンタップ再出品・売りどきアラート

「このアプリで買った服」を、持っていそうな物の手がかりにする（スタンバイ品は使わない）。需要が増えたら知らせ（売りどきアラート）、ワンタップで出品の下書きにする。DB は 012（`items.relisted_from_item_id`・通知の `sell_timing`）。

#### `GET /users/me/purchased-items?limit=20&cursor=...`（○）— マイページの「買った服」

- 自分が買って**取引が完了した**服を、完了した新しい順に（keyset：`completed_at, item_id`）。

```json
{ "items": [ { "id": "…買った商品の ID…", "title": "黒のテーラードジャケット", "price": 6000, "thumbnailUrl": "https://…",
  "completedAt": "2026-10-20T03:00:00Z", "demandPeopleLabel": "8人", "relistStatus": "" } ], "nextCursor": null }
```

- `demandPeopleLabel`：その服の条件を探している人（商品の札と同じ数え方。**自分は数えない**。k = 3）。
- `relistStatus`：その服からの自分の再出品 `listed`（出品中）/ `sold`（売れた）/ `standby`（下書き）/ `""`（まだ）。

#### `POST /items/{itemId}/relist`（○）— ワンタップ再出品（`itemId` は買った服＝元の商品）

- **取引が完了した買い手だけ**。ほかの人・出品者・まだ取引中なら 404（あるかどうかも教えない）。
- 本人の**新しい下書き**（`status = 'standby'` の商品＝画面では「非公開」）を作り、`item`（ItemDetail）を返す。新しく作ったら 201 `created: true`、下書きがもうあれば 200 `created: false`（2 回押しても増えない。同時に押されても本人と元の商品ごとの `pg_advisory_xact_lock` で 1 つ）。
- 写すもの：タイトル・説明・カテゴリ・色・素材・ブランド・サイズ・合う身長・状態・**写真**（動画は写さない）。価格・配送・値下げ交渉は入れない（画面で入れる）。`relisted_from_item_id` に元の商品。
- **写真は「写す」**：元の写真のファイルを、GCS の中で新しい持ち主の場所（`media/{自分の ID}/{新しい ID}.jpg`）に写し、新しい `item_media` の行（アップロード済み・下書きに紐づく）を作る。同じファイルを 2 つの商品で指さない理由：`item_media.storage_path` が UNIQUE で、片方の商品の削除・写真の入れかえ（これからの掃除のジョブ）でもう片方の写真が消える心配をなくすため。GCS の写しはバケットの中で行われ、Cloud Run はファイルを読まない（`storage.Copier`。手元の `STORAGE_BACKEND=local` はファイルのコピー）。
- 同じ買った服からの再出品が**出品中・売り切れ**なら 409 `RELIST_ALREADY_LISTED`。下書きを出品する（`PATCH /items/{id}` で `standby → listed`）ときも、同じ服からの別の再出品が出品中・売り切れなら同じ 409。
- 画面（`/relist/{itemId}`）：下書きを出品フォームで開き、価格には価格の目安（`GET /demand/price-insight`）の「**バランス**」を入れる（データが足りなければ空）。**状態は選び直してもらう**（前の値は「買ったときは『目立った傷や汚れなし』でした」と出す）。「出品する」で `PATCH` に `status: listed`。出品すると、探してますの書き手にも届く（4.14）。

#### 商品詳細の `inherited`（4.4 の ItemDetail に足す）

- `true` なら「このアプリで受け継がれた服」の札を出す（`relisted_from_item_id` があるとき）。元の商品・前の持ち主は出さない。

#### 売りどきアラート（`sell_timing`。4.12 の `POST /internal/jobs/refresh-demand` の中）

- 15 分ごとの需要の集計のジョブの中で、**同期的に**（応答の前に）行う。レスポンスに `sellTimingAlerts`（入れた数）を足した。
- 人数：買って取引が完了した服ごとに、**いま**の「探している人」（過去 30 日）と、**7 日前**の時点の「探している人」（7〜37 日前の 30 日間）を、商品の札と同じ当てはめ方で数える（持ち主本人は数えない）。集計回（`demand_snapshots`）はジャンルごとの行で、1 着に当てはまる行を足すと同じ人を何度も数えてしまうため、90 日残している需要ログを 7 日ずらして数える。
- **きまり**：いま **3 人以上**で、7 日前が 3 人以上なら **1.5 倍以上（+50% 以上）**、7 日前が 3 人未満なら **いま 5 人以上**。
- 上限：同じ服は **14 日に 1 回**、1 人 1 日（日本時間）**1 件**（いちばん人数の多い服。`dedupe_key = day:YYYY-MM-DD`）。1 回のジョブで見る服は新しく受け取った 500 着まで。
- 送らない人：「持っていそうな物」のお知らせをオフにした人（`notification_frequency = 'off'`）、その服をもう再出品して出品中・売り切れの人。**「需要に含めない」（003 の `demand_opt_out`）は見ない**：あれは「自分の検索を数えない」設定で、ほかの人の需要を知らせるこのお知らせとは別のため（止めたい人はお知らせの設定をオフにする）。
- 見出し「前に買った『…』、いま ○人が探しています。売りどきかも」（○ は 3 人以上なので数字のまま）、本文「1週間前は ○人でした（1〜2 人は「少数でした」、0 人は「いませんでした」）。ワンタップで…」、`linkPath` は `/relist/{itemId}`、`payload` は `{ itemId, people }`。

#### 4.14 の `wanted_owner` の開く先

- `/relist/{買った商品の ID}` に変えた（画面は前の形で届いた通知も `payload.itemId` から再出品を開く）。その服をもう再出品して出品中・売り切れの人には届けない。

#### 通知の種類（4.8 に足す）

| type | だれに | 押したとき |
| --- | --- | --- |
| `sell_timing` | 買った服の持ち主 | ワンタップ再出品 |

## 追記（2026-11-02）：4.16 新品参考価格

買い手に「新品だとおよそいくらか」を見せるための目安（決定事項は requirements.md「新品参考価格（○%お得）の決定事項」）。

### `POST /ai/reference-price`（○）

出品フォームで、タイトル・ブランド・カテゴリがそろったとき（または「新品の参考価格を調べる」ボタン）に呼ぶ。Gemini（`gemini-3.5-flash`・`asia-northeast1`）に **Google 検索** を使わせ、日本の新品の一般的な小売価格（税込・円）を 1 つ調べる。**同期**（リクエストの中で終える。Cloud Run は応答のあと CPU を止めるため）。上限 15 秒。Amazon のスクレイピング・API は使わない。

```json
// リクエスト（brand か title のどちらかは必須。categoryCode は子カテゴリのコード・任意）
{ "brand": "ユニクロ", "title": "ウルトラライトダウン", "categoryCode": "jacket" }
// レスポンス（調べられなかった・自信がないときも 200 で referencePrice は null）
{ "jobId": "...", "referencePrice": 7990, "sourceTitle": "uniqlo.com", "sourceUrl": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/..." }
{ "jobId": "...", "referencePrice": null, "sourceTitle": null, "sourceUrl": null }
```

- 答えは「価格：12000」の 1 行か `NONE`。**整数 1 つだけ・500〜2,000,000 円**を受け付け、範囲（「1万〜2万円」）・外貨・文章は null にする。Google 検索を実際に使っていない答え（検索の言葉 `webSearchQueries` も根拠のページ `groundingChunks` も返らない）も null。
- `sourceTitle`・`sourceUrl` は根拠のページが返ったときだけ入る（なければ null。画面は「参考：」を出さない）。Vertex は `groundingChunks` を返さないことがある（2026-11-02 に手元で確かめた。検索の言葉は返る）。
- 出品の保存では、この `jobId` を `POST /items` の `referencePriceJobId` に入れる（4.4）。価格はサーバーが `ai_jobs` の記録から読む。
- 使いすぎ防止：1 人 1 時間 20 回まで（429 `RATE_LIMITED`）、アプリ全体で 1 日（日本時間）50 回まで（429 `DAILY_LIMIT_REACHED`）。`ai_jobs`（`job_type = 'reference_price'`）の行数で数える（失敗した回も数える）。
- エラー：400（`title: required`＝ブランドも商品名も空、`brand`・`title: too_long`、`categoryCode: invalid`）、403 `USER_NOT_REGISTERED`、429、502 `AI_UNAVAILABLE`（失敗・時間切れ。画面は「参考価格なしでも出品できます」と出す）。

### 4.4 の商品に足すもの

| API | 足すもの |
| --- | --- |
| `GET /items/{itemId}`（ItemDetail） | `referencePrice`（円・なければ null）、`referencePriceSource`（出典の題名・なければ null）、`referencePriceUrl`（出典の URL・なければ null）、`referenceDiscountPercent`（出品価格が安いときだけ整数、ほかは null） |
| `GET /items`・`/users/me/likes`・`/users/me/saved-items`・`/items/{itemId}/recommendations`・similar など（ItemSummary） | `referenceDiscountPercent`（安いときだけ。ないときは項目ごと省く）。参考価格そのものは一覧には出さない |

- `referenceDiscountPercent` は (参考価格 − 出品価格) ÷ 参考価格 の**切り捨て**。1% 以上 90% 以下のときだけ入る（計算は `item.DiscountPercent` の 1 か所）。

## 追記（2026-11-02）：4.17 出品の分析（マイグレーションなし）

出品者が自分の商品の調子を見る画面用。数だけを返し、誰が見た・いいねしたかは返さない。AI は呼ばない。

| メソッド・パス | 認証 | 説明 |
| --- | --- | --- |
| `GET /users/me/insights` | ○ | 出品中の商品の直近 7 日の合計（その前の 7 日との比べ）と商品カード。多くても 50 件 |
| `GET /items/{itemId}/insights` | ○ | 1 つの商品の 14 日のグラフ・探している人・価格の比べ・ひとことアドバイス。自分の出品中か売り切れの商品だけ。それ以外（他人・スタンバイ・非表示・存在しない・UUID でない）は同じ 404 `NOT_FOUND` |

#### `GET /users/me/insights` のレスポンス

`dates`（14 日、日本時間、古い順）、`totals`（`views` / `likes` / `saves` は `{current, previous}`、`seekers` は `{count, label, previousLabel, trend}`）、`items[]`（`id` `title` `price` `thumbnailUrl` `viewsDaily[14]` `views7` `seekers` `advice`）。`seekers.count` は 3 人未満なら null、`label` は「12人」「少数」（0 人は null）、`trend` は `up` / `flat` / `down`（今も前も 3 人未満なら null）。

#### `GET /items/{itemId}/insights` のレスポンス

`id` `title` `status` `thumbnailUrl` `listedAt` `listedDays`、`days[14]`（`date` `views` `likes` `saves`）、`views` / `likes` / `saves`（`{current, previous}`）、`seekers`、`price`（`price` `budgetCenter` `vsBudgetPercent` `referencePrice` `vsReferencePercent`。分からない物は null）、`priceInsight`（`GET /demand/price-insight` と同じ形）、`sellTiming`（`rising` `message`。売りどきアラートと同じ `sellTimingRise`）、`advice[]`（`code` `level` `text`。最大 3 つ。売り切れは空）。

#### ひとことアドバイスのきまり（`internal/insight/advice.go`。上ほど優先。商品の画面は最大 3 つ、一覧のチップは先頭の 1 つ）

| code | 当てはまる条件 | 文 |
| --- | --- | --- |
| `sell_now` | 探している人 3 人以上 かつ 価格 ≤ 予算の中心 | 探している人がいます。今が売り時です |
| `price_high` | 価格 ≥ 予算の中心 × 1.3 | 探している人の予算より高めです（予算の中心 ¥○○） |
| `views_no_react` | 直近 7 日の閲覧 10 以上 かつ 保存・いいね 0 | 見られているのに保存されていません。写真か値段を見直すと良さそうです |
| `stale` | 出品 14 日以上 かつ 直近 14 日の閲覧 10 未満 | 値下げか写真の撮り直しをすすめる |
| `views_down` | 前の 7 日の閲覧 5 以上 かつ 直近 7 日が半分以下 | 見られる回数が先週より減っています |
| `views_up` | 直近 7 日の閲覧 5 以上 かつ 前の 7 日の 1.3 倍以上 | 見られる回数が伸びています |
| `near_reference` | 価格 ≥ 新品の参考価格の 80% | 新品に近い価格です |
| `seekers` | 探している人 3 人以上 かつ 予算の中心が分からない | 探している人がいます |
| `ok` | どれにも当てはまらない | いまのところ大きな問題はありません |

一覧のカードは商品ごとに価格のグラフを引かない（SQL を増やさない）ので、予算の中心が要る `sell_now` / `price_high` は商品の画面だけで出る。

## 追記（2026-11-02）：4.18 値下げ交渉（migration 016）

買い手が出品価格より安い金額を提案し、出品者が承認すると、その買い手だけが 48 時間その金額で買える。決定事項は requirements.md「値下げ交渉の決定事項」。公開の質問・コメント（4.13）とは別（非公開）。

| メソッド・パス | 認証 | 説明 |
| --- | --- | --- |
| `POST /items/{itemId}/offers` | ○ | 提案を出す（201）。同じ人・同じ商品の古い提案は置きかわる（返事待ちに戻る） |
| `GET /items/{itemId}/offers/mine` | ○ | 自分の提案。なければ `{ "offer": null }`（商品が見えない・ない場合も同じ。存在を見せない） |
| `GET /items/{itemId}/offers` | ○（出品者のみ） | その商品に届いた交渉（返事待ち・承認済み。期限切れは除く）。出品者以外は 404 |
| `GET /users/me/offers/received` | ○ | 出品者の「届いた交渉」（出品中の商品の分。返事待ちが先・新しい順。最大 50 件） |
| `GET /offers/{offerId}` | ○ | 提案 1 件。出した買い手と出品者以外は 404 |
| `POST /offers/{offerId}/approve`・`/decline` | ○（出品者のみ） | 承認・お断り（200 `{ "offer": Offer }`）。返事待ちのときだけ |

一覧のレスポンスは `{ "items": [Offer] }`（`[]` は空の配列で、null にはしない）。

#### 入力 `POST /items/{itemId}/offers`

```json
{ "price": 4000, "message": "購入を検討しています" }   // message は省略可（前後の空白は取る・100 文字まで）
```

#### Offer の形

```json
{ "id": "o-1", "itemId": "i-1", "itemTitle": "ネイビーのジャケット", "thumbnailUrl": "https://.../1.jpg",
  "status": "pending", "price": 4000, "listingPrice": 5000, "message": "購入を検討しています",
  "myRole": "buyer", "buyer": null,
  "respondedAt": null, "expiresAt": null, "createdAt": "...", "updatedAt": "..." }
```

- `status`：`pending`（返事待ち）/ `approved`（承認。`expiresAt` まで買える）/ `declined`（お断り）/ `purchased`（この提案の値段で買われた）/ `closed`（別の人に買われた）/ `expired`（承認から 48 時間が過ぎた。**行は変えず、読むときに now() と比べて返す**）。
- `listingPrice` は提案したときの出品価格。`buyer`（`{ id, displayName }`）は**出品者が見るときだけ**入る（買い手が見るときは null）。`myRole` は見ている人の立場。

#### きまり

- 金額：**出品価格の 50% 以上（切り上げ）・出品価格より安い・300 円以上**（`internal/offer/model.go` の `MinOfferPrice`）。出品価格 1000 円なら 500〜999 円、500 円なら 300〜499 円、300 円の商品は交渉できない。
- チェックの順番：ログイン・登録（401/403）→ 商品 ID の形・存在（404）→ 入力の形（400）→ 商品の状態・設定（409）→ 金額の範囲（400）。
- 承認：返事待ちのときだけ（すでに返事済みは 409 `OFFER_NOT_PENDING`）。商品が出品中でなければ 409 `ITEM_NOT_AVAILABLE`。`expires_at = now() + 48 時間`。
- 通知（どれも提案の保存と同じ DB トランザクション・同じリクエストの中で入れる。応答のあとの処理は持たない）：
  - 提案 → 出品者に `offer_received`（見出し「¥4,000で買いたい人がいます」、`linkPath` は `/offers`、`payload` は `offerId` / `itemId` / `price`。**買い手の名前は入れない**。通知一覧の `actorName` も空）。
  - 承認 → 買い手に `offer_answered`（見出し「¥4,000で買えるようになりました（48時間）」、`linkPath` は `/items/{id}`、`payload.result` は `approved`）。
  - お断り → 買い手に `offer_answered`（「値下げ交渉のお返事が届きました」。「今回はご希望の価格での取引が難しいとのことでした。ご提案ありがとうございました。…」、`payload.result` は `declined`）。
  - `dedupe_key` は `offer:{id}:{提案の更新時刻}:received|approved|declined`（出し直したときは新しい通知になる）。

#### エラー

| ステータス | code | 場合 |
| --- | --- | --- |
| 400 | （fields）`price`: `required` / `too_low`（半額未満・300 円未満）/ `too_high`（出品価格以上）、`message`: `too_long` | 入力の間違い。`invalid_type` / `unknown_field` は他の API と同じ |
| 403 | `USER_NOT_REGISTERED` / `FORBIDDEN` | 登録前／買い手が承認・お断りを呼んだ |
| 404 | `NOT_FOUND` | 商品・提案がない、UUID でない、当事者以外（買い手でも出品者でもない人） |
| 409 | `CANNOT_OFFER_ON_OWN_ITEM` | 自分の商品 |
| 409 | `ITEM_NOT_AVAILABLE` | 非表示・スタンバイ・売り切れ・停止中の商品（提案も承認もできない） |
| 409 | `NEGOTIATION_NOT_ACCEPTED` | 出品者が値下げ交渉を「受け付けない」にしている |
| 409 | `PRICE_TOO_LOW_TO_NEGOTIATE` | 出品価格が低すぎて範囲が空（300 円の商品） |
| 409 | `OFFER_NOT_PENDING` | すでに返事済み（同時に 2 回押したときの 2 回目も） |

#### 4.9 の購入とのつながり（値段はサーバーが決める）

`POST /items/{itemId}/purchase` のリクエストは変わらない（`paymentMethod` だけ。**値段は受け取らない**）。サーバーは購入の DB トランザクションの中で、

1. 商品を `listed → sold` にする（`WHERE status = 'listed'`。同時に 2 人が来ても 1 人だけ成功し、負けた方は 409 `ITEM_NOT_AVAILABLE` でロールバック）。
2. 買い手の、`status = 'approved' AND expires_at > now()` の提案があれば `purchased` にして、その `price` を取引の値段にする（出品価格がそれより低くなっていたら安い方）。なければ出品価格。
3. その商品の残りの提案（`pending` / `approved`）を `closed` にする。
4. 売上金払いなら、この値段に対して残高を確かめる（足りなければ 409 `INSUFFICIENT_BALANCE` でロールバック。提案も商品も元に戻る）。
5. 取引（`transactions.price` ＝ 実際に払う値段）と出品者への通知を入れる。

取引・売上金は `transactions.price` から計算するので、値下げ後の金額で正しく合う。レスポンスの `transaction.price` と `item.price` は取引の値段（交渉成立価格）。画面の購入確認は `GET /items/{itemId}/offers/mine` の承認済み・期限内の提案から「交渉成立価格 ¥○○（元の価格 ¥○○）」を出す（表示だけ。最後はサーバーが決める）。

## 追記（2026-11-03）：4.19 探している人にオファーを送る（migration 018）

出品者が、自分の商品を探している人に値下げオファーを送る。決定事項は requirements.md「探している人にオファーを送る（出品者 → 探している人）の決定事項」。**だれに届いたかは出品者にも返さない（人数だけ）**。

| メソッド・パス | 認証 | 説明 |
| --- | --- | --- |
| `GET /items/{itemId}/seeker-offers` | ○（出品者のみ） | 送る前の画面（届く人数・出せる金額の範囲・送れるか／送れない理由）と、送った履歴。出品者以外・存在しない商品は 404。非表示・売り切れの商品は 200 で `blockedReason: "unavailable"`（履歴は見られる） |
| `POST /items/{itemId}/seeker-offers` | ○（出品者のみ） | 送る（201。レスポンスは GET と同じ形で、送ったあとの履歴つき）。出品者以外は 404 |

#### 入力 `POST /items/{itemId}/seeker-offers`

```json
{ "price": 3200, "message": "探している方に、お得な金額でお譲りします。" }
```

`price` は必須（整数。出品価格より安く、出品価格の 50% 以上（切り上げ）で 300 円以上。2 回目以降は前回の `price` より安く）。`message` は任意（100 文字まで）。

#### レスポンス（`SeekerOfferState`）

| フィールド | 説明 |
| --- | --- |
| `listingPrice` / `minPrice` / `maxPrice` | 出品価格、出せる最低・最高の金額（`maxPrice` は出品価格 − 1 と前回の金額 − 1 の小さい方。出せなければ 0） |
| `recipientCount` / `recipientLabel` | 届く人数。**3 人未満は `recipientCount` が `null`、ラベルは「少数」**（0 人は空）。3 人以上は `"12人"`。「探している人」と同じ `PeopleLabel` |
| `minRecipients`（3）/ `maxRecipients`（100）/ `validHours`（48）/ `sendsUsed` / `maxSends`（3） | きまりと、送った回数 |
| `canSend` / `blockedReason` / `availableAt` | いま送れるか。送れないとき `unavailable`（出品中でない）/ `limit`（3 回送り済み）/ `cooldown`（前回から 24 時間たっていない。`availableAt` に次に送れる時刻）/ `no_room`（もう下げられない）/ `few_seekers`（届く人が 3 人未満）。複数当てはまるときは、この順で最初のもの |
| `sends[]` | 送った履歴（新しい順）：`id`・`price`・`listingPrice`・`message`・`recipientCount`（届いた人数）・`purchasedCount`（そのうち買った人の数）・`sentAt` |

#### 受け取る人・効果

1. 候補 ＝ その商品の「探している人」（`demand` の `ListSeekerIDsForItem`。`CountSeekersForItems` と同じ当てはまり方。出品者本人と `demand_opt_out` の人は SQL の中で除く）。
2. そこから、ランダムに最大 100 人（有効なオファーをすでに持つ人も**外さない**）。3 人未満なら 409 `NOT_ENOUGH_SEEKERS`。人数は、前の送信のオファーがまだ有効な人（`approved` で `expires_at > now()`）も含めて数える（`recipientCount`・「○人に届きます」）。
3. 1 つの DB トランザクションの中で：商品の行を `FOR UPDATE` でロック → 履歴を読み直して 24 時間・3 回・金額を確かめる → `seeker_offer_sends` に 1 行 → すでに有効なオファーを持つ人は同じ行を **1 回の UPDATE** で新しい金額・`expires_at = now() + 48 時間`・新しい `send_id` に更新、新しい人の `price_offers`（`direction = 'seller_to_seekers'`、`status = 'approved'`、`send_id`）は **1 回のバッチ INSERT** で → 通知 `seeker_offer` を **1 回の SQL** で（`NotifyEach`）。
4. 通知（更新された人には、見出し「さらに値下げ：「商品名」が ¥3,200 で買えます（48時間限定）」でもう一度）：見出し「あなたが探していた「商品名」が ¥3,200 で買えます（48時間限定）」、`linkPath` は `/items/{itemId}`、`payload` は `itemId` / `price`。**出品者の名前は入れない**。`dedupe_key` は `seekeroffer:{sendId}`。
5. 受け取った人の `GET /items/{itemId}/offers/mine` は、使える（期限内の承認済みの）オファーを安い順に先に返す（`direction: "seller_to_seekers"`。出品者の名前は入らない）。`Offer` に `direction` を足した（`buyer_to_seller` / `seller_to_seekers`）。商品詳細は承認済みの値下げ交渉と同じ「¥○○で買えます（あと○時間）」のカードを出す。
6. 購入（4.9 / 4.18）：買い手の期限内の承認済みの提案（値下げ交渉もオファーも）のうち**いちばん安いもの**を `purchased` にし、その商品の残りの提案を `closed` にする（先に買った人が勝ち）。既存の `RedeemApprovedOffer` / `CloseOpenOffersForItem` が新しい行にも効く。
7. **出品者には見せない**：`GET /items/{itemId}/offers`・`GET /users/me/offers/received` は `direction = 'buyer_to_seller'` だけ。`GET /offers/{offerId}` で出品者がオファーを読もうとすると 404。

#### エラー

| ステータス | code | 場合 |
| --- | --- | --- |
| 400 | （fields）`price`: `required` / `too_low` / `too_high` / `not_lower_than_previous`（前回以上）、`message`: `too_long` | 入力の間違い |
| 403 | `USER_NOT_REGISTERED` | 登録前 |
| 404 | `NOT_FOUND` | 商品がない、UUID でない、出品者以外 |
| 409 | `ITEM_NOT_AVAILABLE` | 非表示・スタンバイ・売り切れ・停止中の商品 |
| 409 | `NOT_ENOUGH_SEEKERS` | 届く人が 3 人未満 |
| 409 | `SEEKER_OFFER_LIMIT_REACHED` | この商品へ 3 回送り済み |
| 409 | `SEEKER_OFFER_NO_ROOM` | 前回の金額が下限で、これ以上下げられない |
| 429 | `SEEKER_OFFER_COOLDOWN` | 前回から 24 時間たっていない（`fields.availableAt` と `Retry-After`）。同時に何回押しても、1 回目だけ 201 で残りはこれ |

## 追記（2026-11-08）：撮るだけ需要チェック（新しい API なし・マイグレーションなし）

画面 `/check`（requirements.md「撮るだけ需要チェック」）は、既存の API だけを使う。

1. 写真のアップロード：`POST /media/upload-urls` → PUT → `POST /media/{id}/complete`（4.3。出品フォームと同じ）
2. `POST /ai/listing-drafts/photos`（4.11）で、カテゴリ・色・対象・合う身長・ブランド・サイズなどを読み取る
3. 読み取った条件（直したあとの条件）で `GET /demand/price-insight`（上の「出品フォームの価格の目安」）を呼ぶ。見出しの人数は `peopleCount` / `peopleLabel`、予算の中心は `budget.center`、売りどきは `outlook.trend`、似た出品は `rivals`。**3 人未満は `peopleCount: null`・`peopleLabel: "少数"`（0 人は `null`）のままを画面に出す**

「この内容で出品する」では、1 で送った写真の `mediaId` と 2 の `jobId` をそのまま出品（`POST /items` の `mediaIds`・`aiJobId`）に使う。条件の確認だけで出品しなかった写真は、出品の途中でやめたときと同じ扱い。

## 追記（2026-11-08）：4.20 見張り・4.21 値下げ提案（migration 020）

すべて `requireAuth`。持ち主は demand モジュール。

### 4.20 見張り（「売りどきが来たら知らせて」）

| メソッド・パス | 説明 |
| --- | --- |
| `POST /users/me/watches` | 見張りを保存する。入力 `{ mediaId, category, color?, gender, heightCenter?, title? }`（`mediaId` は自分のアップロード済みの写真。`heightCenter` は 105〜225 で ±5cm の幅にする）。同じ写真で保存し直すと条件を更新して `last_alerted_at` を戻す。200 で `Watch`。400 `VALIDATION_ERROR`（`mediaId` / `category` / `color` / `gender` / `heightCenter`）、409 `WATCH_LIMIT_REACHED`（20 件） |
| `GET /users/me/watches` | 自分の見張り（新しい順、20 件まで）`{ items: Watch[] }` |
| `GET /users/me/watches/{watchId}` | 1 件（通知から開く `/check/watch/{id}` 用）。自分のでなければ 404 |
| `DELETE /users/me/watches/{watchId}` | やめる（204）。自分のでなければ 404 |

`Watch`：`id, title, mediaId, photoUrl, category{code,nameJa}, color{code,nameJa}|null, genderTarget, heightCenter|null, conditionLabel, peopleLabel（"14人"/"少数"/null）, peopleAtSaveLabel, trend（up/flat/down|null。いま 3 人未満なら null、7 日前が 3 人未満なら 5 人以上のときだけ up）, createdAt`。正確な 1〜2 人は出さない。

通知（`type = 'closet_watch'`）：15 分ごとのジョブ（`POST /internal/jobs/refresh-demand`）の中で同期的に入れる。`linkPath = /check/watch/{id}`、`payload = { watchId, people }`、`dedupe_key = day:YYYY-MM-DD`。ジョブの応答に `closetWatchAlerts`・`priceHints`（入れた件数）が足される。1 回に読む見張りは 300 件まで（知らせた時刻の古いものから）。

### 4.21 値下げ提案

| メソッド・パス | 説明 |
| --- | --- |
| `GET /items/{itemId}/price-hint` | 自分の商品の提案カード。出せないときは `{ "hint": null }`（出品中でない・5 日未満・探している人が 3 人未満・価格が高くない・14 日以内に「このままにする」）。`hint = { currentPrice, suggestedPrice, peopleCount, budgetCenter|null, marketMedian|null }`（`budgetCenter`・`marketMedian` は、いまの価格が 10% 以上高い基準だけ入る）。自分の商品でなければ 404 |
| `POST /items/{itemId}/price-hint/dismiss` | 「このままにする」（204）。14 日はカードも通知も出ない。自分の商品でなければ 404 |

きまりは requirements.md「見張りと値下げ提案の決定事項」。通知（`type = 'price_hint'`）：`linkPath = /items/{id}`、`payload = { itemId, people, price, suggestedPrice }`。ジョブは候補を 300 件まで読み（毎日ちがう順）、探している人が 3 人以上の商品を人数の多い順に 40 件だけ計算し、1 人 1 件にして入れる。下げるのは既存の `PATCH /items/{itemId}`（値下げ通知が届く）。

## 追記（2026-11-09）：4.22 ホームのピックアップ・4.23 ピックアップに載せる（migration 021）

### 4.22 ホームのピックアップ

| メソッド・パス | 認証 | 説明 |
| --- | --- | --- |
| `GET /home/pickups` | △ | ホームの商品の行。ゲストも見られる。ログイン中は「あなたの好みに近いアイテム」が入り、自分の商品は外れる。人ごとに違うので `Cache-Control: private, max-age=60`（共有キャッシュには載せない）。行のもとになるテーマは 60 秒覚える |

レスポンス：`{ rows: Row[], asOf }`。出せる行がなければ `rows` は `[]`（画面は何も出さない）。

`Row`：`{ id, kind（hot / growth / budget / personal）, eyebrow, title, moreLink|null, items: Card[] }`。`moreLink` は「すべて見る」の行き先（`/search?category=…&color=…&gender=…&height=…`。個人の行は null）。

`Card`：`{ id, title, price, brand|null, categoryName, thumbnailUrl|null, demandPeopleLabel|null, promoted }`。`demandPeopleLabel` は「12人」。**3 人未満は null**。`promoted = true` の商品に画面は「PR」を出す。

行の作り方・PR の入れ方は requirements.md「ホームのピックアップと…」。1 行 3 件未満は出さない。

### 4.23 ピックアップに載せる（出品者の PR 枠。無料・30 日）

| メソッド・パス | 認証 | 説明 |
| --- | --- | --- |
| `GET /items/{itemId}/promotion` | ○ | 掲載の状態。自分の商品でなければ 404 |
| `PUT /items/{itemId}/promotion` | ○ | 載せる（30 日）。掲載中なら何もせず今の状態を返す。出品中でなければ 409 `ITEM_NOT_LISTED`、掲載中が 3 件に達していれば 409 `PROMOTION_LIMIT_REACHED` |
| `DELETE /items/{itemId}/promotion` | ○ | 掲載をやめる（載せていなくてもエラーにしない） |

3 つとも `PromotionStatus` を返す：`{ active, startedAt|null, endsAt|null, daysLeft|null（切り捨て。0 は「あと 1 日未満」）, activeCount, limit（3）, durationDays（30）, canStart, reason（not_listed / limit_reached / null） }`。
