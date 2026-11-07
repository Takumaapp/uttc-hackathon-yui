# WantLink ― 需要が見えるフリマ

UTTC ハッカソン（Webコース）提出作品。買い手の検索を匿名の「需要」として集め、売り手に「誰が探しているか」を見せるフリマアプリ。

- フロントエンド：React + TypeScript（`frontend/`、Vercel）
- バックエンド：Go（`backend/`、Cloud Run）
- DB：PostgreSQL（Cloud SQL）
- AI：Gemini（Vertex AI）

設計資料は `docs/` を参照（要件定義・DB設計・API設計・構成・画面の試作）。

## ローカルでの動かし方（バックエンド）

必要なもの：Docker Desktop、Go 1.27。コマンドはリポジトリのいちばん上のフォルダで実行します。

**1. DB を起動する**

```sh
docker compose up -d db
```

**2. テーブルとサンプルデータを入れる**

```sh
# テーブル一式（新しい DB に 1 回だけ）
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/001_init.up.sql
# あとから足した変更（番号順に、それぞれ 1 回だけ）
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/002_more_colors.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/003_user_demand_opt_out.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/004_item_save_weight.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/005_item_hidden_at.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/006_transaction_reviews.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/007_demand_multicolor_likes_saves.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/008_price_and_dm_ai.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/009_official_info.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/010_item_comments.up.sql
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/011_demand_visibility.up.sql
# サンプルデータ（ユーザー 14 人・商品 19 件・いいね・保存・閲覧・30 日分の検索ログ・需要の集計 3 回分）。何度実行しても同じ状態になる
docker compose exec -T db psql -U app -d fleamarket < backend/db/seed/dev_seed.sql
```

**3. サーバーを起動する**

```sh
cd backend
DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable" \
FIREBASE_PROJECT_ID="<Firebase のプロジェクト ID>" \
go run .
```

PowerShell の場合：`$env:DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable"; $env:FIREBASE_PROJECT_ID="<Firebase のプロジェクト ID>"; go run .`

| 環境変数 | 意味 | 既定値 |
| --- | --- | --- |
| `DATABASE_URL` | DB の接続先（必須） | なし |
| `FIREBASE_PROJECT_ID` | Firebase のプロジェクト ID（必須）。ログインのトークンが「このアプリ向けのものか」を確かめるのに使う。`frontend/.env.local` の `VITE_FIREBASE_PROJECT_ID` と同じ値 | なし |
| `PORT` | サーバーのポート | `8080` |
| `ALLOWED_ORIGINS` | ブラウザからのアクセスを許す画面の URL（カンマ区切り） | `http://localhost:5173` |
| `STORAGE_BACKEND` | 写真・動画の置き場所。`local`（手元の開発用。このサーバーが受け取って `backend/.local-media/` に置く）か `gcs`（本番の Cloud Storage）。Cloud Run の上では `local` だと起動しない | `local` |
| `GCS_BUCKET` | `STORAGE_BACKEND=gcs` のときのバケット名（そのときは必須） | なし |
| `PUBLIC_BASE_URL` | このサーバーの URL。`local` のとき、アップロード先と写真・動画の URL に使う | `http://localhost:<PORT>` |
| `LOCAL_MEDIA_DIR` | `local` のときにファイルを置くフォルダ（`backend/` から見た場所） | `.local-media` |
| `GOOGLE_CLOUD_PROJECT` | AI（Vertex AI の Gemini）を使う GCP のプロジェクト ID。**空なら AI なしで起動**し、AI の下書きは「作れませんでした」（502）になる | なし |
| `GOOGLE_CLOUD_LOCATION` | Vertex AI のリージョン | `asia-northeast1`（東京） |
| `GEMINI_MODEL` | 使う Gemini のモデル | `gemini-3.5-flash` |

**AI の下書きについて（手元）**：AI を使うときは、最初に 1 回だけ次を実行して、自分の Google アカウントで Vertex AI を呼べるようにします（鍵ファイルは作りません）。そのうえで `GOOGLE_CLOUD_PROJECT` を付けてサーバーを起動します。

```sh
gcloud auth application-default login
# 起動の例（Git Bash）
DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable" \
FIREBASE_PROJECT_ID="<Firebase のプロジェクト ID>" \
GOOGLE_CLOUD_PROJECT="<GCP のプロジェクト ID>" \
go run .
```

Cloud Run では鍵ファイルはいらず、実行用サービスアカウントに「Vertex AI ユーザー」の権限を付けるだけです。AI を呼んだ記録（モデル・トークン数・かかった時間・結果）はすべて `ai_jobs` テーブルに残ります。

**動画で出品（しゃべるだけ出品）を手元で試すとき**：`STORAGE_BACKEND=local` では Gemini が手元のファイルを読めないので、サーバーが動画の中身を Gemini に送ります。そのため手元では **20MB までの短い動画**で試してください（それより大きいと「AIの下書きを作れませんでした」になります。動画のアップロード・再生は 100MB まで手元でも動きます）。本番（`gcs`）では Cloud Storage の `gs://` の場所を渡すので、100MB・3 分まで使えます。

**検索キーワードの正規化（AI）**：`GET /api/items?q=...` のキーワードは、まず辞書（色名・素材名・カテゴリ名・「170cm」など）で読み取り、わからない言葉（「ボルドー」「ライダース」など）が残ったときだけ Gemini に聞きます（2 秒で打ち切り。結果は `search_keyword_normalizations` に覚えるので、同じキーワードで Gemini を呼ぶのは 1 回だけ）。`GOOGLE_CLOUD_PROJECT` がなくても、辞書とキャッシュだけで検索は動きます。

**需要の集計（手元）**：本番は Cloud Scheduler が 15 分ごとに `POST /api/internal/jobs/refresh-demand` を呼びます。手元では（`JOB_AUDIENCE` などを設定していなければ）誰でも呼べるので、`curl -X POST http://localhost:8080/api/internal/jobs/refresh-demand` で「いま」の集計回を足せます。サンプルデータを入れ直すと、集計回は「7 日前・1 日前・いま」の 3 回分に戻ります（急上昇が見えるように）。

**写真について（手元）**：何も設定しなければ `local` で動き、出品した写真は `backend/.local-media/` に保存されます（Git には載りません。消せば写真も消えます）。アップロード用の URL は起動のたびに変わる鍵で署名しているので、サーバーを再起動すると、それまでに発行した「まだ使っていない URL」は使えなくなります（もう一度選び直せば大丈夫）。
`gcs` はまだ本物の Cloud Storage で試していません（バケット・CORS・権限の準備が必要。`backend/internal/platform/storage/gcs.go` の注意を参照）。

ログインの確認は Google が公開している鍵だけで行うので、`gcloud auth` やサービスアカウントの鍵ファイルは**いりません**。
`docker compose up backend` で動かすときは、いちばん上のフォルダに `.env` を作って `FIREBASE_PROJECT_ID=...` と書いておくと読み込まれます（`.env` は Git に載りません）。

**4. 試す**（別のターミナルで）

```sh
# サーバーと DB が動いているか
curl localhost:8080/api/health

# 商品の一覧（新着順・3 件ずつ）。続きは返ってきた nextCursor を cursor= に入れる
curl "localhost:8080/api/items?limit=3"

# 絞り込み：アウター（子カテゴリも含む）・メンズ・身長 172cm に合う・安い順
curl "localhost:8080/api/items?category=outerwear&gender=mens&height=172&sort=price_asc"

# 商品詳細・出品の選択肢（カテゴリ・色・素材）
curl localhost:8080/api/items/00000000-0000-0000-0001-000000000001
curl localhost:8080/api/categories

# 需要の集計を保存（本番では Cloud Scheduler が 15 分ごとに呼ぶ）→ ランキングを見る
curl -X POST localhost:8080/api/internal/jobs/refresh-demand
curl localhost:8080/api/demand/rankings
```

ランキングでは、探している人が 3 人未満のジャンルは人数・予算を隠して「少数」と表示します。

ログインが必要な API（`/api/auth/register`・`/api/users/me` など）は、トークンなしだと 401 になります。

```sh
curl localhost:8080/api/users/me
# → {"error":{"code":"UNAUTHENTICATED","message":"ログインしてください"}}
```

ログインしての確認は、下の「フロントエンド」を起動して画面から行うのがかんたんです。

**テスト**（DB なしで動く）

```sh
cd backend
go vet ./... && go test ./...
```

本物の DB を使うテスト（同時に 10 人が同じ商品を買っても 1 人だけ成功する・当事者以外は評価できない・DM を同時に始めてもスレッドは 1 つ・2 色の検索は色ごとに 1 人で重みは半分・並び替えを 2 件ずつ読んでも抜けや重複がない）は、環境変数 `TEST_DATABASE_URL` があるときだけ動きます（ないと飛ばします。作った行は最後に消します）：

```sh
cd backend
TEST_DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable" go test -p 2 ./internal/transaction/ ./internal/dm/ ./internal/demand/ ./internal/item/ ./internal/comment/
```

**SQL を変えたとき**は、`backend/` で sqlc を動かして Go コードを作り直します（`docs/architecture.md` の「sqlc の動かし方」）。

## ローカルでの動かし方（フロントエンド）

必要なもの：Node.js 24。先に上のバックエンドを起動しておきます。

**1. Firebase の設定を書く**

```sh
cd frontend
cp .env.example .env.local
```

`.env.local` の `VITE_FIREBASE_*` に値を入れます。値は [Firebase コンソール](https://console.firebase.google.com/) → プロジェクトの設定（歯車）→「全般」タブの下の「マイアプリ」→ ウェブアプリの「SDK の設定と構成」→「構成」に出ている `firebaseConfig` からコピーします。

| `.env.local` の名前 | `firebaseConfig` の項目 |
| --- | --- |
| `VITE_FIREBASE_API_KEY` | `apiKey` |
| `VITE_FIREBASE_AUTH_DOMAIN` | `authDomain` |
| `VITE_FIREBASE_PROJECT_ID` | `projectId`（バックエンドの `FIREBASE_PROJECT_ID` と同じ） |
| `VITE_FIREBASE_APP_ID` | `appId` |
| `VITE_API_BASE_URL` | Go のサーバーの URL（手元なら `http://localhost:8080`） |

これらはブラウザに配られる公開の値で秘密ではありませんが、`.env.local` は Git に載せません（`.gitignore` 済み）。

**2. 起動する**

```sh
cd frontend
npm install
npm run dev
```

ブラウザで http://localhost:5173 を開くとログイン画面が出ます。「Google でログイン」か、メールアドレス＋パスワード（「新規登録」）で入り、初回だけ表示名・身長・性別を入れるとホームに進みます。

ホームの下のタブの「＋出品」→「写真で出品」で、写真を選んで（スマホならカメラも使えます）商品の情報を入れると出品できます。写真は送る前に長い辺 1600px の JPEG に小さくしています。写真が上がると AI が自動で 1 回だけ下書きし（フォームが空のときだけ。あとは「AIに下書きしてもらう」ボタン）、AI が入れた項目に「AI」の印が付きます（直すと消えます）。出品した商品は「マイページ」の「自分の出品」に並び、商品ページから編集・出品の取り下げができます（「さがす」「ホット」はまだ仮の画面です）。

**確認**：`npm run build`（型のチェックとビルド）、`npm run lint`（書き方のチェック）
