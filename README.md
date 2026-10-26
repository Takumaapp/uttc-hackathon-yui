# 需要が見えるフリマ（仮称）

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
docker compose exec -T db psql -U app -d fleamarket < backend/db/migrations/002_more_colors.up.sql
# サンプルデータ（ユーザー 6 人・商品 17 件・いいね・検索ログ）。何度実行しても同じ状態になる
docker compose exec -T db psql -U app -d fleamarket < backend/db/seed/dev_seed.sql
```

**3. サーバーを起動する**

```sh
cd backend
DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable" go run .
```

PowerShell の場合：`$env:DATABASE_URL="postgres://app:app@localhost:5432/fleamarket?sslmode=disable"; go run .`

| 環境変数 | 意味 | 既定値 |
| --- | --- | --- |
| `DATABASE_URL` | DB の接続先（必須） | なし |
| `PORT` | サーバーのポート | `8080` |
| `ALLOWED_ORIGINS` | ブラウザからのアクセスを許す画面の URL（カンマ区切り） | `http://localhost:5173` |

**4. 試す**（別のターミナルで）

```sh
# サーバーと DB が動いているか
curl localhost:8080/api/health

# 商品の一覧（新着順・3 件ずつ）。続きは返ってきた nextCursor を cursor= に入れる
curl "localhost:8080/api/items?limit=3"

# 絞り込み：アウター（子カテゴリも含む）・メンズ・身長 172cm に合う・安い順
curl "localhost:8080/api/items?category=outerwear&gender=mens&height=172&sort=price_asc"

# 需要の集計を保存（本番では Cloud Scheduler が 15 分ごとに呼ぶ）→ ランキングを見る
curl -X POST localhost:8080/api/internal/jobs/refresh-demand
curl localhost:8080/api/demand/rankings
```

ランキングでは、探している人が 3 人未満のジャンルは人数・予算を隠して「少数」と表示します。

**テスト**（DB なしで動く）

```sh
cd backend
go vet ./... && go test ./...
```

**SQL を変えたとき**は、`backend/` で sqlc を動かして Go コードを作り直します（`docs/architecture.md` の「sqlc の動かし方」）。
