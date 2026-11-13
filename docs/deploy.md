# 本番環境（デプロイ）

最終更新：2026-11-01

| 部品 | 置き場所 | 名前・アドレス |
| --- | --- | --- |
| 画面（React） | Vercel（Root Directory `frontend`） | https://uttc-hackathon-yui.vercel.app |
| サーバー（Go） | Cloud Run `asia-northeast1` | `uttc-backend` / https://uttc-backend-839981065378.asia-northeast1.run.app |
| データベース | Cloud SQL for PostgreSQL 17（`db-f1-micro`、バックアップなし） | インスタンス `uttc-db`、DB `fleamarket`、ユーザー `app` |
| 写真・動画 | Cloud Storage `asia-northeast1` | `gs://uttc-media-9bad7b0d`（読み取りだけ公開） |
| 秘密の値 | Secret Manager | `database-url`（Cloud Run に `DATABASE_URL` として渡す） |
| サーバーの実行アカウント | サービスアカウント | `uttc-backend@project-9bad7b0d-7763-4f5a-b88.iam.gserviceaccount.com` |
| 定期ジョブ | Cloud Scheduler `refresh-demand`（15 分ごと、Asia/Tokyo） | サービスアカウント `uttc-scheduler@…` の ID トークン（OIDC）で `POST /api/internal/jobs/refresh-demand` を呼ぶ |

## 権限（最小限）

`scripts/grant-backend-iam.ps1` で付ける。権限を渡す操作なので、プロジェクトの持ち主が自分で実行する。

- プロジェクト：`roles/cloudsql.client`・`roles/aiplatform.user`・`roles/secretmanager.secretAccessor`
- バケット：サーバーに `roles/storage.objectAdmin`、`allUsers` に `roles/storage.objectViewer`
- サーバー自身に `roles/iam.serviceAccountTokenCreator`（アップロード用の期限付き URL に署名するため）
- Cloud Run の入口：`allUsers` に `roles/run.invoker`（ログインの確認はアプリの中で Firebase のトークンで行う）

## サーバーを出し直す

```sh
# backend/ を Cloud Build でビルドして出す。環境変数はファイルで渡す（gcloud.cmd がコマンドラインの記号を壊すため）
gcloud run deploy uttc-backend --source backend --region=asia-northeast1 \
  --service-account=uttc-backend@project-9bad7b0d-7763-4f5a-b88.iam.gserviceaccount.com \
  --add-cloudsql-instances=project-9bad7b0d-7763-4f5a-b88:asia-northeast1:uttc-db \
  --set-secrets=DATABASE_URL=database-url:latest \
  --env-vars-file=run-env.yaml --min-instances=0 --max-instances=2 --memory=512Mi
```

`run-env.yaml`（リポジトリには入れない。秘密は入っていないが、環境ごとに変わるため）：

```yaml
FIREBASE_PROJECT_ID: "project-9bad7b0d-7763-4f5a-b88"
STORAGE_BACKEND: "gcs"
GCS_BUCKET: "uttc-media-9bad7b0d"
GOOGLE_CLOUD_PROJECT: "project-9bad7b0d-7763-4f5a-b88"
GOOGLE_CLOUD_LOCATION: "asia-northeast1"
ALLOWED_ORIGINS: "https://uttc-hackathon-yui.vercel.app,http://localhost:5173"
JOB_AUDIENCE: "https://uttc-backend-839981065378.asia-northeast1.run.app"
JOB_INVOKER_EMAIL: "uttc-scheduler@project-9bad7b0d-7763-4f5a-b88.iam.gserviceaccount.com"
```

**Gemini のやり直し（2026-11-13）**：本番で、`asia-northeast1` の Gemini が約 29.5 秒固まって `500 INTERNAL` を返すことがあった。そこで AI の 1 回の呼び出しは 15 秒（写真の下書きは 22 秒、動画の下書きは 110 秒）で見切り、一時的な失敗か見切りなら、1 秒待って別のリージョンで 1 回だけやり直す。やり直し先は環境変数 `GEMINI_FALLBACK_LOCATION`（未設定なら `global`、空文字にすると無効）。`global` で `gemini-3.5-flash` が呼べることは 2026-11-13 に確かめた。サービスアカウントは同じものでリージョンをまたいで使えるので、権限（IAM）の追加はいらない。写真の下書きは最悪でも約 47 秒（ログに `gemini ok` / `gemini attempt failed` と回・リージョンが出る）。

**最初に呼ぶリージョンを global に（2026-11-14）**：本番のログで、`asia-northeast1` が毎回約 20 秒固まって `500 INTERNAL` を返し、`global` でのやり直しが 3〜5 秒で成功する状態が続いた（需要チェックが毎回 25〜29 秒かかっていた）。そこで Gemini を最初に呼ぶリージョンを環境変数 `GEMINI_LOCATION`（未設定なら `global`）にし、やり直し先の既定を `asia-northeast1` に入れかえた。`GOOGLE_CLOUD_LOCATION` は Gemini には使わない（Cloud Run の環境変数はそのままでよい）。

画面は `main` に取り込むと Vercel が自動で作り直す。Vercel の環境変数は `frontend/.env.example` の 5 つ（`VITE_API_BASE_URL` は上のサーバーのアドレス）。

## 本番の DB に表を作る

パソコンから Cloud SQL Auth Proxy でつなぎ、`backend/db/migrations/*.up.sql` を番号順に流す（サンプルデータは `backend/db/seed/dev_seed.sql`）。

```sh
cloud-sql-proxy --port 6543 project-9bad7b0d-7763-4f5a-b88:asia-northeast1:uttc-db
# 別の画面で（パスワードは Secret Manager の database-url を参照）
psql -h 127.0.0.1 -p 6543 -U app -d fleamarket -v ON_ERROR_STOP=1 -f backend/db/migrations/00X_....up.sql
```

**Windows PowerShell 5.1 で docker の psql を使うとき**：SQL を `Get-Content … | docker run -i … psql` のようにパイプで渡すと、日本語が化ける（010・012・014・016 がこれで化け、019 で直した）。フォルダを `docker run -v "<フォルダ>:/sql:ro" … psql -f /sql/<ファイル>` で見せて、`-f` で読ませる。

**「公式の情報をAIで調べる」を出すとき**：新しいサーバーを出す**前に**、本番の DB に `009_official_info.up.sql` を流す（`ai_jobs` に `official_info` の記録を入れられるようにする。流さずに出すと、この機能は 500 になる）。Google 検索は Vertex AI の Gemini の中で使うので、権限（`roles/aiplatform.user`）や環境変数を足す必要はない。

**「動画で出品（しゃべるだけ出品）」を出すとき**：DB の変更（マイグレーション）はない（`ai_jobs` の `listing_draft_video` は 001 からある）。動画は Vertex AI の Gemini に `gs://uttc-media-9bad7b0d/...` の場所で渡し、Vertex AI がバケットから読む（バケットは読み取りが公開なので、権限の追加はいらないはず。もし Gemini が「読めない」と答えたら、Vertex AI のサービスエージェント `service-<プロジェクト番号>@gcp-sa-aiplatform.iam.gserviceaccount.com` にバケットの `roles/storage.objectViewer` を付ける）。動画の解析はリクエストの中で最大 120 秒かかるので、Cloud Run のリクエストの上限（既定 300 秒）は短くしないこと。ブラウザから動画を PUT するのは写真と同じ署名付き URL なので、写真のアップロードが本番で動いていれば、バケットの CORS は同じ設定（PUT と Content-Type ヘッダーを許可）のままで足りるはず（動画の再生・表紙の切り出しは手元のファイルと公開 URL の `<video>` なので CORS はいらない）。

**「公開の質問・コメント」を出すとき**：新しいサーバーを出す**前に**、本番の DB に `010_item_comments.up.sql` を流す（表 `item_comments`・`item_comment_reports` を作り、`ai_jobs` の `comment_answer`・`comment_moderation`、通知の `item_comment`・`comment_reply`、需要の行動 `comment`（重み 2）を足す）。流さずに出すと、商品詳細の質問・コメントが 500 になる。Gemini は今までと同じ Vertex AI の呼び出しなので、権限・環境変数・バケットの設定を足す必要はない。画面は main に取り込めば Vercel が作り直す。

**「需要の見える化」を出すとき（2026-11-01）**：新しいサーバーを出す**前に**、本番の DB に `011_demand_visibility.up.sql` を流す（`item_saves` に商品ごとのインデックス `item_saves_item_idx` を足すだけ。表・列は変えない。流さずに出しても動くが、マイページの「保存 ○」が遅くなりうる）。そのあとサーバーを出し直し、画面は main に取り込めば Vercel が作り直す。権限・環境変数・バケット・Cloud Scheduler の設定は変えない（Gemini も使わない）。

**「探してます」投稿・売りどきアラート・ワンタップ再出品を出すとき（2026-11-01、migration 012）**：新しいサーバーを出す**前に**、本番の DB に `012_wanted_posts_relist.up.sql` を流す（表 `wanted_posts` を作り、需要の行動 `wanted_post`（重み 4）、通知の `wanted_owner`・`wanted_match`・`sell_timing`、`items.relisted_from_item_id` を足す。足し算だけで、今の行は変えない）。流さずに出すと、探してます・再出品の API が 500 になり、出品のたびに「探してますの照合に失敗」のログが出る（出品そのものは通る）。マイグレーションが増えるので、main に取り込んでも **CD は自動でサーバーを出さない**（上の「自動テスト・自動デプロイ」）。順番は **DB に 012 → サーバーを出し直す → 画面（Vercel は main に取り込めば自動）**。権限・環境変数・バケット・Cloud Scheduler の設定は変えない（Gemini も使わない）。ワンタップ再出品は写真をバケットの中で写す（GCS の copy）。サーバーにはもうバケットの roles/storage.objectAdmin（読み取り・作成）があるので足りるはず（本物の GCS ではまだ試していない。出したあと、写真つきの買った服を 1 回再出品して写真が出るか確かめる）。売りどきアラートは今の refresh-demand のジョブの中で動くので、Cloud Scheduler も変えない。

**値下げ交渉を出すとき（2026-11-02、migration 016）**：新しいサーバーを出す**前に**、本番の DB に `016_price_offers.up.sql` を流す（表 `price_offers` を作り、需要の行動 `price_offer`（重み 4）と通知の `offer_received`・`offer_answered` を足す。足し算だけで、今の行は変えない）。流さずに出すと、購入のたびに承認済みの提案を探す処理が失敗して、**購入そのものが 500 になる**（購入の DB トランザクションの中で offer の表を読むため）。マイグレーションが増えるので、CD は自動でサーバーを出さない。順番は **DB に 016 → サーバーを出し直す → 画面（Vercel は main に取り込めば自動）**。権限・環境変数・Cloud Scheduler は変えない（Gemini も使わない）。

**探している人にオファーを送るとき（2026-11-03、migration 018）**：新しいサーバーを出す**前に**、本番の DB に `018_seeker_offers.up.sql` を流す（表 `seeker_offer_sends` を作り、`price_offers.direction` の CHECK に `seller_to_seekers`、列 `send_id`、通知の種類 `seeker_offer` を足す。足し算だけで、今の行は変えない）。流さずに出すと、購入のたびの承認済み提案の検索は動くが、オファーを送る・履歴を見る API が 500 になる（出品者の「探している人にオファーを送る」の画面でエラーが出る）。マイグレーションが増えるので、CD は自動でサーバーを出さない。順番は **DB に 018 → サーバーを出し直す → 画面（Vercel は main に取り込めば自動）**。権限・環境変数・Cloud Scheduler は変えない。

## 新しいアドレスから使えるようにするとき

画面のアドレスが増えたら、次の 3 か所に足す。

1. Cloud Run の `ALLOWED_ORIGINS`
2. バケットの CORS（`gcloud storage buckets update gs://uttc-media-9bad7b0d --cors-file=...`）
3. Firebase の Authentication → 設定 → 承認済みドメイン

## 「ゲストで試す」を使えるようにする（Firebase の匿名ログイン）

画面の「ゲストで試す」は Firebase の匿名ログインを使う。**Firebase コンソールで有効にしないと動かない**（画面には「ゲストで試す機能は、いま準備中です」と出る。`auth/operation-not-allowed`）。サーバー（Go）の変更・環境変数・DB の変更は要らない。

1. Firebase コンソール（このアプリのプロジェクト）→ **Authentication** を開く
2. **Sign-in method（ログイン方法）** タブ → **新しいプロバイダを追加** → **匿名**（Anonymous）
3. **有効にする** をオンにして **保存**
4. 本番のアドレスが「設定 → 承認済みドメイン」に入っていることを確かめる（Google でのアカウント化に必要。上の「新しいアドレスから使えるようにするとき」）

匿名ユーザーが増えすぎたときは、Authentication の設定で「未使用の匿名アカウントの自動削除」を有効にできる（Identity Platform へのアップグレードが必要。要らなければ放っておいてよい）。

## 費用を止めたいとき

- Cloud SQL を止める：`gcloud sql instances patch uttc-db --activation-policy=NEVER`（戻すときは `ALWAYS`）
- Cloud Run は使われていないとき 0 台になるので、止めなくてよい

## 自動テスト・自動デプロイ（GitHub Actions）

`.github/workflows/ci.yml`。

- プルリクエストと main への push のたびに：サーバー（本物の PostgreSQL 17 に全マイグレーションを当てて gofmt・go vet・go test）と画面（lint・build）
- main に取り込まれ、両方が通ったら：`backend/` に変更があればサーバー（Cloud Run）を自動で入れ替える。画面は Vercel が自動で出す
  - 設定（環境変数・秘密・DB 接続・アカウント）は今の本番のものをそのまま使う（`gcloud run deploy --source` に設定を渡さない）
  - **マイグレーションが増えたときは自動では出さない**（DB を先に変える必要があるため）。今まで通り本人がスクリプトで DB → サーバーの順に出す
- 権限：鍵ファイルは作らず、Workload Identity 連携で GitHub の main ブランチだけがデプロイ専用アカウント `github-deployer` になれる。準備は `scripts/setup-cd.ps1`（権限を渡す操作なので、プロジェクトの持ち主が 1 回だけ実行する）
  - `github-deployer` の権限：`roles/run.developer`・`roles/cloudbuild.builds.editor`・`roles/artifactregistry.reader`・`roles/serviceusage.serviceUsageConsumer`・`roles/logging.viewer`、ソース置き場のバケットに `roles/storage.admin`、バケットの一覧だけを見るカスタムロール `bucketLister`（`storage.buckets.list`。`--source` で送るときに要る）、サーバーとビルドのアカウントに `roles/iam.serviceAccountUser`

## まだやっていないこと

- Demo Day 前の本番データの入れ直し

## 内部ジョブの守り方

`/api/internal/jobs/*` は `auth.RequireJobCaller` で守る。Google の ID トークンの署名・宛先（`JOB_AUDIENCE`）・期限と、メールが `JOB_INVOKER_EMAIL` であることを確かめ、それ以外は 403。
Cloud Run の上でこの 2 つの環境変数が空だと、設定漏れで開いたままにならないよう全部 403 にする（手元の開発では誰でも呼べる）。
Cloud Run の入口は公開のままでよい（アプリの中で確かめるため。`roles/run.invoker` を付ける必要はない）。

```sh
gcloud scheduler jobs create http refresh-demand --location=asia-northeast1 \
  --schedule="*/15 * * * *" --time-zone="Asia/Tokyo" \
  --uri="https://uttc-backend-839981065378.asia-northeast1.run.app/api/internal/jobs/refresh-demand" \
  --http-method=POST --oidc-service-account-email=uttc-scheduler@project-9bad7b0d-7763-4f5a-b88.iam.gserviceaccount.com \
  --oidc-token-audience="https://uttc-backend-839981065378.asia-northeast1.run.app"
```

## WebSocket（需要のリアルタイム表示）の Cloud Run の設定（2026-11-05）

`GET /api/ws`（api-design.md 5.1）。追加のマイグレーション・追加の秘密はない。**設定は変えていない（このリポジトリのコードだけ）。** オーナーが考える項目：

- **リクエストのタイムアウト**：WebSocket は Cloud Run から見ると 1 本の長いリクエストで、タイムアウトで切れる（既定 300 秒）。サーバーは 270 秒（`WS_MAX_LIFETIME`）でこちらから切り、画面が自動でつなぎ直すので、**既定の 300 秒のままでよい**。タイムアウトを延ばす（`--timeout`）と、つなぎっぱなしの時間が増えて無料枠の CPU 時間を使うので、延ばさない方が安全。延ばすなら `WS_MAX_LIFETIME` もそれより短く合わせる
- **同時リクエスト数（`--concurrency`、既定 80）**：WebSocket 1 本が 1 リクエストを使う。サーバーの上限は 200 本（`WS_MAX_CONNS`）なので、80 のままだと 1 台 80 本で次のサーバーが立つ（最大 2 台 → 160 本）。デモの人数が多いなら `--concurrency=200` 以上にするか、`WS_MAX_CONNS` を 80 に下げて合わせる
- **費用**：つながっている間は「処理中のリクエスト」なので、サーバーが起きたままになる（`--min-instances=0` ならつながりが全部切れると 0 台に戻る）。1 接続あたり最長 270 秒、何も送らないと 10 分（`WS_IDLE_TIMEOUT`）、タブが隠れると画面から切る。審査員が使う時間だけ動く想定。抑えたいときは `WS_MAX_CONNS` を下げる
- **LISTEN の接続**：サーバー 1 台につき DB の接続が 1 本増える（つながりがある間だけ）。Cloud SQL の接続数の上限（既定は十分に大きい）に対して最大 2 本
- **CPU の絞り**：開いている WebSocket は処理中のリクエストなので、応答後に CPU が絞られる問題は起きない。NOTIFY は需要ログを書くリクエストの中で終えている
- 環境変数（任意。なければ既定値）：`WS_MAX_CONNS`（200）・`WS_IDLE_TIMEOUT`（10m）・`WS_MAX_LIFETIME`（270s）。許すオリジンは `ALLOWED_ORIGINS` と同じ
