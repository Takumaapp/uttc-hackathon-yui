# アーキテクチャ（1 ページ版）

最終更新：2026-10-31

## 全体像

```
[スマホのブラウザ] ── React (Vercel)
        │  Authorization: Bearer <Firebase ID トークン>
        ▼
[Go API サーバー 1 つ] ── Cloud Run ──┬── Cloud SQL (PostgreSQL 17)
        ▲                            ├── Cloud Storage（写真・動画。アップロードは署名付き URL で直接）
        │                            ├── Vertex AI（Gemini）
[Cloud Scheduler] 15分ごと・毎朝      └── Firebase Authentication（トークンの確認）
```

## 方針：モジュラーモノリス

**サーバーは 1 つ（モノリス）。でも中身は機能ごとの「部屋（モジュール）」にきっちり分ける。** メルカリ ハロも、最初からマイクロサービスにせずこの形を選んでいます。

- **なぜ 1 つか**：1 人開発で、デプロイ・ログ・DB 接続が 1 つで済む。マイクロサービスにすると通信・認証・デプロイが部屋の数だけ増え、作る時間がなくなる。
- **なぜ部屋に分けるか**：「需要」「取引」「DM」などが混ざらないので、読みやすく、テストしやすく、審査で説明しやすい。将来、需要の集計だけ別サービス（別の Cloud Run ジョブ）に切り出すことも、部屋ごと移すだけでできる。

## 各モジュールの中は 3 層

```
handler（HTTP の出入口） → usecase（ルール・手順） → repository（DB の読み書き）
```

| 層 | やること | やらないこと |
| --- | --- | --- |
| handler | JSON を読む・入力の形を確かめる・usecase を呼ぶ・JSON とステータスコードを返す | 業務ルールの判断、SQL |
| usecase | 「出品者は自分の商品に DM を始められない」「3 人未満は少数」などのルール。DB トランザクションの範囲を決める | HTTP のこと、SQL の中身 |
| repository | SQL を実行して Go の構造体にする | ルールの判断 |

usecase は repository を**インターフェース**として受け取るので、テストでは偽物（メモリ上の fake）に差し替えて DB なしでルールを確かめられます。

## フォルダ構成（backend/）

```
backend/
├── main.go                  # 設定を読み、部品を組み立てて（依存性の注入）、サーバーを起動するだけ
├── sqlc.yaml                # sqlc の設定（どの SQL から、どこに Go コードを作るか）
├── db/
│   ├── migrations/          # 001_init.up.sql / .down.sql（golang-migrate の形式）。あとからの変更は 002, 003… の新しいファイルで足す（001 は直さない）
│   ├── queries/             # sqlc 用の SQL（モジュールごとに 1 ファイル：item.sql、demand.sql、user.sql）
│   └── seed/                # 手元の開発・デモ用のサンプルデータ（dev_seed.sql）
└── internal/
    ├── platform/            # 業務を知らない「道具」
    │   ├── config/          #   環境変数の読み込み
    │   ├── database/        #   pgx の接続プール、トランザクションの補助
    │   ├── auth/            #   Firebase ID トークン確認のミドルウェア、内部ジョブ用 OIDC 確認
    │   ├── storage/         #   写真・動画の置き場所（手元は Local、本番は Cloud Storage の署名付き URL）
    │   ├── gemini/          #   Vertex AI の呼び出し（タイムアウト・再試行）
    │   └── httpx/           #   JSON 応答、共通エラー形式、CORS、ログ
    ├── user/                # users、プロフィール、通知設定、公開プロフィール
    ├── item/                # items、item_media（写真・動画のアップロード）、likes、検索、出品・編集、マスタの API
    ├── demand/              # search_events、saved_searches、ランキング、持っていそうな物、集計ジョブ
    ├── pickup/              # ホームのピックアップ（需要から作る商品の行）と、出品者の「ピックアップに載せる」（item_promotions）
    ├── transaction/         # transactions、reviews、購入〜取引完了
    ├── dm/                  # dm_threads、dm_messages
    ├── notification/        # notifications（他のモジュールから「通知を作って」と頼まれる）
    └── ai/                  # ai_jobs、下書き生成、キーワード正規化（とそのキャッシュ）
```

各モジュールの中身は同じ形にそろえます（どこを開いても迷わない）：

```
internal/demand/
├── handler.go       # HTTP
├── usecase.go       # ルール
├── repository.go    # SQL（sqlc の生成コードを包む）
├── model.go         # この部屋で使う型（DemandGenre など）
├── usecase_test.go  # fake の repository を使ったテスト
└── demanddb/        # sqlc が db/queries/demand.sql から作った Go コード（手で直さない）
```

入力チェックの関数をテストしたいときは `handler_test.go` も置きます（例：`internal/item/handler_test.go`）。

### sqlc の動かし方

sqlc はパソコンに入れず、Docker で動かします（バージョンは `sqlc/sqlc:1.30.0` に固定）。SQL を変えたら `backend/` で次を実行し、生成されたコードもコミットします。

```sh
docker run --rm -v "$(pwd):/src" -w /src sqlc/sqlc:1.30.0 generate
# Windows の Git Bash では：MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src" -w /src sqlc/sqlc:1.30.0 generate
```

- 生成先はモジュールごとに分けています（`internal/item/itemdb`、`internal/demand/demanddb`、`internal/user/userdb`）。item の SQL は item の部屋の中だけで使うためです。
- ビュー（`demand_scores_live`）の列は、sqlc が「NULL になりうるか」を見分けられないため、`sqlc.yaml` で型を明示しています。

## モジュール同士のきまり

1. **他の部屋のテーブルを直接触らない。** 例：item の検索が需要ログを書くときは、demand の `Recorder` インターフェース（`RecordSearch(ctx, event)`）を呼ぶ。
2. **呼ぶ側が小さなインターフェースを定義する**（Go の流儀）。item は「demand のうち自分が使う 1 メソッド」だけを知っていればよい。組み立ては `main.go` で行う。
3. **依存の向きは一方通行**：`item → demand → notification`、`transaction → item, notification` のように、輪にならないようにする。`platform` はどこからでも使えるが、`platform` から業務モジュールは使わない。
4. **例外は 3 つだけ（どれもコードにコメントで明記する）**
   - 書き込みの例外：購入では「商品を sold にする」と「取引を作る」を同じ DB トランザクションで行う必要がある。transaction の usecase がトランザクションを始め、それを `context` に入れて item の repository を呼ぶ（テーブルの持ち主は item のまま）。
   - 読み取りの例外：性能のために 1 本の SQL で書きたい**読み取り専用の JOIN**（例：通知ジョブが `users` の身長・性別と `demand_snapshots` をつなぐ、商品削除の前に取引・DM が残っていないか `EXISTS` で見る）は許す。書き込みは必ず持ち主のモジュール経由。
   - マスタ（`categories`・`colors`・`materials`）は読み取り専用の共通の表なので、どのモジュールの SQL からも JOIN してよい（例：検索で「親カテゴリなら子も含める」、ランキングで日本語名をつける）。

## ログインの確認（認証）の流れ

```
リクエスト → platform/auth の RequireAuth / OptionalAuth（Firebase の ID トークンを確かめる）
          → context に Firebase の uid を入れる → 各モジュールの handler が auth.UID(ctx) で取り出す
```

- `platform/auth` は uid を確かめるだけで、`users` テーブルは見ない（`platform` は業務を知らない決まり）。uid → アプリのユーザー（`users` の行）を探すのは user モジュール。
- 他のモジュールが `users.id` を必要としたら（例：item が需要ログに user_id を書く）、決まり 1・2 のとおり、使う側が「uid → users.id」の小さなインターフェースを定義し、user モジュールがそれを満たす形にする。
- ミドルウェアは `auth.Verifier` インターフェースを受け取るので、テストでは Google に問い合わせない偽物に差し替えられる。ハンドラーのテストでは `auth.WithIdentity(ctx, ...)` で「ログイン中」の状態を作る。

## 使うライブラリ（少なく、標準に近く）

| 用途 | 選んだもの | 理由 |
| --- | --- | --- |
| HTTP | 標準の `net/http`（Go 1.22 以降のルーティング `GET /items/{id}`） | フレームワークを覚えなくてよい |
| DB | `pgx` ＋ `sqlc` | SQL をそのまま書き、型の合った Go コードが自動で作られる（SQL の書き間違いが生成時にわかる） |
| マイグレーション | `golang-migrate` | `001_init.up.sql` の形式がそのまま使える |
| 認証 | `firebase.google.com/go/v4` | ID トークンの確認が 1 関数 |
| AI | Vertex AI の Go SDK（`google.golang.org/genai`） | 構造化出力（JSON スキーマ）・`gs://` の動画をそのまま渡せる |

## 追記（2026-10-27）：出品の PR で決めたこと

- **写真・動画の API は item モジュールの中**に置いた（`POST /media/upload-urls`・`/complete`）。`item_media` の持ち主は item なので、別の部屋にすると「他の部屋のテーブルを直接触らない」（きまり 1）を破ってしまうため。
- **uid → users.id**：item は `UserDirectory`（`UserIDByFirebaseUID(ctx, uid) (id, found, err)`）という小さなインターフェースを定義し、user の usecase がそれを満たす（main.go で渡す）。まだ登録していない人は `found = false` で、item は 403 `USER_NOT_REGISTERED` にする（商品詳細だけは未ログインと同じ扱い）。
- **商品詳細の出品者**：`users`（表示名・アイコン）と `reviews`（数）は、読み取り専用の JOIN の例外として item の SQL から読む（書き込みはしない）。
- **写真の置き場所**：`platform/storage` の `Storage` インターフェース（`UploadURL`・`Stat`・`PublicURL`）。
  - `STORAGE_BACKEND=local`（既定）：Go のサーバー自身が `PUT/GET /api/dev-media/{保存場所}` で受け取って配る。書き込みは usecase が発行した署名つき URL（HMAC、鍵は起動のたびにランダム）でしか通らない。ファイルは `backend/.local-media/`。Cloud Run（`K_SERVICE` がある）では起動を止める。
  - `STORAGE_BACKEND=gcs`：Cloud Storage の V4 署名付き URL（PUT）と公開読み取りの URL。**まだ本物の Cloud Storage では動かしていない**（バケット・CORS・サービスアカウントの権限の準備が必要。`internal/platform/storage/gcs.go` の注意を参照）。
  - DB には URL ではなく保存場所（`storage_path`）だけを持ち、URL にするのは usecase（repository は置き場所の種類を知らない）。
- **画面（frontend）**：`react-router-dom` を入れ、ログインと初期設定が済んだら下のタブ（ホーム / さがす / ＋出品 / ホット / マイページ）のある画面に進む。Vercel で直接 URL を開いても動くように `frontend/vercel.json` で全部を `/` に向ける。

## 追記（2026-10-29）：AI の下書きの PR で決めたこと

- **`platform/gemini`**：Vertex AI の Go SDK（`google.golang.org/genai`）を包んだ道具。`Generator` インターフェース（`GenerateJSON`・`Model`）だけを外に見せるので、ai モジュールのテストは偽物で動く。1 回 15 秒で打ち切り、一時的な失敗（429・5xx・通信切れ）か打ち切りなら、別のリージョン（`GEMINI_FALLBACK_LOCATION`、既定 `global`）で 1 回だけやり直す。構造化出力は `ResponseJsonSchema`（JSON Schema の `map`）で渡す。
- **モデルとリージョン**：既定は `gemini-3.5-flash` を `asia-northeast1`（東京）で。2026-10 にこのプロジェクトで実際に呼べることを確かめた（`gemini-2.5-flash` などは 404 で使えなかった）。環境変数 `GEMINI_MODEL`・`GOOGLE_CLOUD_LOCATION` で変えられる（より新しい `gemini-3.6-flash`・`gemini-3.7-flash` は `global` でだけ呼べた）。
- **ai と item の向き**：ai は item を使う（マスタと `item_media` の行を item の usecase から読む＝`Catalog` インターフェース）。item は「aiJobId が使えるか」だけを ai に頼むが、item の usecase を作る時点では ai の usecase はまだないので、ai の小さな部品 `ai.JobChecker`（ai_jobs を読むだけ）を `item.AIJobs` インターフェースとして渡す。こうして依存の向きは **ai → item の一方通行**のまま。
- **写真の読み出し**：`platform/storage` に `Read(key, maxBytes)` を足した（local はディスクから、gcs はバケットから。gcs はまだ本物で試していない）。写真は小さいので Go が読んでバイトで Gemini に渡す。
- **AI なしでも起動できる**：`GOOGLE_CLOUD_PROJECT` が空なら Gemini を作らず、AI の API は 502 を返す（AI を使わない作業なら gcloud の準備がいらない）。

## 追記（2026-10-29）：購入・取引の PR で決めたこと

- **transaction モジュール**（`internal/transaction`）：`transactions`・`reviews` の持ち主。購入・発送・受取評価・出品者評価・取引の一覧と詳細の API。
- **notification モジュール**（`internal/notification`）：`notifications` の持ち主。いまは `Writer.Notify`（1 行入れる）だけ。依存の向きは **transaction → item, notification**。
- **1 つの DB トランザクションを部屋をまたいで使う**（「書き込みの例外」の実装）：`platform/database` の `InTx(ctx, db, fn)` がトランザクションを始めて context に入れ、`TxFromContext(ctx)` で取り出す。item の repository（`SellTo`）と notification の `Writer` は、context にトランザクションがあればそれを使う。テーブルの持ち主は変わらない。
- **item → transaction は直接呼ばない**：商品詳細の `transactionId` は item の SQL が `transactions` を読み取り専用で見る（読み取りの例外）。
- **uid → users.id**：transaction も item と同じく `UserDirectory` インターフェースを定義し、user の usecase を渡す。

## 追記（2026-10-29）：DM の PR で決めたこと

- **dm モジュール**（`internal/dm`）：`dm_threads`・`dm_messages` の持ち主。DM を始める・一覧・1 件・メッセージの読み書き・既読の API。依存の向きは **dm → notification**（item は呼ばない。DM を始める前の商品の確認は dm の SQL が `items`・`transactions` を読み取り専用で見る）。
- **notification**：`Writer.MarkReadByLink`（同じ人・同じ種類・同じ `link_path` の未読の通知をまとめて既読にする）を足した。DM のスレッドを開いたら、そのスレッドの DM 通知を既読にするのに使う。
- **リアルタイム**：いまはチャット画面が 5 秒ごとに `after` で新着を読む（ポーリング）。段階2 で WebSocket（api-design.md 5 章）に置きかえる。

## 追記（2026-10-30）：需要の PR で決めたこと

- **需要ログを書く**：demand の `Recorder`（`RecordSearch`・`RecordItemEvent`）。item は小さなインターフェース `item.DemandRecorder` で呼ぶ（きまり 1・2）。「需要に含めない」・身長と対象の補い方・フィードからのいいねの判定は Recorder（demand）の中、「ログイン中・何か条件がある・1 ページ目か」は item の usecase が決める。
- **需要ログを取りこぼさない**：需要ログ・閲覧数の記録は、item の usecase が**応答を返す前に**行う（`context.WithoutCancel` ＋ 3 秒の打ち切り。失敗はログだけで、探す・見る操作は失敗させない）。速い DB の書き込みだけなので待ち時間は数ミリ秒。2026-10-31 まで応答のあとの goroutine で書いていたが、Cloud Run は応答のあと CPU をほぼ止めるのでやめた（DM の AI 回答と同じ理由）。
- **キーワードの正規化**：ai モジュールの `Normalizer`（ルール → キャッシュ → Gemini 2 秒）。Gemini を呼ぶので ai に置いた。**依存の向きは ai → item のまま**にするため、item は `item.KeywordNormalizer` インターフェースだけを知り、main.go が作ったあとに `itemUsecase.UseDemand(...)` で渡す（NewUsecase の引数は増やさない）。正規化の結果の型（`item.Normalization`）は item に置く（ai が item を import してよい向きなので）。マスタ（カテゴリ・色・素材）は ai の SQL が読む（読み取り専用の共通の表）。
- **`platform/gemini`**：`Request.Fast`（考える量を最小 `MINIMAL` にする）を足した。正規化のように検索の途中で待たせたくない短い仕事に使う。手元の計測で 1 回 0.8〜1.7 秒・入力約 1,000 トークン・出力約 30 トークン。
- **demand → user**：demand は `user.User`（身長・性別・オプトアウト）を `demand.Users` インターフェースで読む（user の usecase に `UserByID`・`UserByFirebaseUID` を足した）。性別 → 対象の変換は `user.TargetForGender` 1 か所（その他・回答しない → nil ＝「どちらも」）。
- **k-匿名性（3 人未満は少数）は demand usecase の `toPublic`・`growthOf` だけ**。item の一覧は「探している人数」で並べ替えはするが、人数そのものは出さない。
- **並び替えの点数とカーソル**：「探している人が多い順」「おすすめ順」は SQL で計算する値なので、1 ページ目の時刻（`asOf`）をカーソルに入れ、続きのページも同じ時刻・同じ集計回で計算する（点数がページの間で変わらず、keyset が正しく動く）。点数は小数 6 桁の文字列のままカーソルに入れる（浮動小数の誤差でずれないように）。
- **いいね・保存・閲覧**は item の持ち物（`likes`・`item_saves`・`item_views`）。

## 追記（2026-10-31）：公開の「質問・コメント」の PR で決めたこと

- **comment モジュール**（`internal/comment`）：`item_comments`・`item_comment_reports` の持ち主。依存の向きは **comment → notification, demand**。商品（出品者・状態・AI の材料・ジャンル）は comment の SQL が `items`・マスタを読み取り専用で見る（読み取りの例外。DM の `GetItemForAIAnswer` と同じ）。
- **投稿の前のチェック**：決まったルール（`moderation.go`、正規表現）→ 必要なときだけ AI。AI は ai モジュールの `CommentReviewer` が `comment.AIChecker` を満たす（**ai → comment**。DM の `ai → dm` と同じ形。main.go で `UseAI` で渡す）。AI の材料は `comment.ItemFacts` を `dm.ItemFacts` に変換して、DM の自動回答と同じ `dmFacts` で作る（同じ形の構造体なので Go の型変換でそのまま移せる。DM の AI のコードは変えていない）。
- **AI はリクエストの中で**：買い手の質問は、チェックと回答を 1 回の Gemini の呼び出しでまとめ、POST の応答に含める（応答のあとの goroutine は使わない）。Gemini が失敗したらルールだけで通す。
- **需要**：comment は demand の `Recorder.RecordItemEvent` を呼ぶ（`EventComment`。フィードからでも「偶然のいいね」の判定はしない）。

## 追記（2026-11-01）：需要の見える化の PR で決めたこと

- 「探している人」を数える SQL は demand（`search_events` の持ち主）に置き、item には小さなインターフェース `SeekerCounter`（`CountSeekersForItems`）で渡す（main.go で demand の repository を渡す）。人数を言葉にする（3 人未満を「少数」）のは `demand.SeekerLabel` だけ。
- 読み取り専用の例外を足した：demand が `items`・`categories`・`transactions` を読む（商品のジャンル・本人の出品と購入）、item が `search_events` を読む（あなたの検索から生まれた新着）。書き込みはしない。
- 札が数えられなくても一覧・詳細は返す（失敗はログだけ）。需要ログの書き込みは今までどおり応答の前。

## 追記（2026-11-01）：「探してます」投稿の PR で決めたこと

- **wanted モジュール**（`internal/wanted`）：`wanted_posts` の持ち主。依存の向きは **wanted → item, demand, notification, comment**（どれも wanted を import しない）。
- **出品されたら書いた人に知らせる**：item は小さなインターフェース `item.WantedMatcher`（`NotifyWantedMatches(ctx, item.ListedItem)`）だけを知り、wanted の usecase がそれを満たす（ai → item と同じ形。main.go で `itemUsecase.UseWanted(...)`）。
- **連絡先のルール**：comment の決まったルールを `comment.ContainsContact` として外に出し、wanted が使う（AI は使わない）。
- **需要ログ**：demand の `Recorder.RecordWantedPost`（`event_type = 'wanted_post'`）。
- **人ごとに中身の違う通知をまとめて入れる**：notification の `Writer.NotifyEach`（1 回の INSERT）。
- 「似た服を買った人」・「同じ条件を探している人」は wanted の SQL が `transactions`・`items`・`users`・`notifications`・`search_events` を読み取り専用で見る（読み取りの例外）。書き込みは持ち主（demand・notification）に頼む。
- どのお知らせも、投稿・出品のリクエストの中で（応答の前に）入れる（Cloud Run は応答のあと CPU を絞るので goroutine は使わない）。

## 追記（2026-11-01）：売りどきアラート・ワンタップ再出品の PR で決めたこと

- **買った服・ワンタップ再出品は item の中**（`relist.go`）：下書きは item の商品（`standby`）なので持ち主は item。`transactions` は読み取り専用で見る（例外）。新しい DB の頼みごとは `relistRepo`（Repository に足さず、`priceDropReader` と同じ小さなインターフェース）。
- **写真を写す**：`platform/storage` に `Copier`（`Copy(src, dst)`）を足した（Local はファイルのコピー、GCS はバケットの中の copy）。Storage インターフェースには足していない（テストの偽物を直さなくてよいように、使う側が型で確かめる）。
- **売りどきアラートは demand の中**（`sell_timing.go`）：需要の集計のジョブ（refresh-demand）の中で、`notification.Writer.NotifyEach` に頼む（依存の向きは demand → notification のまま）。
