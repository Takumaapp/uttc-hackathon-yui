# WantLink ― 需要が見えるフリマ

**「いくらで売れるか」ではなく「誰が探しているか」が見えるフリマアプリ。**
買い手の検索・いいね・保存などを匿名の「需要」として集め、売り手に「この服を探している人が 19 人います」と見せて出品を後押しします。

UTTC ハッカソン（Webコース）提出作品・個人開発。

- **公開先**：https://uttc-hackathon-yui.vercel.app （スマホ幅で見る想定。登録なしの「ゲストで試す」で全機能を触れます）
- **構成**：React + TypeScript（Vercel）／ Go（Cloud Run）／ PostgreSQL 17（Cloud SQL）／ Gemini（Vertex AI）／ Firebase Authentication ／ Cloud Storage

## 画面

| ホーム：いま探されているもの | 撮るだけ需要チェック | 買う人にも「着なくなったら」 | 需要マップ |
| :---: | :---: | :---: | :---: |
| <img src="docs/images/home.jpg" width="200" alt="ホーム。需要インデックス39人と、いま多い探しもの"> | <img src="docs/images/check.jpg" width="200" alt="撮るだけ需要チェック。この服を探している人15人・予算の中心12,000円"> | <img src="docs/images/resale.jpg" width="200" alt="商品ページの着なくなったら。売るなら12,000円前後、実質約2,800円で着られる"> | <img src="docs/images/map.jpg" width="200" alt="需要マップ。カテゴリと色ごとの探している人の数"> |
| 検索・いいね・保存から、いま探されている服と人数が分かる | 服を撮るだけで、探している人の数と予算が出品前に分かる | 売るならいくらか・実質いくらで着られるかを見せて、買う後押しをする | どの条件が探されていて、出品が足りないかが一目で分かる |

## 解きたい困りごと

| 立場 | 困りごと | WantLink の答え |
| --- | --- | --- |
| 買い手 | 「こういう服が欲しい」のに見つからない。見つからなかった検索はどこにも残らない。フリマアプリをせっかく開いたのに収穫がない | 検索そのものが需要として売り手に届く。0 件の検索でも「売り手に届けました」と返す |
| 売り手 | クローゼットの服が売れるのか、いくらなら売れるのか分からず、出品まで進まない。断捨離できずに箪笥の肥やしが増えていく。 | 写真を撮るだけで「探している人の数」と「その人たちの予算」が分かる。「需要があるなら、この服売っちゃうか」という、断捨離を促進する働きをする |

## 主な機能

**需要が見える（いちばんの柱）**
- 検索・いいね・保存・コメント・交渉などの行動を、重みをつけて匿名の需要として記録し、15 分ごとに集計
- ホームの「需要インデックス」・いま探されているもの・急上昇ランキング（ホット）・需要マップ
- 商品ごとの「探している人 ○人」をリアルタイムに更新（WebSocket）。3 人未満は「少数」と表示して人数を出さない
- 撮るだけ需要チェック：写真を撮ると、探している人の数と予算の中心が分かる
- 出品フォーム：探している人の数・予算に届く人数・価格の見通し（単純な線形回帰）・3 つの価格の作戦
- 持っていそうな服の通知・売りどきアラート・ワンタップ再出品（このアプリで買った服が手がかり）
- 「探してます」の投稿と、探している人へのオファー（売り手から値段を提示）
- マイページの「あなたの需要レポート」・出品ごとの分析

**動画で出品（サブの柱）**
- しゃべるだけ出品：服を映しながら話した動画から、AI がタイトル・説明文・条件を下書き
- 縦スクロールの動画フィード「動画で探す」
- 動画にはいいねやコメント、探している人の人数、保存、その他もろもろの機能をつけていてSNSのようにリール動画を見ることができる

**フリマの基本**
- 写真で出品（AI 下書き）・検索と絞り込み・並び替え・いいね・保存・公開の質問とコメント
- 購入（疑似決済：カード・コンビニ・売上金）→ 発送・追跡番号・到着の目安 → 受け取り評価 → 完了。受け取りの催促
- 値下げ交渉（出品価格の半額以上。承認されると 48 時間その値段で買える）・見張りと値下げの提案
- DM（買い手からだけ始められる）・お知らせ・Google／メール／ゲストのログイン

## Gemini の使いどころ（説明文づくり以外にも）

| 場面 | していること |
| --- | --- |
| 写真・動画から出品の下書き | 条件（カテゴリ・色・素材・合う身長の幅）と説明文を作る。同じ呼び出しで**出品禁止物のチェック**もする |
| 検索キーワード・声で探す | 「ボルドーのライダース」や話した言葉を、色・カテゴリなどの条件に直す（辞書で読めないときだけ呼び、結果は覚えておく） |
| 価格の相談 | 需要データ（予算・人数・ライバル数）からルールで選んだ作戦の理由を、AI が文章にする。渡した材料にない数字が入った答えは使わない |
| 新品の参考価格・公式の情報 | Google 検索つきで調べる。検索の根拠と結び付かない行は捨て、出典つきで載せる |
| DM・質問への自動回答 | 商品のデータにはっきり書かれていることだけ AI が答える（作り話をさせない）。答えられないときは出品者に回す |
| コメントの見張り | 決まったルールのチェックのあと、あやしい投稿だけ AI が判定する |

AI を呼んだ記録（入力・結果・トークン数・かかった時間）はすべて `ai_jobs` テーブルに残します。1 人あたり 1 時間の回数の上限と、全体の 1 日の上限を設けています。

## 仕組み

```mermaid
flowchart LR
  B["スマホのブラウザ<br/>React (Vercel)"] -- "REST + Firebase ID トークン" --> API["Go API サーバー<br/>Cloud Run"]
  B <-->|"WebSocket<br/>探している人の数"| API
  B -- "署名付き URL で直接アップロード" --> GCS[("Cloud Storage<br/>写真・動画")]
  API --> DB[("Cloud SQL<br/>PostgreSQL 17")]
  API --> AI["Vertex AI<br/>Gemini"]
  API -. "トークンの確認" .-> FA["Firebase Auth"]
  SCH["Cloud Scheduler<br/>15 分ごと"] -- "OIDC" --> API
  GH["GitHub Actions"] -- "Workload Identity<br/>（鍵ファイルなし）" --> API
```

## 技術の工夫

- **モジュラーモノリス**：サーバーは 1 つ。中は需要・取引・DM などの機能ごとのモジュールに分け、それぞれ `handler → usecase → repository` の 3 層。SQL は `sqlc` で型つきの Go コードにする
- **需要の匿名性**：見せるのは人数と予算だけで、誰が探しているかは出さない。3 人未満は「少数」と表示する（k = 3）。検索を需要に数えない設定も選べる
- **リアルタイム更新**：需要が記録されると PostgreSQL の `NOTIFY` → サーバーの `LISTEN` → 約 1 秒まとめて数え直し → 人数が変わった商品だけ、見ている人の画面へ WebSocket で送る
- **同時購入の防止**：10 人が同時に同じ商品を買っても成功は 1 人だけ。本物の DB を使うテストで確かめている
- **認証**：Firebase の ID トークン（JWT）を Google の公開鍵で確かめる。定期ジョブの入口は Cloud Scheduler の OIDC トークンだけを受け付ける
- **CI/CD**：プルリクエストのたびに、本物の PostgreSQL にマイグレーションを当てて Go のテスト・`gofmt`・`go vet`、画面の lint とビルドを実行。main に取り込むと Cloud Run へ自動でデプロイする（DB の変更があるときは止めて、手順どおり DB を先に変える）
- **AI のコストと安全**：回数の上限・結果のキャッシュ・呼び出しの記録。出品禁止物は下書きと同じ 1 回の呼び出しで判定する
- **テスト**：Go のテスト関数 380 以上（需要の集計・取引・交渉・AI の応答の解釈など）

## フォルダの構成

```
backend/                Go の API サーバー
  internal/demand/        需要の記録・集計・ランキング・価格の見通し
  internal/item/          出品・検索・商品詳細
  internal/transaction/   購入・発送・評価・売上金
  internal/offer/         値下げ交渉・探している人へのオファー
  internal/ai/            Gemini を使う機能
  internal/realtime/      WebSocket（探している人の数）
  internal/…              dm・comment・notification・wanted・insight・shipping・pickup・user
  internal/platform/      認証・設定・DB・ストレージ・HTTP の共通部品
  db/migrations/          DB の変更（001〜021）
  db/queries/             sqlc の SQL
  db/seed/                サンプルデータ（開発用・発表用）
frontend/src/           React の画面（screens/）と部品（components/）
docs/                   設計資料
.github/workflows/      CI/CD
```

## 設計資料

- [要件定義](docs/requirements.md)
- [アーキテクチャ](docs/architecture.md)
- [DB 設計](docs/db-design.md)
- [API 設計](docs/api-design.md)
- [デプロイ手順](docs/deploy.md)
- [画面の試作](docs/wireframe/index.html)

---


## ローカルでの動かし方（バックエンド）

必要なもの：Docker Desktop、Go 1.27。コマンドはリポジトリのいちばん上のフォルダで実行します。

**1. DB を起動する**

```sh
docker compose up -d db
```

**2. テーブルとサンプルデータを入れる**

```sh
# テーブル一式（新しい DB に、001 から番号順に 1 回ずつ。CI と同じ当て方）
for f in backend/db/migrations/*.up.sql; do
  echo "== $f"
  docker compose exec -T db psql -U app -d fleamarket -v ON_ERROR_STOP=1 -q < "$f"
done
# 開発用のサンプルデータ（ユーザー 14 人・商品 19 件・いいね・保存・閲覧・30 日分の検索ログ・需要の集計 3 回分）。何度実行しても同じ状態になる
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
本番は `gcs`（Cloud Storage）で動いています。バケット・CORS・権限の準備は [docs/deploy.md](docs/deploy.md) を参照。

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

ブラウザで http://localhost:5173 を開くと、はじめての案内のあとにログイン画面が出ます。「Google でログイン」・メールアドレス＋パスワード（「新規登録」）・「ゲストで試す（登録なし）」のどれかで入り、初回だけよく着る服（メンズ／レディース／どちらも）と身長を選ぶとホームに進みます。

下のタブの「＋出品」→「写真で出品」で、写真を選んで（スマホならカメラも使えます）商品の情報を入れると出品できます。写真は送る前に長い辺 1600px の JPEG に小さくしています。写真が上がると AI が自動で 1 回だけ下書きし（フォームが空のときだけ。あとは「AIに下書きしてもらう」ボタン）、AI が入れた項目に「AI」の印が付きます（直すと消えます）。出品した商品はマイページから見られ、商品ページから編集・出品の取り下げができます。

**確認**：`npm run build`（型のチェックとビルド）、`npm run lint`（書き方のチェック）
