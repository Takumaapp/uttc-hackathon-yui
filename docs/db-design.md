# DB 設計書：需要が見えるフリマ

最終更新：2026-11-03（受け取り評価の催促 017） ｜ 対応する DDL：`backend/db/migrations/001_init.up.sql`〜`017_receive_reminder.up.sql`

この文書と DDL は 1 対 1 で対応させます。どちらかを変えたら、もう片方も必ず直します。

---

## 0. 全体の方針（先に読む）

| 方針 | 内容 | 理由 |
| --- | --- | --- |
| DB | PostgreSQL 17（本番は Cloud SQL、手元は docker-compose） | 必須要件。JSON・部分インデックス・集計関数が強い |
| 主キー | ほぼ全部 `uuid`（`gen_random_uuid()`）。ただし `search_events` と `demand_snapshots` は `bigint` の連番 | URL に出る ID は推測されにくい UUID に。外に出ない大量ログは軽い連番に |
| 状態などの選択肢 | PostgreSQL の ENUM 型ではなく `text` ＋ `CHECK` 制約 | 選択肢を足すとき `ALTER TABLE ... DROP/ADD CONSTRAINT` で済み、初心者でも直しやすい |
| 選択肢が多く画面にも出すもの | マスタテーブル（`categories`、`colors`） | Gemini に「この中から選んで」と渡せる。表記ゆれを入口で止められる |
| 時刻 | すべて `timestamptz`（UTC で保存） | 日本時間への変換は画面側で行う |
| お金 | `integer`（円） | 小数が出ないので整数で十分 |
| 削除 | 退会機能は作らない。ユーザーへの外部キーは基本「消させない（RESTRICT）」 | うっかり取引履歴が消える事故を防ぐ |
| 矛盾の防止 | できるだけ DB の制約（CHECK・UNIQUE・外部キー）で防ぐ | Go のコードにバグがあっても、変なデータが入らない |

### 共通の関数（DDL の先頭で作成）

| 名前 | 何をするか |
| --- | --- |
| `set_updated_at()` | 行を更新したとき `updated_at` を今の時刻にする（`users`・`items` に設定） |
| `height_bucket(h)` | 身長を 5cm 刻みのまとまりにする。`round(h / 5.0) * 5` なので **168〜172 → 170、173〜177 → 175** |

### 用語の対応

| 画面での言葉 | DB の値 |
| --- | --- |
| 性別（ユーザー） | `male` 男性 / `female` 女性 / `other` その他 / `unspecified` 回答しない |
| 対象（商品・需要） | `mens` メンズ / `womens` レディース / `unisex` 男女兼用 |
| 商品の状態（メルカリと同じ 6 段階） | 1 新品・未使用 / 2 未使用に近い / 3 目立った傷や汚れなし / 4 やや傷や汚れあり / 5 傷や汚れあり / 6 全体的に状態が悪い |

> **注意：状態の数字は「小さいほど良い」**。絞り込みの `condition_min = 3` は「3 以上に良い状態がほしい」という意味で、条件は `items.condition <= 3` になります（名前は「最低限ほしい状態」の意味で min としています）。

ユーザーの性別 → 対象への変換は `male → mens`、`female → womens`、`other` と `unspecified` → 変換しない（null）です。

---

## 1. テーブル定義

### 1.1 users（ユーザー）

ログインそのものは Firebase Authentication が担当します。このテーブルは「アプリの中のプロフィール」です。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | ユーザー ID |
| firebase_uid | text | NOT NULL, UNIQUE | Firebase の uid。リクエストのたびにこれで本人を探す |
| display_name | text | NOT NULL, 1〜30 文字 | 表示名 |
| avatar_url | text | | アイコン画像の URL |
| bio | text | NOT NULL, 既定 ''、500 文字まで | 自己紹介 |
| height_cm | smallint | 100〜230 | 身長。初期設定で入れる（未設定のあいだは null） |
| gender | text | NOT NULL, 既定 'unspecified'、CHECK | `male` / `female` / `other` / `unspecified` |
| notification_frequency | text | NOT NULL, 既定 'weekly'、CHECK | 「あなたが持っていそうな物」通知の頻度。`off` オフ / `weekly` 週1回（初期設定）/ `daily` 毎日 / `on_rank_in` 自分に合うジャンルがランキングに入るたび（詳しくは 4.6） |
| prefecture | text | CHECK（47 都道府県の名前） | 任意の都道府県（014）。荷物の到着日の目安にだけ使う。住所は持たない。未設定は null。本人にだけ見え、他のユーザーには出さない |
| onboarded_at | timestamptz | | 初期設定（身長・性別）を終えた時刻。null なら初期設定画面へ |
| demand_opt_out | boolean | NOT NULL, 既定 false | 「自分の行動を需要に含めない」設定（オプトアウト）。true の人の行動は search_events に記録しない（003 のマイグレーションで追加） |
| created_at | timestamptz | NOT NULL, 既定 now() | 作成時刻 |
| updated_at | timestamptz | NOT NULL, 既定 now() | 更新時刻（トリガーで自動更新） |

### 1.2 categories / colors（マスタ）

| テーブル | カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- | --- |
| categories | code | text | PK | `jacket` など |
| | parent_code | text | FK → categories.code | 親カテゴリ（`outerwear` など）。親自身は null |
| | name_ja | text | NOT NULL | 表示名 |
| | sort_order | smallint | NOT NULL, 既定 0 | 並び順 |
| colors | code | text | PK | `black` など |
| | name_ja | text | NOT NULL | 表示名（ブラック） |
| | hex | text | NOT NULL, `#RRGGBB` 形式 | 色見本 |
| | sort_order | smallint | NOT NULL, 既定 0 | 並び順 |

初期データは DDL に入っています（親 5 件・子 16 件・色 14 色）。**需要の集計は子カテゴリの粒度**で行います。

### 1.3 items（商品）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | 商品 ID |
| seller_id | uuid | NOT NULL, FK → users | 出品者 |
| status | text | NOT NULL, CHECK | `standby` スタンバイ（持ち物として登録だけ）/ `listed` 出品中 / `sold` 売り切れ / `suspended` 運営が停止 |
| title | text | NOT NULL, 1〜40 文字 | 商品名 |
| description | text | NOT NULL, 既定 ''、1000 文字まで | 説明 |
| category_code | text | NOT NULL, FK → categories | カテゴリ |
| color_code | text | FK → colors | 色 |
| brand | text | 50 文字まで | ブランド（自由入力） |
| size_label | text | 20 文字まで | サイズ表記（`M`、`26.5cm` など） |
| condition | smallint | NOT NULL, 1〜6 | 状態（6 段階） |
| price | integer | 300〜9,999,999 | 価格（円）。スタンバイ中は null 可 |
| shipping_method | text | CHECK | `anonymous_small` 匿名配送(小) / `anonymous_large` 匿名配送(大) / `postal` 郵便 / `courier` 宅配便 |
| gender_target | text | NOT NULL, 既定 'unisex' | `mens` / `womens` / `unisex` |
| fit_height_min | smallint | 100〜230 | 合う身長の下限（AI が推定） |
| fit_height_max | smallint | 100〜230 | 合う身長の上限（AI が推定） |
| fit_height_source | text | `ai` / `seller` | 身長の幅を決めたのが AI か出品者か（AI の下書きの値をそのまま使えば `ai`、出品者が直したら `seller`。画面が送る） |
| source_ai_job_id | uuid | FK → ai_jobs, ON DELETE SET NULL | AI 下書きから作った場合、その記録 |
| listed_at | timestamptz | | 出品した時刻（新着順に使う） |
| sold_at | timestamptz | | 売れた時刻 |
| hidden_at | timestamptz | | 非表示にした時刻（005 のマイグレーションで追加）。取引・DM の履歴がある商品を「削除」したときに入れる。入っている商品は検索・詳細・自分の出品一覧のどこにも出さない |
| reference_price | integer | 500〜2,000,000 | 新品の参考価格（円・税込の目安。013）。AI が Google 検索で調べた値。調べられなかった・自信がないときは null || reference_price_source | text | 200 文字まで | 参考価格の出典の題名（根拠のページが返ったときだけ。ドメイン名のことが多い） || reference_price_url | text | 2,000 文字まで | 出典の URL（Google の転送用の URL。https のもの） || reference_price_at | timestamptz | | 参考価格を調べた時刻。`reference_price` とどちらもあるか、どちらもないか（CHECK `items_reference_price_pair`） |
| created_at / updated_at | timestamptz | NOT NULL | 作成・更新時刻 |

テーブル全体の制約：

- `UNIQUE (id, seller_id)`：取引と DM から「この商品の、この出品者」という組で参照するため（後述）。
- 合う身長は「下限と上限の両方ある」か「両方ない」のどちらか。下限 ≤ 上限。
- `standby` と `suspended` 以外では、価格と配送方法と `listed_at` が必須。`sold` なら `sold_at` が必須。
- 新品参考価格（013）：`reference_price` と `reference_price_at` は「両方ある」か「両方ない」。値は出品のときに `ai_jobs`（`reference_price`）の記録から読んで入れる（画面から価格そのものは受け取らない）。編集では変えない。「○%お得」は保存せず、読むときに出品価格と比べて計算する（`item.DiscountPercent`。価格を値下げしても自動でずれない）。
- `hidden_at` が入っている商品は `listed` にできない（`items_hidden_not_listed`。非表示にした商品を買えないように。005 で追加）。

### 1.4 item_media（写真・動画）

写真は**商品を作る前に**アップロードします（AI 下書きに使うため）。なので `item_id` は最初 null で、商品を作った瞬間に紐づけます。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | メディア ID |
| owner_id | uuid | NOT NULL, FK → users (CASCADE) | アップロードした人 |
| item_id | uuid | FK → items (CASCADE) | 紐づく商品。未紐づけなら null |
| media_type | text | NOT NULL, `photo` / `video` | 種類 |
| storage_path | text | NOT NULL, UNIQUE | Cloud Storage 内の場所（例：`media/{ownerId}/{mediaId}.jpg`） |
| content_type | text | NOT NULL | `image/jpeg`、`video/mp4` など |
| size_bytes | bigint | NOT NULL, > 0 | ファイルの大きさ |
| position | smallint | 0〜10 | 並び順（0 が一番上）。商品に紐づいたら必須 |
| upload_status | text | NOT NULL, 既定 'pending' | `pending` URL 発行済み / `uploaded` アップロード確認済み |
| thumbnail_path | text | | 動画のサムネイル |
| duration_sec | smallint | 1〜180、動画のみ | 動画の長さ（秒） |
| created_at | timestamptz | NOT NULL | 作成時刻 |

**URL ではなく「保存場所（パス）」を持つ理由**：バケット名や配信方法（公開 URL・署名付き URL・CDN）を後から変えても、DB を直さずに済むからです。表示用 URL は Go 側で `https://storage.googleapis.com/{bucket}/{storage_path}` のように組み立てます。

制約：同じ商品で `position` は重ならない（部分 UNIQUE）。**動画は 1 商品 1 本まで**（部分 UNIQUE）。

### 1.5 likes（いいね）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| user_id | uuid | PK の一部, FK → users (CASCADE) | いいねした人 |
| item_id | uuid | PK の一部, FK → items (CASCADE) | 商品 |
| created_at | timestamptz | NOT NULL | いいねした時刻 |

主キーが `(user_id, item_id)` なので、同じ人が同じ商品に 2 回いいねできません。

### 1.6 saved_searches（保存した検索条件）

検索画面の絞り込み項目をそのままカラムにしています（JSON 1 個にまとめるより、新着との照合を SQL で書きやすいため）。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| user_id | uuid | NOT NULL, FK → users (CASCADE) | 保存した人 |
| name | text | NOT NULL, 1〜40 文字 | 条件の名前（例：「黒ジャケット 170」） |
| keyword | text | 100 文字まで | キーワード |
| category_code | text | FK → categories | カテゴリ |
| color_code | text | FK → colors | 色 |
| size_label | text | 20 文字まで | サイズ表記 |
| height_cm | smallint | 100〜230 | 身長で絞り込んだ値 |
| gender_target | text | `mens` / `womens` / `unisex` | 対象 |
| condition_min | smallint | 1〜6 | 最低限ほしい状態（`items.condition <= condition_min`） |
| price_min / price_max | integer | ≥ 0、min ≤ max | 価格帯 |
| notify_enabled | boolean | NOT NULL, 既定 **false** | 新着の通知を受け取るか（**買い手がオンにしたときだけ**通知する、という要件のため既定はオフ） |
| last_checked_at | timestamptz | NOT NULL | 新着との照合を最後にした時刻 |
| created_at | timestamptz | NOT NULL | |

### 1.7 demand_event_weights（需要の行動と重み）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| event_type | text | PK | 行動の種類 |
| weight | smallint | NOT NULL, > 0 | 重み |
| description_ja | text | NOT NULL | 説明 |

初期データ：

| event_type | weight | 意味 |
| --- | --- | --- |
| save | 3 | 検索条件を保存した |
| zero_result | 3 | 検索したが 0 件だった（「欲しいのに無い」一番強い合図） |
| like | 2 | いいねした |
| filtered_search | 2 | 絞り込み検索をした |
| view | 1 | 商品を見た |
| item_save | 3 | 商品を保存した（ブックマーク。004 のマイグレーションで追加。保存の機能そのものは別の PR） |

**重みを Go のコードではなくテーブルに置く理由**：`search_events.event_type` の外部キーとして「ありえない行動名」を防げる／デモ前に重みを調整したくなっても SQL 1 行で変えられる／集計 SQL が `JOIN` 1 つで書ける、の 3 つです。

### 1.8 search_events（暗黙の需要ログ）★この アプリの心臓部

買い手の行動を「正規化した条件」として 1 行ずつ記録します。**画面にも API にも生のまま出しません**（出すのは集計した人数だけ）。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | bigint | PK（連番） | |
| user_id | uuid | NOT NULL, FK → users (CASCADE) | 行動した人（人数を数えるため。外には出さない） |
| event_type | text | NOT NULL, FK → demand_event_weights | 行動の種類 |
| category_code | text | FK → categories | 正規化済みカテゴリ |
| color_codes | text[] | NOT NULL, 既定 `{}`、17 個まで、マスタにあるコードだけ・重複なし（トリガー） | 正規化済みの色（**複数選択**。007 で `color_code` から変更）。空 = 色の指定なし |
| material_codes | text[] | NOT NULL, 既定 `{}`、13 個まで、同上 | 素材（複数選択。内訳だけに使う。007 で `material_code` から変更） |
| height_bucket | smallint | 100〜230 かつ 5 の倍数 | 身長のまとまり（170 = 168〜172cm） |
| height_source | text | `filter` / `profile` / `item` | 身長が「絞り込みで指定された」のか「本人のプロフィールから補った」のか「商品の合う身長の幅のまん中から補った」（`item`。007 で追加）のか |
| gender_target | text | `mens` / `womens` / `unisex` | 対象 |
| condition_min | smallint | 1〜6 | 最低限ほしい状態 |
| price_min / price_max | integer | ≥ 0、min ≤ max | 価格帯（予算の目安に使う） |
| raw_keyword | text | 100 文字まで | 入力されたままのキーワード（正規化の検証用） |
| result_count | integer | ≥ 0 | 検索結果の件数（検索のときだけ） |
| item_id | uuid | FK → items (SET NULL) | いいね・閲覧のときの商品 |
| saved_search_id | uuid | FK → saved_searches (SET NULL) | 保存のときの条件 |
| source | text | `search` / `feed` / `detail` | いいね・保存・閲覧をどの画面から押したか（007 で追加） |
| created_at | timestamptz | NOT NULL | 行動した時刻 |

**各項目の埋め方**（Go の usecase で行う）：

| 行動 | カテゴリ・色・対象 | 身長のまとまり |
| --- | --- | --- |
| 検索・0 件・保存 | 絞り込み条件 ＋ キーワードを Gemini で正規化した結果 | 絞り込みに身長があればそれ（`filter`）、なければ本人のプロフィール身長（`profile`） |
| いいね・閲覧 | その商品のカテゴリ・色・対象 | 本人のプロフィール身長（`profile`） |

- 身長を本人のプロフィールから補うのは、「服を探す人はたいてい自分の体に合う物を探している」からです。補ったかどうかは `height_source` に残すので、あとで分けて分析できます。
- 自分の商品を見たとき・2 ページ目以降を読み込んだときは記録しません（水増し防止）。
- 保存期間は 90 日（集計は 30 日分。余裕を持たせて、それより古い行は定期ジョブで削除）。

### 1.9 search_keyword_normalizations（キーワード正規化のキャッシュ）

「黒 ジャケット」「ブラックのジャケット」「black jacket」を毎回 Gemini に聞くと遅くてお金もかかるので、結果を覚えておきます。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| keyword_key | text | PK | 入力を整えた文字列（全角半角をそろえ（NFKC）、小文字化、空白を 1 つに） |
| category_code | text | FK → categories | 正規化結果のカテゴリ |
| color_codes | text[] | NOT NULL, 既定 `{}` | 正規化結果の色（複数。007 で `color_code` から変更） |
| material_codes | text[] | NOT NULL, 既定 `{}` | 正規化結果の素材（複数。007 で `material_code` から変更） |
| gender_target | text | CHECK | 正規化結果の対象 |
| height_cm | smallint | 100〜230 | キーワードに身長が入っていた場合（「170くらい」→ 170） |
| brand | text | 50 文字まで | 見つかったブランド名 |
| remaining_keyword | text | NOT NULL, 既定 '' | カテゴリ・色に変換できなかった残りの言葉（タイトル検索に使う） |
| ai_job_id | uuid | FK → ai_jobs (SET NULL) | 正規化したときの AI の記録 |
| created_at | timestamptz | NOT NULL | |

### 1.10 demand_scores_live（ビュー）と demand_snapshots（保存テーブル）

#### どちらを選んだか：**「ビュー ＋ スナップショット用の普通のテーブル」**

| 案 | 良い点 | 困る点 |
| --- | --- | --- |
| A. 普通のビューだけ | いつも最新 | 画面を開くたびに 30 日分のログを全部集計 → 重い |
| B. マテリアライズドビュー | SQL 1 つで済む。`REFRESH` で更新 | 上書きなので**過去の順位が残らない**。「今週 1 位」「先週から↑3」が作れない |
| **C. ビュー（計算式）＋ テーブル（結果の保存）** ← 採用 | 計算式はビュー 1 か所にまとまる。結果は時刻つきで残るので順位の変化・通知の重複防止に使える。画面は小さいテーブルを読むだけなので速い | 定期的に書き写すジョブが必要 |

- `demand_scores_live`（ビュー）：**計算のしかた**だけを持つ。いまの瞬間のスコア。
- `demand_snapshots`（テーブル）：15 分ごとに定期ジョブ（Cloud Scheduler → `POST /internal/jobs/refresh-demand`）がビューの結果に順位をつけて書き写す。35 日より古い行は削除。

`demand_snapshots` のカラム：

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | bigint | PK（連番） | |
| snapshot_at | timestamptz | NOT NULL | 集計した時刻（同じ回の行は全部同じ値） |
| rank | integer | NOT NULL, ≥ 1 | その回の順位。`UNIQUE (snapshot_at, rank)` |
| category_code | text | NOT NULL, FK → categories | カテゴリ |
| color_code | text | FK → colors | 色（null ＝ 色の指定なし） |
| height_bucket | smallint | 5 の倍数 | 身長のまとまり（null ＝ 身長の指定なし） |
| gender_target | text | CHECK | 対象（null ＝ 指定なし） |
| people_count | integer | NOT NULL, ≥ 1 | 探している人数（正確な値。**API で出すときに 3 人未満は「少数」に置きかえる**） |
| score | numeric(10,3) | NOT NULL, ≥ 0 | 重みと時間の減衰を入れたスコア（並び順に使う） |
| budget_median | integer | ≥ 0 | 予算の中心（1 人ごとの予算の中央値） |
| condition_min_mode | smallint | 1〜6 | いちばん多かった「最低限ほしい状態」 |

`UNIQUE NULLS NOT DISTINCT (snapshot_at, category_code, color_code, height_bucket, gender_target)`：null（指定なし）どうしも「同じ」とみなして重複を防ぎます（PostgreSQL 15 以上の機能）。

### 1.11 notifications（通知）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| user_id | uuid | NOT NULL, FK → users (CASCADE) | 受け取る人 |
| type | text | NOT NULL, CHECK | `likely_item` あなたが持っていそうな物 / `standby_demand` スタンバイ品に需要が来た / `saved_search_match` 保存条件に合う新着 / `transaction` 取引の進み / `dm_message` DM / `review` 評価が届いた / `receive_reminder` 受け取り評価のお願い（買い手へ。017） |
| title | text | NOT NULL, 1〜100 文字 | 見出し |
| body | text | NOT NULL, 500 文字まで | 本文 |
| link_path | text | | 押したときに開く画面（例：`/hot`、`/transactions/{id}`） |
| payload | jsonb | NOT NULL, 既定 '{}' | 画面で使う追加データ（順位・カテゴリなど） |
| dedupe_key | text | | 重複防止のキー（例：`likely:2026-W44`） |
| read_at | timestamptz | | 既読にした時刻 |
| created_at | timestamptz | NOT NULL | |

`UNIQUE (user_id, type, dedupe_key)`：同じ通知を 2 回送らない。定期ジョブは `INSERT ... ON CONFLICT DO NOTHING` で入れるだけでよくなります。
`UNIQUE (user_id, type, dedupe_key)`：同じ通知を 2 回送らない。定期ジョブは `INSERT ... ON CONFLICT DO NOTHING` で入れるだけでよくなります。

一覧（`GET /api/notifications`、2026-11-01）は `(created_at, id)` の keyset で `notifications_user_created_idx` を使い、画面の一言のために `payload` の `commentId`・`threadId`・`itemId` と `link_path` の取引 ID から、コメント・DM スレッド・取引・商品を LEFT JOIN して、商品のいまのタイトルと相手の表示名を付けます（ID は形を確かめてから uuid にする）。そのためのカラムやマイグレーションは足していません。

### 1.12 transactions（取引）

取引の流れ：**購入 → 発送 → 受取評価（買い手） → 出品者評価 → 取引完了**

| status | 意味 | 次に動く人 |
| --- | --- | --- |
| `purchased` | 購入された（疑似決済済み） | 出品者が発送 |
| `shipped` | 発送された | 買い手が受け取って評価 |
| `received` | 買い手が受取評価をした | 出品者が評価 |
| `completed` | 出品者も評価した → 取引完了 | なし |

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| item_id | uuid | NOT NULL, UNIQUE | 商品（1 商品 1 取引） |
| buyer_id | uuid | NOT NULL, FK → users | 買い手 |
| seller_id | uuid | NOT NULL, FK → users | 出品者 |
| price | integer | NOT NULL, 300〜9,999,999 | 購入時の価格（あとで商品の価格が変わっても残る） |
| shipping_method | text | NOT NULL, CHECK | 購入時の配送方法 |
| status | text | NOT NULL, 既定 'purchased' | 上の表 |
| purchased_at | timestamptz | NOT NULL | 購入時刻 |
| shipped_at | timestamptz | | 発送時刻 |
| received_at | timestamptz | | 受取評価の時刻（＝買い手の評価時刻） |
| seller_reviewed_at | timestamptz | | 出品者評価の時刻 |
| completed_at | timestamptz | | 取引完了の時刻 |
| payment_method | text | NOT NULL, CHECK, 既定 'mock' | 支払い方法（015）。`card` / `konbini` / `balance`（売上金）。`mock` は 015 より前の取引（新しい購入では使わない） |
| carrier | text | CHECK | 運送会社（014）。`yamato` / `sagawa` / `japanpost` / `other`。出品者が発送のとき、またはあとで入れる |
| tracking_number | text | CHECK | 追跡番号（014）。数字とハイフンだけ・先頭と末尾は数字・30 文字まで（数字の個数 8〜20 は usecase で確認） |
| receive_reminder_count | smallint | NOT NULL, 既定 0, CHECK 0〜3 | 受け取り評価の催促を送った回数（017） |
| last_receive_reminder_at | timestamptz | | 最後に催促を送った時刻（017）。回数が 0 のときだけ NULL（CHECK `transactions_receive_reminder_consistent`） |

制約：

- `FOREIGN KEY (item_id, seller_id) REFERENCES items (id, seller_id)`：**「その商品の本当の出品者」以外が seller_id に入らない**ことを DB が保証します。
- 買い手 ≠ 出品者。
- 状態と時刻が矛盾しない（例：`shipped` なのに `shipped_at` が空、を禁止）。
- 売上金（015）：残高の列は持たない。売上金 ＝ 出品者が自分の `completed` の取引の `price` の合計 − 買い手が自分の `payment_method = 'balance'` の取引の `price` の合計。売上金払いの購入は、買い手の `users` の行を `FOR UPDATE` でロックしてから計算する（同じ人の購入が 1 つずつになり、使いすぎない）。索引 `transactions_balance_buyer_idx`（`buyer_id` の部分索引。`payment_method = 'balance'` のみ）。
- 追跡番号（014）：`carrier` と `tracking_number` は「両方ある」か「両方ない」（CHECK `transactions_tracking_pair`）。発送の前には入れられない（CHECK `transactions_tracking_after_ship`。`shipped_at` が入ってから）。入れる・直すのは出品者だけ（usecase で確認）。
- 受け取り評価の催促（017）：別の表は作らず、回数と最後の時刻の 2 列で「24 時間に 1 回」「合計 3 回まで」を決める（再送の履歴は通知 `receive_reminder` に残る）。送るときは `RemindReceive`（`UPDATE transactions SET receive_reminder_count = receive_reminder_count + 1, last_receive_reminder_at = now WHERE id = ? AND status = 'shipped' AND receive_reminder_count < 3 AND 到着の予定日 <= now AND (last_receive_reminder_at IS NULL OR last_receive_reminder_at <= now - 24 時間) RETURNING receive_reminder_count`）1 本だけで判断する。UPDATE は行をロックし、待たされた側は最新の行で条件を見直すので、連打・同時でも 1 回しか通らない。到着の予定日（発送 + 目安の最大の日数）は Go で計算して渡す。
- `seller_reviewed_at` と `completed_at` を分けているのは、段階3 の「配達完了から 48 時間で自動完了」（出品者評価なしで完了）に備えるためです。

### 1.13 reviews（評価）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| transaction_id | uuid | NOT NULL, FK → transactions | どの取引の評価か |
| reviewer_id | uuid | NOT NULL, FK → users | 評価した人 |
| reviewee_id | uuid | NOT NULL, FK → users | 評価された人 |
| reviewer_role | text | NOT NULL, `buyer` / `seller` | 評価した人の立場 |
| rating | text | NOT NULL, `good` / `normal` / `bad` | 良い / 普通 / 悪い（requirements.md の 3 段階。006 で 2 択から変更） |
| comment | text | NOT NULL, 300 文字まで | コメント |
| created_at | timestamptz | NOT NULL | |

`UNIQUE (transaction_id, reviewer_role)`：1 つの取引で、買い手・出品者がそれぞれ 1 回だけ評価できます。

`FOREIGN KEY (transaction_id, tx_buyer_id, tx_seller_id) REFERENCES transactions (id, buyer_id, seller_id)`（006）：`tx_buyer_id`・`tx_seller_id` は `reviewer_role` から DB が自動で計算する列（GENERATED）。**評価した人・された人がその取引の買い手と出品者でなければ入らない**ので、「評価は実際に取引した相手しか付けられない」を DB が保証します。

### 1.14 dm_threads / dm_messages（DM）

DM は**商品ごと・買い手ごと**に 1 スレッド。**買い手からしか始められません。**

`dm_threads`：

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| item_id | uuid | NOT NULL | どの商品についての DM か |
| buyer_id | uuid | NOT NULL, FK → users | スレッドを始めた人（＝買い手） |
| seller_id | uuid | NOT NULL, FK → users | 出品者 |
| buyer_last_read_at | timestamptz | | 買い手が最後に読んだ時刻（未読数の計算用） |
| seller_last_read_at | timestamptz | | 出品者が最後に読んだ時刻 |
| last_message_at | timestamptz | NOT NULL | 最後のメッセージの時刻（一覧の並び順） |
| created_at | timestamptz | NOT NULL | |

「買い手からのみ開始」を守るしくみ：

1. API は「商品ページから DM を始める」入口 1 つだけ。始めた人を必ず `buyer_id` に入れ、`seller_id` は商品から取る。
2. `FOREIGN KEY (item_id, seller_id) REFERENCES items (id, seller_id)` で、seller_id が本当にその商品の出品者であることを DB が保証。
3. `CHECK (buyer_id <> seller_id)` で、出品者が自分の商品にスレッドを作ることを DB が拒否。
4. `UNIQUE (item_id, buyer_id)` で、同じ人が同じ商品に 2 つ作れない。

→ 出品者が買い手に「先に」話しかける方法が、API にも DB にも存在しません。

`dm_messages`：

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | |
| thread_id | uuid | NOT NULL, FK → dm_threads (CASCADE) | スレッド |
| sender_id | uuid | NOT NULL, FK → users | 送った人（スレッドの買い手か出品者のどちらか。usecase で確認） |
| body | text | NOT NULL, 1〜1000 文字 | 本文 |
| created_at | timestamptz | NOT NULL | |

### 1.15 ai_jobs（Gemini の呼び出し記録）

Gemini に「何を渡して」「何が返ってきて」「何秒かかって」「何トークン使ったか」を全部残します。プロンプトを直したときに前後を比べられ、審査でも「AI の使い方を測っている」と説明できます。動画解析も、リクエストの中で終えて結果を返す（2026-10-31。Cloud Run は応答のあと CPU を止めるため、非同期にはしない）ので、このテーブルは記録だけに使います。

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK | ジョブ ID |
| user_id | uuid | FK → users (SET NULL) | 依頼した人（システムの処理なら null） |
| job_type | text | NOT NULL, CHECK | `listing_draft_photo` 写真から下書き / `listing_draft_video` 動画から下書き / `search_normalize` キーワード正規化 / `reference_price` 新品の参考価格の検索（013。010 までの `price_suggestion`・`dm_auto_answer`・`official_info`・`comment_answer`・`comment_moderation` も入る） |
| status | text | NOT NULL, 既定 'pending' | `pending` 待ち / `running` 実行中 / `succeeded` 成功 / `failed` 失敗 |
| model | text | NOT NULL | 使ったモデル名（例：`gemini-3.5-flash`） |
| prompt_version | text | NOT NULL | プロンプトの版（例：`listing_draft_photo_v1`） |
| input | jsonb | NOT NULL | 渡したもの（メディア ID・キーワードなど。画像そのものは入れない）。写真の下書きは `{ "mediaIds": [...], "usedMediaIds": [...], "storagePaths": [...] }` |
| output | jsonb | | 返ってきた JSON。写真の下書きは `{ "raw": <Gemini の生の答え>, "draft": <マスタと照らしたあと＝画面に返したもの>, "modelVersion": "..." }`。失敗で答えが読めなかったときは `{ "raw": "<文字列>" }` |
| error_message | text | | 失敗したときの理由 |
| input_tokens / output_tokens | integer | ≥ 0 | 使ったトークン数（output には Gemini が「考えた」分も含める。料金が出力として数えられるため） |
| latency_ms | integer | ≥ 0 | かかった時間（ミリ秒） |
| created_at / started_at / finished_at | timestamptz | | 依頼・開始・終了の時刻 |

---

## 2. ER 図

```mermaid
erDiagram
    users ||--o{ items : "出品する"
    users ||--o{ item_media : "アップロードする"
    items ||--o{ item_media : "持つ"
    users ||--o{ likes : "いいねする"
    items ||--o{ likes : "いいねされる"
    users ||--o{ saved_searches : "保存する"
    users ||--o{ search_events : "行動する"
    demand_event_weights ||--o{ search_events : "重みを決める"
    items |o--o{ search_events : "見られる"
    saved_searches |o--o{ search_events : "保存として記録"
    categories ||--o{ items : "分類する"
    colors |o--o{ items : "色を表す"
    categories |o--o{ categories : "親子"
    categories ||--o{ demand_snapshots : "集計される"
    users ||--o{ notifications : "受け取る"
    items ||--o| transactions : "購入される"
    users ||--o{ transactions : "買う・売る"
    transactions ||--o{ reviews : "評価される"
    items ||--o{ dm_threads : "問い合わせされる"
    users ||--o{ dm_threads : "買い手として始める"
    dm_threads ||--o{ dm_messages : "含む"
    users ||--o{ ai_jobs : "依頼する"
    ai_jobs |o--o{ items : "下書きを作る"
    ai_jobs |o--o{ search_keyword_normalizations : "正規化する"

    users {
        uuid id PK
        text firebase_uid UK
        text display_name
        smallint height_cm
        text gender
        text notification_frequency
        boolean demand_opt_out
        timestamptz onboarded_at
    }
    items {
        uuid id PK
        uuid seller_id FK
        text status
        text title
        text category_code FK
        text color_code FK
        text brand
        text size_label
        smallint condition
        int price
        text gender_target
        smallint fit_height_min
        smallint fit_height_max
        uuid source_ai_job_id FK
        timestamptz listed_at
    }
    item_media {
        uuid id PK
        uuid owner_id FK
        uuid item_id FK
        text media_type
        text storage_path UK
        smallint position
        text upload_status
    }
    likes {
        uuid user_id PK
        uuid item_id PK
        timestamptz created_at
    }
    saved_searches {
        uuid id PK
        uuid user_id FK
        text keyword
        text category_code FK
        text color_code FK
        smallint height_cm
        int price_min
        int price_max
        bool notify_enabled
    }
    demand_event_weights {
        text event_type PK
        smallint weight
    }
    search_events {
        bigint id PK
        uuid user_id FK
        text event_type FK
        text category_code FK
        text color_code FK
        smallint height_bucket
        text gender_target
        smallint condition_min
        int price_min
        int price_max
        text raw_keyword
        int result_count
        timestamptz created_at
    }
    search_keyword_normalizations {
        text keyword_key PK
        text category_code FK
        text color_code FK
        uuid ai_job_id FK
    }
    demand_snapshots {
        bigint id PK
        timestamptz snapshot_at
        int rank
        text category_code FK
        text color_code FK
        smallint height_bucket
        text gender_target
        int people_count
        numeric score
        int budget_median
    }
    categories {
        text code PK
        text parent_code FK
        text name_ja
    }
    colors {
        text code PK
        text name_ja
        text hex
    }
    notifications {
        uuid id PK
        uuid user_id FK
        text type
        text dedupe_key
        timestamptz read_at
    }
    transactions {
        uuid id PK
        uuid item_id FK
        uuid buyer_id FK
        uuid seller_id FK
        int price
        text status
        timestamptz shipped_at
        timestamptz received_at
        timestamptz completed_at
    }
    reviews {
        uuid id PK
        uuid transaction_id FK
        uuid reviewer_id FK
        uuid reviewee_id FK
        text reviewer_role
        text rating
    }
    dm_threads {
        uuid id PK
        uuid item_id FK
        uuid buyer_id FK
        uuid seller_id FK
        timestamptz last_message_at
    }
    dm_messages {
        uuid id PK
        uuid thread_id FK
        uuid sender_id FK
        text body
    }
    ai_jobs {
        uuid id PK
        uuid user_id FK
        text job_type
        text status
        text model
        text prompt_version
        jsonb input
        jsonb output
        int latency_ms
    }
```

（`demand_scores_live` はビューなので図には入れていません。`search_events` と `demand_event_weights` から計算されます。）

---

## 3. インデックス設計

PostgreSQL は**外部キーに自動でインデックスを作りません**。なので「よく検索する列」「並び替える列」を考えて、必要な分だけ作ります。逆に、書き込みが多いログ（`search_events`）にはインデックスを増やしすぎないようにします（1 つ増えるごとに書き込みが遅くなるため）。

| インデックス | 対象 | 使う場面・理由 |
| --- | --- | --- |
| `users.firebase_uid` (UNIQUE) | users | **全リクエスト**で「トークンの uid → ユーザー」を探す |
| `users_notification_frequency_idx` (notification_frequency) WHERE オフ以外 かつ 身長あり | users | 通知ジョブが「毎日の人」「週1の人」「ランクインのたびの人」だけを取り出す |
| `items_listed_new_idx` (listed_at DESC) WHERE status='listed' | items | ホームの新着一覧。売り切れ・スタンバイを最初から除いた**部分インデックス**なので小さくて速い |
| `items_listed_price_idx` (price) WHERE status='listed' | items | 価格の安い順・高い順 |
| `items_listed_filter_idx` (category_code, color_code, gender_target) WHERE status='listed' | items | 絞り込み検索。「カテゴリ → 色 → 対象」の順に絞ることが多いのでこの順番 |
| `items_standby_match_idx` (同上) WHERE status='standby' | items | 需要ランキングとスタンバイ品の照合（「あなたのスタンバイ品に需要が来ました」） |
| `items_seller_idx` (seller_id, status, created_at DESC) | items | マイページの「出品中・スタンバイ・売り切れ」タブ |
| `items_title_trgm_idx` GIN (title gin_trgm_ops) | items | キーワードの部分一致 `title ILIKE '%ジャケ%'`。普通の B-tree は前方一致しか速くできないので、文字を 3 文字ずつに分けて索引する pg_trgm を使う |
| `items_id_seller_uq` (id, seller_id) UNIQUE | items | 取引・DM の複合外部キーの参照先（このためだけに必要） |
| `item_media_item_position_uq` (item_id, position) | item_media | 商品の写真を順番どおりに取る ＋ 順番の重複防止 |
| `item_media_one_video_uq` (item_id) WHERE video | item_media | 動画 1 本までの保証 |
| `item_media_unattached_idx` (created_at) WHERE item_id IS NULL | item_media | 24 時間たっても商品に紐づかなかった「捨てられた写真」を掃除するジョブ |
| `likes_user_created_idx` (user_id, created_at DESC) | likes | 「いいねした商品」一覧を新しい順に |
| `likes_item_idx` (item_id) | likes | 商品ごとのいいね数 |
| `saved_searches_user_idx` (user_id, created_at DESC) | saved_searches | 保存した条件の一覧 |
| `saved_searches_notify_idx` (category_code) WHERE notify_enabled | saved_searches | 新着が出たとき「通知オンでこのカテゴリを待っている条件」だけを探す |
| **`search_events_created_idx` (created_at)** | search_events | **需要集計の「過去 30 日」**。30 日より前の行を読まずに済む。90 日を過ぎた行の削除にも使う |
| **`search_events_category_created_idx` (category_code, created_at)** | search_events | 商品 1 つ分の需要（「この商品を探している人 N 人」）をリアルタイムに数えるとき。カテゴリで絞ってから 30 日で絞る |
| `search_events_user_created_idx` (user_id, created_at DESC) | search_events | 「あなたの検索から生まれた新着」：本人の最近の検索条件を取る |
| `demand_snapshots_rank_uq` (snapshot_at, rank) | demand_snapshots | ランキング画面：最新回を順位順に読む |
| `demand_snapshots_match_idx` (snapshot_at, height_bucket, gender_target) | demand_snapshots | 「あなたが持っていそうな物」：最新回から本人の身長・性別に合う行だけ取る |
| `notifications_user_created_idx` (user_id, created_at DESC) | notifications | 通知一覧 |
| `notifications_user_unread_idx` (user_id) WHERE read_at IS NULL | notifications | 未読バッジの数（未読だけの小さな部分インデックス） |
| `transactions_buyer_idx` / `transactions_seller_idx` | transactions | マイページの購入履歴・販売履歴 |
| `reviews_reviewee_idx` (reviewee_id, created_at DESC) | reviews | プロフィールの評価一覧 |
| `dm_threads_buyer_idx` / `dm_threads_seller_idx` (… , last_message_at DESC) | dm_threads | DM 一覧を新しい順に |
| `dm_messages_thread_created_idx` (thread_id, created_at DESC) | dm_messages | スレッドのメッセージを新しい順に・さかのぼって読む |
| `ai_jobs_user_created_idx` / `ai_jobs_type_created_idx` | ai_jobs | 自分の AI ジョブの確認／種類ごとの速度・失敗率の分析 |

**身長 5cm 刻みについて**：`search_events` には生の身長ではなく `height_bucket`（5 の倍数）を最初から入れます。こうすると集計で `GROUP BY height_bucket` するだけで済み、関数インデックスもいりません。生の身長を残さないので、個人が特定されにくくなる効果もあります。

**将来データが増えたら**：`search_events` は「時刻順に追記されるだけ」のテーブルなので、`created_at` の B-tree を BRIN インデックス（とても小さい範囲索引）に変える、月ごとにパーティション分割する、などで対応できます。ハッカソンの規模では B-tree で十分です。

---

## 4. 需要の計算方法

### 4.1 ルール（要件定義 5 章のおさらい）

1. 数えるのは**人数**。同じ人が何回検索しても 1 人。
2. 行動に重みがある（検索条件の保存・0 件・商品の保存 = 3、いいね・絞り込み = 2、閲覧 = 1）。
3. 期間は過去 30 日。**古いほど弱く**（7 日たつと半分、14 日で 4 分の 1）。
4. 需要の単位は「カテゴリ × 色 × 身長のまとまり × 対象」。状態と予算は、その単位の「性質」として一緒に出す。
5. **3 人未満は「少数」**と表示（人数も予算も出さない）。

### 4.2 スコアの式

ある需要の単位（例：ジャケット・ブラック・170・メンズ）について：

```
1人ぶんの強さ = その人のその単位への行動のうち、いちばん大きい「重み × 0.5^(経過日数 / 7)」
スコア       = 全員ぶんの「1人ぶんの強さ」の合計
人数         = その単位に 1 回でも行動した人の数
```

「その人のいちばん強い行動だけ」を使うので、1 人が 100 回検索しても最大 3 点にしかなりません（**1 人で順位を操作できない**）。

### 4.3 SQL（`demand_scores_live` ビューの中身）

> **007 で変更**：色が配列（`color_codes`）になったので、ビューは検索 1 行を「選んだ色ごと」に展開し（色なしは NULL の 1 行）、重みを `÷ 選んだ色の数` にする。下の SQL は 001 の形。正確な定義は `007_demand_multicolor_likes_saves.up.sql` と、この文書の最後の追記を見てください。

> **022 で変更**：人数（`people_count`）・予算・状態は「見ただけ（`view`）以外の行動をした人」だけで数える。`view` の重みはスコアにだけ足す。見ただけの人しかいないジャンルは行を出さない。素材の内訳も `view` を外す。商品ページ・撮るだけ需要チェックなどの人数（すべて `view` を外している）と、ホーム・ホットの人数をそろえるため。正確な定義は `022_demand_people_seekers_only.up.sql`。

読みやすさのため型の変換（`::integer` など）を省いて載せています。正確な定義は DDL を見てください。

```sql
WITH recent AS (                      -- ① 過去30日の行動に「重み × 減衰」をつける
    SELECT e.user_id, e.category_code, e.color_code, e.height_bucket, e.gender_target,
           e.condition_min,
           CASE WHEN e.price_min IS NOT NULL AND e.price_max IS NOT NULL
                THEN (e.price_min + e.price_max) / 2
                ELSE COALESCE(e.price_max, e.price_min) END            AS budget_point,
           w.weight * power(0.5, EXTRACT(EPOCH FROM (now() - e.created_at)) / 86400.0 / 7.0)
                                                                        AS decayed_weight
    FROM search_events e
    JOIN demand_event_weights w ON w.event_type = e.event_type
    WHERE e.created_at >= now() - interval '30 days'
      AND e.category_code IS NOT NULL
),
per_user AS (                         -- ② 1人1行にまとめる（同じ人の繰り返しは1人）
    SELECT user_id, category_code, color_code, height_bucket, gender_target,
           max(decayed_weight)                          AS user_score,
           avg(budget_point)                            AS user_budget,
           mode() WITHIN GROUP (ORDER BY condition_min) AS user_condition_min
    FROM recent
    GROUP BY user_id, category_code, color_code, height_bucket, gender_target
)
SELECT category_code, color_code, height_bucket, gender_target,   -- ③ 単位ごとに合計
       count(*)                  AS people_count,
       round(sum(user_score)::numeric, 3) AS score,
       percentile_cont(0.5) WITHIN GROUP (ORDER BY user_budget) AS budget_median,  -- 予算の中心
       mode() WITHIN GROUP (ORDER BY user_condition_min)        AS condition_min_mode
FROM per_user
GROUP BY category_code, color_code, height_bucket, gender_target;
```

- 予算の中心は**平均ではなく中央値**。1 人が「100 万円まで」と入れても引っぱられないため。
- 色や身長を指定しなかった検索は、その列が null の行になります（例：「ジャケット・色指定なし・170cm 前後」）。

### 4.4 スナップショットに書き写す（15 分ごとの定期ジョブ）

```sql
-- $1 = 今回の集計時刻（Go から渡す）
INSERT INTO demand_snapshots
    (snapshot_at, rank, category_code, color_code, height_bucket, gender_target,
     people_count, score, budget_median, condition_min_mode)
SELECT $1,
       row_number() OVER (ORDER BY score DESC, people_count DESC, category_code),
       category_code, color_code, height_bucket, gender_target,
       people_count, score, budget_median, condition_min_mode
FROM demand_scores_live;

DELETE FROM demand_snapshots WHERE snapshot_at < now() - interval '35 days';
```

### 4.5 ランキング画面（近日ホットなジャンル）

```sql
SELECT s.*, c.name_ja AS category_name, col.name_ja AS color_name
FROM demand_snapshots s
JOIN categories c   ON c.code = s.category_code
LEFT JOIN colors col ON col.code = s.color_code
WHERE s.snapshot_at = (SELECT max(snapshot_at) FROM demand_snapshots)
ORDER BY s.rank
LIMIT 20;
```

**匿名性（k-匿名性、k = 3）は API で必ずかける**：

| people_count | API が返す人数 | API が返す予算 |
| --- | --- | --- |
| 3 人以上 | `peopleCount: 12`、`peopleLabel: "12人"` | 500 円単位に丸めた中央値 |
| 1〜2 人 | `peopleCount: null`、`peopleLabel: "少数"` | 出さない（null） |

DB には正確な人数を持ちますが、**Go の demand usecase の 1 か所だけ**で「少数」に置きかえ、ほかの経路から正確な人数が漏れないようにします。前の回との順位の差（`previousRank`）は、24 時間前にいちばん近い回の同じ単位の `rank` と比べて出します。

### 4.6 「あなたが持っていそうな物」

考え方：**ホットなジャンルのうち、本人の身長のまとまり・性別に合うもの**＝本人の体に合う服なので、本人が持っている（または持っていた）可能性が高い。

```sql
-- $1 = ユーザー ID
WITH me AS (
    SELECT height_bucket(height_cm) AS bucket,
           CASE gender WHEN 'male' THEN 'mens' WHEN 'female' THEN 'womens' END AS target
    FROM users
    WHERE id = $1
),
latest AS (
    SELECT max(snapshot_at) AS at FROM demand_snapshots
)
SELECT s.*
FROM demand_snapshots s, me, latest
WHERE s.snapshot_at   = latest.at
  AND s.height_bucket = me.bucket                -- 同じ 5cm のまとまり
  AND (s.gender_target IS NULL                   -- 対象の指定なし
       OR s.gender_target = 'unisex'             -- 男女兼用
       OR s.gender_target = me.target)           -- 本人と同じ性別向け
ORDER BY s.rank
LIMIT 5;
```

- 性別が「回答しない」「その他」の人は `me.target` が null になります。**需要の PR（2026-10-30）から、null の人は「どちらも」としてメンズ・レディース・男女兼用のすべてが合う**ように直しました（requirements.md「よく着る服「どちらも」の人」の決定。上の SQL の形は古い）。身長も、画面の「持っていそうな物」・`matchesMe` では同じまとまりだけでなく **±5cm**（170 の人なら 165〜175）を合うとみなします（demand usecase で判定）。
- 身長が未設定なら `me.bucket` が null になり、何も返りません（画面で「身長を登録すると表示されます」と出す）。
- 画面の文：「あなたと同じ 170cm 前後・男性向けの黒ジャケットが今週 1 位です」。

#### 通知の頻度（`users.notification_frequency`）

ユーザーがプロフィール設定で選びます。共通のルールは「**ランキング 20 位以内**」かつ「**3 人以上**（少数のジャンルでは通知しない）」かつ「本人の身長のまとまり・性別に合う」ことです。

| 値 | 画面の表示 | いつ送るか | 1 回に送る内容 | 重複防止のキー（`dedupe_key`） |
| --- | --- | --- | --- | --- |
| `weekly`（初期設定） | 週1回 | 毎週月曜 9:00（日本時間） | 合うジャンルのうち一番上位の 1 件 | `likely:weekly:2026-W44`（ISO 週） |
| `daily` | 毎日 | 毎日 9:00（日本時間） | 合うジャンルのうち一番上位の 1 件 | `likely:daily:2026-10-26`（日本時間の日付） |
| `on_rank_in` | ランキングに入るたび | 15 分ごとの集計の直後 | **前回の集計では 20 位に入っていなかった**合うジャンル（入ってきたもの）1 件ずつ | `likely:rankin:{ジャンルのキー}:2026-10-26` |
| `off` | オフ | 送らない | — | — |

- 週1・毎日は、朝 9 時に動く別の定期ジョブ（`POST /internal/jobs/send-demand-digest`）が送ります。夜中に通知が飛ばないようにするためです。月曜以外は `weekly` の人を飛ばします。
- `on_rank_in` で「ジャンルのキー」に日付を入れているのは、順位の境目を行ったり来たりするジャンルで 15 分ごとに通知が鳴るのを防ぐためです（**同じジャンルは 1 日 1 回まで**）。
- どの頻度でも `UNIQUE (user_id, type, dedupe_key)` があるので、ジョブが 2 回動いても通知は 2 回送られません。

週1・毎日の SQL（`$1` = 最新の集計時刻、`$2` = 対象の頻度、`$3` = dedupe_key）：

```sql
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
SELECT DISTINCT ON (u.id)                      -- 1人1件（一番上位のものだけ）
       u.id, 'likely_item',
       'あなたが持っていそうな物が人気です',
       '…（Go 側で文を組み立てる）…',
       '/hot',
       jsonb_build_object('rank', s.rank, 'categoryCode', s.category_code, 'colorCode', s.color_code,
                          'heightBucket', s.height_bucket, 'genderTarget', s.gender_target),
       $3                                         -- 例：'likely:weekly:2026-W44'
FROM users u
JOIN demand_snapshots s
  ON s.snapshot_at   = $1
 AND s.height_bucket = height_bucket(u.height_cm)
 AND (s.gender_target IS NULL OR s.gender_target = 'unisex'
      OR s.gender_target = CASE u.gender WHEN 'male' THEN 'mens' WHEN 'female' THEN 'womens' END)
WHERE u.notification_frequency = $2               -- 'weekly' または 'daily'
  AND u.height_cm IS NOT NULL
  AND s.rank <= 20
  AND s.people_count >= 3
ORDER BY u.id, s.rank
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;
```

「ランキングに入るたび」の SQL（`$1` = 今回の集計時刻、`$2` = 前回の集計時刻）：

```sql
WITH entered AS (                                 -- 今回 20 位以内で、前回は 20 位以内になかったジャンル
    SELECT cur.*
    FROM demand_snapshots cur
    WHERE cur.snapshot_at = $1
      AND cur.rank <= 20
      AND cur.people_count >= 3
      AND NOT EXISTS (
          SELECT 1 FROM demand_snapshots prev
          WHERE prev.snapshot_at = $2
            AND prev.rank <= 20
            AND prev.category_code = cur.category_code
            AND prev.color_code    IS NOT DISTINCT FROM cur.color_code      -- null どうしも同じとみなす
            AND prev.height_bucket IS NOT DISTINCT FROM cur.height_bucket
            AND prev.gender_target IS NOT DISTINCT FROM cur.gender_target)
)
INSERT INTO notifications (user_id, type, title, body, link_path, payload, dedupe_key)
SELECT u.id, 'likely_item', 'あなたに合うジャンルがランクインしました', '…', '/hot',
       jsonb_build_object('rank', e.rank, 'categoryCode', e.category_code),
       'likely:rankin:' || e.category_code || ':' || coalesce(e.color_code, '-') || ':'
           || e.height_bucket || ':' || coalesce(e.gender_target, '-') || ':'
           || to_char($1::timestamptz AT TIME ZONE 'Asia/Tokyo', 'YYYY-MM-DD')
FROM users u
JOIN entered e
  ON e.height_bucket = height_bucket(u.height_cm)
 AND (e.gender_target IS NULL OR e.gender_target = 'unisex'
      OR e.gender_target = CASE u.gender WHEN 'male' THEN 'mens' WHEN 'female' THEN 'womens' END)
WHERE u.notification_frequency = 'on_rank_in'
  AND u.height_cm IS NOT NULL
ON CONFLICT (user_id, type, dedupe_key) DO NOTHING;
```

（実際は title/body を Go で作るので、Go で対象を SELECT → 文を作る → INSERT の流れでもかまいません。重複防止は `dedupe_key` が DB で保証します。）

**段階2：スタンバイ品への通知**も同じ形です。`items.status = 'standby'` の商品について、カテゴリ・色・対象が同じで、`fit_height_min <= height_bucket <= fit_height_max` のスナップショット行（3 人以上）があれば `standby_demand` 通知を `dedupe_key = 'standby:{itemId}:{週}'` で入れます。

### 4.7 「あなたの検索から生まれた新着」（買い手への還元）

本人の過去 30 日の `search_events`（`user_id, created_at` のインデックスで速く取れる）の条件と、**その行動のあとに出品された**商品（`items.listed_at > search_events.created_at`）を照合して一覧にします。保存条件で `notify_enabled = true` のものだけは通知（`saved_search_match`）も送ります。

---

## 5. データを守るための決まりごと（まとめ）

- `search_events` の行・正確な人数は API で外に出さない。出すのは集計値だけ、3 人未満は「少数」。
- 売り手 → 買い手への連絡手段は作らない（DM は DB の制約レベルで買い手からのみ）。
- 買い手への通知は、買い手がオンにしたもの（`saved_searches.notify_enabled`）だけ。
- 「あなたが持っていそうな物」通知は本人が選んだ頻度（`users.notification_frequency`）を守る。`off` なら送らない。
- 古いログは消す：`search_events` 90 日、`demand_snapshots` 35 日。

## 追記（2026-10-26）：素材の内訳

- `materials` マスタを追加（コットン・ウール・レザー・スウェードなど13種）。
- `items.material_code`、`search_events.material_code`、`search_keyword_normalizations.material_code` を追加。
- 需要ランキングの行（カテゴリ×色×身長×性別）は分けない。素材は行の中の内訳として扱う。
  - ビュー `demand_material_breakdown_live`：ジャンル×素材ごとの人数（素材の指定なし＝NULL）。
  - `demand_snapshots.material_breakdown`（jsonb）：定期ジョブが内訳を書き写す。例 `{"leather": 3, "suede": 1, "none": 2}`。
- 理由：素材まで行を分けると需要が細かく割れ、ほとんどの行が「少数」表示になるため。

## 追記（2026-10-27）：出品の PR で足したもの

- **004_item_save_weight**：`demand_event_weights` に `item_save`（重み 3、「商品の保存」）を追加（オーナー決定。requirements.md 5 章）。`search_events.event_type` は外部キーなので、行を足すだけで記録できる（CHECK 制約はない）。保存の機能そのものはまだ作っていない。
- **005_item_hidden_at**：`items.hidden_at` と制約 `items_hidden_not_listed` を追加。`DELETE /api/items/{itemId}` は、取引・DM の履歴がなければ行ごと消し（写真の行・いいねは CASCADE で消える）、あれば消さずに `hidden_at` を入れる（requirements.md「出品の取り下げ」）。出品中なら同時にスタンバイに戻す。取引の画面からは引き続き参照できる。**購入の API を作るときは `hidden_at IS NULL` も確かめること。**
- **item_media の使い方**：`storage_path` は `media/{ownerId}/{mediaId}.{jpg|png|webp|mp4|mov|webm}`。`POST /media/upload-urls` で `pending` の行を作り、`complete` でファイルを確かめて `uploaded` にし、`size_bytes` を実際の大きさに直す。商品に紐づけるのは `uploaded` の自分のものだけ。写真の並べ替え・入れかえは「いったん全部はずして付け直す」（`(item_id, position)` の UNIQUE とぶつからないように、同じトランザクションの中で）。
- **手元の開発**：`STORAGE_BACKEND=local` のときファイルは `backend/.local-media/` に置く（Git に載せない）。表示用 URL は `{PUBLIC_BASE_URL}/api/dev-media/{storage_path}`。DB には場所（パス）だけを持つ方針どおり、置き場所を変えても DB は直さなくてよい。

## 追記（2026-10-29）：購入・取引の PR で足したもの

- **006_transaction_reviews**：
  - `reviews.rating` を `good` / `normal` / `bad` の 3 段階にした（requirements.md「取引の評価」。001 は 2 択だった）。
  - `transactions` に `UNIQUE (id, buyer_id, seller_id)`、`reviews` に自動計算の列 `tx_buyer_id`・`tx_seller_id` と外部キー `reviews_parties_fk` を足した。当事者以外の評価は DB が断る（requirements.md のリスク表「評価は実際に取引した相手しか付けられない（DB で保証）」）。
- **購入の流れ**：transaction の usecase が DB トランザクションを始め（`platform/database.InTx`。context に入れて渡す）、その中で
  1. item の `MarkItemSold`：`UPDATE items SET status = 'sold', sold_at = now() WHERE id = ? AND status = 'listed' AND hidden_at IS NULL AND seller_id <> 買う人`。0 行なら買えない（同時に 2 人が押しても 1 人だけが成功する。10 人同時のテストで確認）。理由（ない・自分の商品・売り切れ）は `GetItemSaleState` で見分ける。
  2. `transactions` に価格・配送方法を写して 1 行入れる。
  3. 出品者への通知を 1 行入れる。
- **状態を進める**（発送・受取評価・出品者評価）も `UPDATE ... WHERE status = '前の状態'` で行い、0 行なら 409。評価の行と通知も同じトランザクションの中。
- **notifications**：取引の各段階で 1 行ずつ入れる（type は `transaction` / `review`、`dedupe_key` は `tx:{取引ID}:{purchased|shipped|received|completed}`）。一覧・未読数・既読は api-design.md 4.8（`/api/notifications`。テーブルは変えていない）。
- **住所・支払い方法の列は作っていない**：疑似決済だけで、配送先は画面にデモ用の固定の住所を出すだけ（本物の住所を持つときに列かテーブルを足す）。

## 追記（2026-10-29）：DM の PR で足したもの

- **マイグレーションはなし**：`dm_threads` / `dm_messages` は 001 のまま使う（「買い手からのみ開始」は 1.14 の 4 つのしくみで DB が守る）。
- **書き込み**（dm モジュールの `db/queries/dm.sql`）：
  - スレッドは**最初のメッセージと一緒に**作る（空のスレッドは作らない）。`INSERT ... ON CONFLICT (item_id, buyer_id) DO NOTHING` で、同時に押されても 1 つ（8 人同時のテストで確認）。
  - メッセージを入れるときは同じ DB トランザクションで `last_message_at` を進め、送った人の `*_last_read_at` も同じ時刻にする（自分のメッセージは未読にならない）。`created_at` は `clock_timestamp()`（入れた瞬間の時刻。画面の「この ID より新しいもの」の読み込みで取りこぼしにくくするため）。
  - 既読は `*_last_read_at` を今にするだけ（戻さない）。
- **未読数**は保存せず、読むたびに「相手のメッセージで、自分の `*_last_read_at` より新しいもの」を数える（`dm_messages_thread_created_idx` を使う）。
- **読み取りの例外**：DM を始める前に `items`（出品者・状態・`hidden_at`）と `transactions`（自分が買い手か）を、一覧で `items` / `item_media` / `users` を読む（読み取り専用の JOIN。architecture.md）。
- **notifications**：新しいメッセージで相手に `dm_message` を 1 行。`dedupe_key` は `dm:{スレッドID}:{相手の *_last_read_at（なければ never）}` なので、相手が読むまでは何通送っても 1 件だけ。スレッドを既読にすると、そのスレッドの `dm_message` 通知（`link_path = /dm/{スレッドID}`）も既読にする（notification モジュールの `MarkReadByLink`）。
- **商品の削除との関係**：DM のスレッドがある商品は、これまでどおり行ごとは消さず非表示にする（005。`has_dm`）。

## 追記（2026-10-30）：需要の PR で足したもの（007_demand_multicolor_likes_saves）

- **色・素材の複数選択（オーナー決定）**：「色を複数選んだ人は、選んだ色それぞれのジャンルで 1 人に数え、順位用の重みは選んだ色の数で割る」「素材は内訳だけ」。
  - **採った形：`search_events` は「1 回の検索 = 1 行」のまま、`color_code`・`material_code`（1 つ）を `color_codes`・`material_codes`（配列）に置きかえる。**
  - もう 1 つの案「色ごとに 1 行ずつ入れて `weight_factor` を持つ」は、①api-design 3 章の「1 回の検索で 1 行」が崩れる、②素材も複数のとき「色 × 素材」の行が増えて人数の数え方が複雑になる、③割り算の決まりが Go と SQL の 2 か所に分かれる、ので採らなかった。配列なら、割り算も展開もビュー 1 か所で済み、生のログも「その人が実際に何を選んだか」のまま残る。
  - 配列の中身には外部キーを付けられないので、トリガー `search_events_check_codes` で「マスタにあるコードか」「重複がないか」を確かめる。長さは CHECK（色 17・素材 13 まで）。
  - `demand_scores_live`：`CROSS JOIN LATERAL unnest(色の配列（空なら [NULL]））` で色ごとに展開し、`重み × 減衰 ÷ max(色の数, 1)`。人数は従来どおり distinct な人（同じ人の繰り返しは 1 人）。例：A が「黒・紺」で 1 回、B が「黒」で検索 → 黒は 2 人・スコア ≈ 1 + 2 = 3、紺は 1 人・スコア ≈ 1（実 DB のテストで確認：`internal/demand/db_test.go`）。
  - `demand_material_breakdown_live`：色と素材の両方を展開し、ジャンル × 素材ごとに distinct な人数（素材なしは NULL）。素材はジャンルの行を分けない。
  - `demand_snapshots` の形は変えていない（定期ジョブ `RefreshDemandSnapshot` の SQL もそのまま動く）。
- **`search_events.height_source` に `item`**：いいね・保存・閲覧で、本人の身長が商品の合う身長の幅に入らない（贈り物など）とき、幅のまん中のまとまりで記録する。**`search_events.source`**（`search` / `feed` / `detail`）：いいね・保存をどの画面から押したか。
- **`search_keyword_normalizations`**：色・素材も配列に（`color_codes`・`material_codes`）。中身は Gemini が読み取った結果だけ（ルールで全部わかるキーワードは入れない）。キーは NFKC・小文字・空白 1 つにそろえた形。
- **`item_saves`（新）**：商品の保存（ブックマーク）。`PRIMARY KEY (user_id, item_id)`（何度押しても 1 回分）、`item_saves_user_created_idx (user_id, created_at DESC)`（「保存した商品」一覧）。いいねと違い、本人以外には数も見せない。
- **`item_views`（新）**：商品を見た人。`PRIMARY KEY (item_id, user_id)` なので**閲覧数 = 行の数（同じ人は 1 回）**。`last_viewed_at` は「同じ人・同じ商品で 1 日（日本時間）1 回だけ `view` の需要ログを書く」判定に使う（`INSERT ... ON CONFLICT DO UPDATE ... WHERE last_viewed_at < 今日の 0 時 RETURNING`）。需要ログ（`search_events`）は「需要に含めない」の人・90 日より古い行を持たないので、閲覧数の数え方には使わない。
- **持ち主**：`item_saves`・`item_views`・`likes` は item モジュール。`search_events` は demand。demand の SQL は、フィードからのいいねの判定（同じ人が同じカテゴリ・色の別の商品にいいね・保存・閲覧したか）で `likes`・`item_saves`・`item_views`・`items` を、「持っていそうな物」で本人のスタンバイ品（`items`）を**読み取り専用で**見る（architecture.md の例外）。item の検索 SQL は、並び替え「探している人が多い順」「おすすめ順」のために `demand_snapshots` を読み取り専用で見る。
- **インデックスを足さなかった理由**：閲覧数・保存の数は商品ごとに `(item_id, …)` の主キーで数えられる。フィードの判定は `likes_user_created_idx`・`item_saves_user_created_idx` と `item_views` の主キーで足りる（ハッカソンの規模）。
- **おすすめ（2026-11-02。マイグレーションなし）**：「一緒に見られている商品」は、X を見た人を `item_views` の主キー `(item_id, user_id)`・`likes_item_idx`・`item_saves_item_idx`（011）で集め、その人たちの行動を `item_views_user_idx`・`likes` と `item_saves` の主キー `(user_id, item_id)` で読む。users の `demand_opt_out` を読み取り専用で見る（「需要に含めない」の人は数えない）。「似た商品」は候補を同じ親カテゴリに絞るので `items_listed_filter_idx`（category_code が先頭）が使える。どちらも新しい索引はいらない（api-design.md 4.4）。
- **dev_seed.sql**：ユーザー 14 人・商品 19 件。30 日に散らばった需要ログ（2 色の検索・素材・いいね・保存・閲覧を含む）と、`demand_snapshots` を「7 日前・1 日前・いま」の 3 回分（ビューと同じ計算を `pg_temp` の関数で時刻をずらして実行）作るので、急上昇（+60%・+133%・新しく入った）と前回の順位が手元で見える。**手元専用**：`demand_snapshots` は全部消してから作り直す。

## 追記（2026-10-30）：価格提案と DM の AI 自動回答の PR で足したもの（008_price_and_dm_ai）

- `items.price_negotiation`（`none` = 値下げ交渉を受け付けない / `ok` = 受け付ける。既定は `ok`）と `items.price_negotiation_min`（「〇円まで」の下限。`ok` のときだけ・300〜9,999,999 円）。下限は出品者本人にだけ API で返す。
- `dm_messages.sender_kind`（`user` / `ai`。既定 `user`）と `dm_messages.escalated_at`（買い手が「出品者本人にも聞く」を押した時刻。`ai` のメッセージだけ）。AI のメッセージの `sender_id` は出品者（出品者の代わりに答えたもの）。未読は「sender_id が自分以外」なので、AI のメッセージは出品者の未読に数えない。AI のメッセージでは既読の時刻（`*_last_read_at`）を進めず、`last_message_at` だけ進める。
- `ai_jobs.job_type` に `price_suggestion`（価格提案の説明文）と `dm_auto_answer`（DM の自動回答）。価格提案の説明文のキャッシュは `ai_jobs.input->>'cacheKey'`（商品・日本時間の日付・根拠のハッシュ）で探す（部分インデックス `ai_jobs_cache_key_idx`）。新しい表は作らない。
- `notifications.type` に `price_drop`（いいね・保存した商品の値下げ。dedupe_key = `price_drop:{itemId}:{日本時間の日付}` で 1 人 1 商品 1 日 1 件。2026-11-01 から `price_drop:{itemId}:{新しい価格}`。末尾の追記を参照）と `dm_escalation`（dedupe_key = `dm_escalation:{messageId}`）。
- 価格提案の材料は ai モジュールが読み取り専用で集める（items・likes・item_saves・item_views・search_events。architecture.md「読み取り専用の JOIN」の例外）。

## 追記（2026-10-30）：公式の情報をAIで調べる（migration 009）

- `ai_jobs.job_type` に `official_info`（出品のときに Gemini ＋ Google 検索で公式の情報を調べた記録）。input は入力（brand・title・categoryCode・modelNumber）、output は Gemini の生の答え・返した facts・捨てた行の数・検索した言葉。1 人 1 時間・アプリ全体の 1 日の回数もこの行で数える（既存の `ai_jobs_type_created_idx`）。新しい表は作らない。

## 追記（2026-10-31）：公開の「質問・コメント」（migration 010_item_comments）

持ち主は comment モジュール（`internal/comment`）。API は api-design.md 4.13。

### item_comments（質問・コメント）

| 列 | 型 | 意味 |
| --- | --- | --- |
| id | uuid PK | |
| item_id | uuid NOT NULL → items（ON DELETE CASCADE） | どの商品のコメントか |
| parent_id | uuid → item_comments（CASCADE） | 返信なら質問の ID。NULL ならいちばん上の段（質問）。返信は 1 段だけ（usecase で守る） |
| author_kind | text NOT NULL `'user'` / `'ai'` | AI の回答は `'ai'` |
| author_id | uuid → users（CASCADE） | 書いた人。AI の回答は NULL。出品者かどうかは `items.seller_id` と比べて決める（列に持たない） |
| body | text NOT NULL（1〜300 文字） | 本文 |
| ai_job_id | uuid → ai_jobs（SET NULL） | AI の回答を作った呼び出し |
| deleted_at | timestamptz | 消した時刻。行は残す（返信が残っていれば「削除されたコメント」と出すため）。本文は API では返さない |
| created_at | timestamptz NOT NULL | |

- CHECK `item_comments_author_pair`：人なら `author_id` がある／AI なら `author_id` が NULL でいつも返信（`parent_id` がある）。
- 索引：`(item_id, created_at DESC, id DESC) WHERE parent_id IS NULL`（商品ごとの質問を新しい順・keyset）、`(parent_id, created_at) WHERE parent_id IS NOT NULL`（返信）、`(author_id, created_at DESC)`（1 人 1 時間 20 件の数え上げ）。

### item_comment_reports（通報）

| 列 | 型 | 意味 |
| --- | --- | --- |
| comment_id | uuid → item_comments（CASCADE） | |
| reporter_id | uuid → users（CASCADE） | |
| reason | text（200 文字まで） | 省略可 |
| created_at | timestamptz | |

PK `(comment_id, reporter_id)`：同じ人・同じコメントは 1 回だけ。運営の画面はまだない。

### item_comment_likes（コメントへのいいね。2026-10-31 追加、010 の中）

| 列 | 型 | 意味 |
| --- | --- | --- |
| comment_id | uuid → item_comments（CASCADE） | |
| user_id | uuid → users（CASCADE） | いいねした人 |
| created_at | timestamptz | |

PK `(comment_id, user_id)`：1 人 1 コメント 1 回。自分のコメント・AI の回答・消したコメントには付けられない（usecase で守る）。数は一覧のときに数える（`item_comments` に数の列は持たない）。**需要ログ（search_events）には書かない**（コメントへの共感で、商品を探した合図ではないため）。010 はまだ本番に流していないので、011 を作らず 010 の中に足した。

### 既存の表への足し算

- `ai_jobs.job_type` に `comment_answer`（買い手の質問のチェック ＋ AI の回答を 1 回で）・`comment_moderation`（出品者の書き込み・返信のチェックだけ）。回数の上限（1 人 1 時間 20 回・30 回）もこの行で数える。
- `notifications.type` に `item_comment`（出品者へ：新しい質問）・`comment_reply`（質問した人へ：出品者の返信）。`dedupe_key` は `item_comment:{commentId}`・`comment_reply:{commentId}`。
- `demand_event_weights` に `comment`（重み 2、「商品への公開の質問」）。いいね（2）と同じ強さにした：文字を打って聞くのは「見ただけ（1）」より強いが、保存（3）ほどはっきりした「欲しい」ではないため。既存の行動の重みは変えていない。`search_events.event_type` は外部キーなので、行を足すだけで記録できる（004 と同じ）。

## 追記（2026-11-01）：需要の見える化（migration 011_demand_visibility）

- **011 はインデックス 1 つだけ（足し算）**：`item_saves_item_idx (item_id)`。マイページの自分の出品に「保存 ○」を出すため（`item_saves` の主キーは `(user_id, item_id)` で、商品ごとに数えるには使えない）。閲覧は `item_views` の主キー `(item_id, user_id)`、いいねは `likes_item_idx` で数える。
- **「探している人」の数え方（定義）**：過去 30 日に、その商品に当てはまる需要ログ（`search_events` のうち、検索・0 件・検索条件の保存・いいね・商品の保存・公開の質問。**見ただけ（閲覧 `view`）は数えない**）を 1 回以上残した**人の数**（同じ人は 1 人。重み・減衰は使わない。重みの表 `demand_event_weights` は変えていない）。当てはまる ＝
  - カテゴリ：同じか、その**親カテゴリ**（「アウター」で探した人はジャケットも探している）
  - 色：色の指定なし、または選んだ色の中に商品の色がある（複数色の検索は色ごとに 1 人）
  - 対象：指定なし・男女兼用・同じ対象（商品が男女兼用ならすべて）
  - 身長：身長のまとまりがない・商品に合う身長の幅がない・または幅 ±2cm に入る
  - **出品者本人の行動は数えない**
  - 「需要の多い順」の並び替え（`SearchItems` の `demand_people`）と同じ考え方を、集計回（`demand_snapshots`）ではなく生のログに当てたもの。並び替えはこれまでどおり集計回の値（15 分ごと・ジャンルの最大）を使うので、並び順と札の人数がずれることがある（どちらも「探している人」の目安）。
- **SQL**（`db/queries/demand.sql`）：`CountSeekersForItems`（一覧の商品をまとめて 1 回の SQL。商品ごとに `search_events_category_created_idx (category_code, created_at)` で 30 日分のそのカテゴリだけを読む。N+1 にしない）、`CountSeekersForCondition`（出品フォーム。まだ商品がないので条件を受け取る。予算は 1 人ごとの価格帯のまん中の平均 → その中央値）、`ListMyGenreHints`（ホームのカード用：自分が出品した・買った商品のカテゴリと色。`items`・`transactions` を読み取り専用で見る例外）。`db/queries/item.sql` の `ListFromMySearches`（あなたの検索から生まれた新着。item が `search_events` を読み取り専用で見る例外）と、`ListSellerItems` に `view_count`・`save_count`。
- **k-匿名性（k = 3）**：正確な人数は DB とサーバーの中だけ。外に出す言葉は `demand.SeekerLabel`（0 人 → 出さない、1〜2 人 → 「少数」、3 人以上 → 「N人」）の 1 か所で決める。予算の中心は「3 人以上」かつ「予算を入れていた人が 3 人以上」のときだけ。誰が探しているかは出さない。

## 追記（2026-11-01）：価格のグラフ・3 つの作戦・値下げのお知らせ（マイグレーションなし）

- **表・インデックスは変えない**（012 は作っていない）。
- `GET /api/demand/price-insight` の SQL（db/queries/demand.sql の `PriceInsightBudgets`・`PriceInsightDaily`・`PriceInsightRivals`）：search_events は `search_events_category_created_idx (category_code, created_at)`、items は `items_listed_filter_idx (category_code, color_code, gender_target) WHERE status = 'listed'` を使う。条件の合わせ方は「探している人」（`CountSeekersForCondition`）と同じ。items は demand から読み取り専用で読む（architecture.md の例外）。
- 値下げのお知らせ：送り先は `ListPriceDropRecipients`（likes・item_saves を `likes_item_idx`・`item_saves_item_idx` で商品ごとに引く。以前の「users を全部なめる」形をやめた。多くても 500 人）。入れるのは notification の `CreateNotificationsBatch`（`unnest` で 1 回の INSERT。`ON CONFLICT (user_id, type, dedupe_key) DO NOTHING`）。
- `notifications.dedupe_key`（price_drop）：`price_drop:{itemId}:{新しい価格}`（商品＋新しい価格で 1 人 1 件）。前の形（日付）の行はそのまま残り、害はない。

## 追記（2026-11-01）：探してます投稿・ワンタップ再出品（migration 012_wanted_posts_relist）

DB の変更は 2 つの PR（探してます投稿 → 売りどきアラート・ワンタップ再出品）の分を **012 の 1 本**にまとめた。

### wanted_posts（探してます投稿。持ち主は wanted）

| 列 | 型 | 説明 |
| --- | --- | --- |
| id | uuid PK | |
| author_id | uuid → users ON DELETE CASCADE | 書いた人。**API では返さない**（本人かどうかの判定だけに使う） |
| category_code | text → categories | 子カテゴリか親カテゴリ |
| color_codes | text[] | 0〜17 色。空 ＝ 色は問わない。マスタにあるかは Go で確かめる（`search_events.color_codes` と同じ考え方） |
| gender_target | text NULL | mens / womens / unisex。NULL ＝ どちらでも |
| height_cm | smallint NULL | 100〜230。画面は 5cm のまとまり（155〜180）を選ぶ |
| size_label | text NULL | 20 文字まで |
| budget_max | integer NULL | 300〜9,999,999 |
| note | text | 100 文字まで（連絡先・URL は API で止める） |
| status | text | open / closed（期限切れは `expires_at` と now() で読むときに決める。行は変えない） |
| expires_at | timestamptz | 作ってから 30 日 |
| closed_at | timestamptz NULL | `status = 'closed'` のときだけ（CHECK） |
| created_at | timestamptz | |

インデックス：`wanted_posts_open_new_idx (created_at DESC, id DESC) WHERE status = 'open'`（一覧の keyset）、`wanted_posts_open_category_idx (category_code, created_at DESC) WHERE status = 'open'`（カテゴリで絞る・出品のときの照合）、`wanted_posts_author_idx (author_id, created_at DESC)`（自分の投稿・1 人 5 件・1 日 10 件の確認）。

### 既存の表への足し算

- **`demand_event_weights` に `('wanted_post', 4, '探してます投稿')`**。既存の重みは変えない。4 にした理由：条件を決め、予算とひとことまで書いて公開する、いちばんはっきりした「欲しい」の合図なので、検索条件の保存・0 件・商品の保存（3）より 1 つ上にした。ただし人数はこれまでどおり 1 人（ビュー `demand_scores_live` は 1 人の中でいちばん強い行動だけを使う）なので、投稿をくり返しても順位を独り占めできない。「探している人」の数（見ただけ以外を数える）にもそのまま入る。
- **`notifications.type` に `wanted_owner`・`wanted_match`・`sell_timing`**（`sell_timing` は売りどきアラートの PR で使う）。
- **`items.relisted_from_item_id uuid NULL → items ON DELETE SET NULL`**（ワンタップ再出品の元の商品＝買った商品。売りどき・再出品の PR で使う）。自分自身は指せない（CHECK）。インデックス `items_relisted_from_idx (relisted_from_item_id, seller_id) WHERE relisted_from_item_id IS NOT NULL`（同じ購入品からの再出品がもうあるかを探す）。

### SQL（`db/queries/wanted.sql`）

- 「同じ条件を探している人」（一覧の各投稿に 1 つ）：`search_events` を読み取り専用で見る（例外）。投稿ごとに `search_events_category_created_idx (category_code, created_at)` で 30 日分のそのカテゴリ（と親・子）だけを読む。1 ページ 20 件なので、一覧は 1 回の SQL（相関サブクエリ）。
- 「似た服を買った人」（`ListLikelyOwnersForWanted`）：`transactions`（完了）・`items`・`users`（お知らせの設定）・`notifications`（今日もう受け取ったか）を読み取り専用で見る。`transactions_buyer_idx`・`notifications_user_created_idx` を使う。
- 出品のときの照合（`ListWantedPostsMatchingItem`）：受付中の部分インデックスを使う。
- お知らせはまとめて 1 回の INSERT：notification の `CreateNotificationsEach`（人ごとに見出し・本文・開く先・payload・dedupe_key が違う。`unnest` を並べて 1 行ずつにし、`ON CONFLICT (user_id, type, dedupe_key) DO NOTHING`）。

### 012 の続き：売りどきアラート・ワンタップ再出品で使うもの

- `items.relisted_from_item_id`：ワンタップ再出品で作った商品（最初は `standby` の下書き）が、元の商品（買った服）を指す。商品詳細の `inherited`（「このアプリで受け継がれた服」）と、「同じ買った服からの再出品が出品中・売り切れなら、もう作れない・出品できない」の確認に使う（`items_relisted_from_idx`）。
- 写真：元の `item_media` の行は使い回さず（`storage_path` が UNIQUE）、ファイルを写して新しい行（`upload_status = 'uploaded'`・`item_id` は下書き）を作る。
- 売りどきアラートの SQL（`db/queries/demand.sql` の `ListSellTimingCandidates`）：`transactions`（完了）・`items`・`users`・`notifications` を読み取り専用で見て、服ごとに `search_events` を 2 回数える（いま・7 日前の時点）。どちらも `search_events_category_created_idx` で、その服のカテゴリ（と親）の 37 日分だけを読む。14 日に 1 回・1 人 1 日 1 件は `notifications_user_created_idx` で見る。
- 「買った服」の SQL（`db/queries/item.sql` の `ListPurchasedItems`）は `transactions_buyer_idx` を使い、`transactions` を item から読み取り専用で見る（例外）。「探している人」は持ち主を数えない `CountSeekersForOwnedItems`（demand）。

## 追記（2026-11-02）：新品参考価格（migration 013_reference_price）

- **`items` に 4 列**：`reference_price integer NULL`（500〜2,000,000）、`reference_price_source text NULL`（200 文字まで）、`reference_price_url text NULL`（2,000 文字まで）、`reference_price_at timestamptz NULL`。`reference_price` と `reference_price_at` は「両方ある」か「両方ない」（CHECK `items_reference_price_pair`）。新しい表・索引はなし（一覧は商品 ID の主キーで 1 回の SQL でまとめて読む：`db/queries/item.sql` の `ListReferencePrices`）。
- **`ai_jobs.job_type` に `reference_price`**（CHECK を作り直し）。input は `{ brand, title, categoryCode }`、output は `{ price, sourceTitle, sourceUrl, raw }`（`raw` は Gemini の生の答え）。1 人 1 時間 20 回・全員で 1 日 50 回もこの行で数える（`ai_jobs_type_created_idx`）。
- 出品の保存（`POST /items` の `referencePriceJobId`）は、このジョブの output から価格・出典を読んで items に写す。他人の・失敗した・価格が null のジョブは使わない。
- 取り消し（down）は `reference_price` のジョブの行を消してから CHECK を戻し、4 列と CHECK を落とす。

## 追記（2026-11-02）：配送の追跡番号・都道府県（migration 014_shipping_tracking）

- `users.prefecture`（text、null 可）：47 都道府県の名前の CHECK。荷物の到着日の目安にだけ使う。住所は持たない。Go の一覧（`backend/internal/shipping`）と CHECK の名前が一致することは `internal/transaction` の DB テストで確かめている。
- `transactions.carrier` / `tracking_number`（text、null 可）：運送会社（`yamato` / `sagawa` / `japanpost` / `other`）と追跡番号。2 つは両方あるか両方ない（`transactions_tracking_pair`）。`shipped_at` が入る前は入れられない（`transactions_tracking_after_ship`）。`shipped_at` は 001 からある列なので、新しく足したのはこの 2 列だけ。
- 取引を読む SQL（`GetTransaction`・`ListUserTransactions`）は、到着日数を計算するために買い手・出品者の `users.prefecture` も読む（読み取り専用の JOIN）。都道府県そのものは API に出さず、日数と日付の目安だけを返す。
- 新しい索引はなし。down では 2 つの制約と 3 つの列を落とす（`014_shipping_tracking.down.sql`）。
- 本番への適用：自動デプロイの前に、または代わりに、本番のマイグレーションのスクリプトを実行する。

## 追記（2026-11-02）：支払い方法と売上金（migration 015_payment_methods）

- `transactions.payment_method`（text、NOT NULL、既定 `'mock'`）：CHECK は `mock` / `card` / `konbini` / `balance`。既存の行は `mock` のまま。新しい購入は `card` / `konbini` / `balance` のどれか（入力が省略か `mock` なら `card`）。
- 売上金は保存しない。取引から計算する（`GetBalance`）。出入りの履歴は `ListBalanceHistory`（完了した売上と売上金払いの購入を UNION ALL）。
- 売上金払いの購入：`LockUserForBalance`（`SELECT ... FROM users WHERE id = $1 FOR UPDATE`。書き込みはしない）→ 商品を sold に → 残高を計算 → 足りなければ `INSUFFICIENT_BALANCE` でロールバック → 取引を作る。本物の DB のテスト（`TestConcurrentBalancePurchaseDB`）で、残高 1,500 円・1,000 円の商品 5 つの同時購入が 1 つだけ通ることを確かめている。
- 新しい索引：`transactions_balance_buyer_idx`（`buyer_id`、`WHERE payment_method = 'balance'`）。down では索引と列を落とす（`015_payment_methods.down.sql`）。
- 本番への適用：自動デプロイの前に、または代わりに、本番のマイグレーションのスクリプトを実行する（コードが新しい列を読むので、先に）。


## 追記（2026-11-02）：出品の分析（マイグレーションなし）

新しい表・列・インデックスはなし。`db/queries/insight.sql`（生成先 `internal/insight/insightdb`）が、既存の `items` / `item_views` / `likes` / `item_saves` / `item_media` を読み取り専用で読む（architecture.md の読み取りの例外）。

| 系列 | 使う列 | 日ごとの区切り |
| --- | --- | --- |
| 閲覧 | `item_views.first_viewed_at`（その人のはじめての閲覧。同じ人は 1 行 = 1 回。動画フィードだけで見た行も本物の時刻が入る。`'-infinity'` なのは `last_viewed_at` だけ） | `Asia/Tokyo` の日付 |
| いいね | `likes.created_at` | 同上 |
| 保存 | `item_saves.created_at` | 同上 |

3 つの表とも時刻の列があるので、すべて日ごとに数えられる（飛ばした系列はない）。出品者本人の行は数えない。`ListInsightDailyCounts` は 3 表を `UNION ALL` した 1 回の SQL（商品の数だけ投げない）。EXPLAIN では `item_views_pkey`（item_id 先頭）、`likes_item_idx`、`item_saves_item_idx` が使われた。「探している人」の 7 日前の時点は `demand.sql` の `CountSeekersForItemsBefore`（`CountSeekersForItems` と同じ条件で、`search_events` の期間を days_ago 日ずらす。`search_events_category_created_idx` を使う）。

## 追記（2026-11-02）：値下げ交渉（migration 016_price_offers）

決定事項は requirements.md「値下げ交渉の決定事項」、API は api-design.md 4.18。持ち主は `offer`（`internal/offer`。SQL は `db/queries/offer.sql`）。

### price_offers（値下げ交渉の提案）

| カラム | 型 | 制約 | 説明 |
| --- | --- | --- | --- |
| id | uuid | PK, 既定 gen_random_uuid() | |
| item_id | uuid | NOT NULL, FK → items (CASCADE) | 商品 |
| direction | text | NOT NULL, 既定 `'buyer_to_seller'`, CHECK (`buyer_to_seller` だけ) | 提案の向き。**将来「出品者 → 探している人」を足すときは、この CHECK を広げる**（いまは作らない） |
| buyer_id | uuid | NOT NULL, FK → users (CASCADE) | 提案した買い手 |
| seller_id | uuid | NOT NULL, FK → users (CASCADE) | 商品の出品者（一覧を速くするための写し） |
| listing_price | integer | NOT NULL, CHECK 300〜9,999,999 | 提案した時点の出品価格 |
| price | integer | NOT NULL, CHECK 300〜9,999,999 | 提案の値段 |
| message | text | NOT NULL, 既定 '', CHECK 100 文字まで | ひとこと |
| status | text | NOT NULL, 既定 `'pending'`, CHECK | `pending` / `approved` / `declined` / `purchased` / `closed` |
| responded_at | timestamptz | | 返事をした時刻 |
| expires_at | timestamptz | | 承認の期限（承認から 48 時間） |
| created_at / updated_at | timestamptz | NOT NULL, 既定 now() | |

- 制約：`UNIQUE (item_id, buyer_id, direction)`（1 人 1 商品 1 つ。出し直しは `INSERT ... ON CONFLICT DO UPDATE` で同じ行を上書きして `pending` に戻す）、`buyer_id <> seller_id`、`price < listing_price`、`price * 2 >= listing_price`（半額以上）、`approved`/`purchased` なら `expires_at` と `responded_at` がある、`declined` なら `responded_at` がある。
- 索引：`price_offers_item_pending_idx (item_id, created_at DESC) WHERE status = 'pending'`（商品ごとの返事待ち）、`price_offers_seller_pending_idx (seller_id, updated_at DESC) WHERE status = 'pending'`（出品者の届いた交渉）、`price_offers_buyer_idx (buyer_id, item_id)`（買い手の自分の提案・購入のときの承認済みの検索）。
- **期限切れは行を変えない**：`approved` の行の `expires_at` を読むとき（Go の `EffectiveStatus`）と購入のとき（SQL の `expires_at > now()`）に now() と比べる。期限切れにするバックグラウンドのジョブはない。
- 状態の動き：`pending` →（出品者）→ `approved` / `declined`。`approved` →（買い手が購入）→ `purchased`。商品が売れると、残りの `pending` / `approved` は `closed`。出し直すと `pending` に戻る。

### 購入のときの SQL（同じ DB トランザクション。`transaction` が `offer` の `Redeem` を呼ぶ）

1. `MarkItemSold`（既存。`UPDATE items ... WHERE status = 'listed'` — 同時に買う人はここで直列になり、2 人目は 0 行）。
2. `RedeemApprovedOffer`：`UPDATE price_offers SET status = 'purchased' WHERE item_id AND buyer_id AND status = 'approved' AND expires_at > now() RETURNING id, price`。
3. `CloseOpenOffersForItem`：その商品の `pending` / `approved` を `closed` に。
4. `CreateTransaction`（`price` ＝ 2 の値段か出品価格。`transactions.price` は実際に払った値段）。

提案を出す側（`GetOfferItem`）は商品の行を `FOR SHARE` で読んでから upsert する。購入の `UPDATE items` は共有ロックが外れるまで待つので、売り切れた商品に返事待ちの提案が残らない（ロックの順は「商品 → 提案」で購入と同じ。デッドロックしない）。

### 既存の表への足し算

- `demand_event_weights` に `price_offer`（重み 4）。`search_events` に `event_type = 'price_offer'` の行を入れる（`item_id` つき、`source = 'detail'`）。「探している人」の SQL は `event_type <> 'view'` で数えているので、SQL の変更は要らない。
- `notifications.type` の CHECK に `offer_received`（出品者へ）・`offer_answered`（買い手へ）。
- down（`016_price_offers.down.sql`）：この 2 種類の通知と `price_offer` の需要の行を消してから CHECK を戻し、`price_offers` を落とす。ローカルで「down → up」を確かめた。
- 本番への適用：自動デプロイの前に、本番のマイグレーションのスクリプトを実行する（コードが新しい表を読むので、先に）。

## 017 受け取り評価の催促（2026-11-03）

- `transactions` に `receive_reminder_count`（smallint、0〜3）・`last_receive_reminder_at`（timestamptz）を足す。CHECK `transactions_receive_reminder_consistent`：回数が 0 のときだけ時刻が NULL。
- `notifications.type` の CHECK に `receive_reminder`（買い手へ）。
- down（`017_receive_reminder.down.sql`）：`receive_reminder` の通知を消してから CHECK を戻し、2 列を落とす。ローカルで「up → down → up」を確かめた。
- 本番への適用：自動デプロイの前に、本番のマイグレーションのスクリプトを実行する（コードが新しい列を読むので、先に）。

## 018 探している人にオファーを送る（2026-11-03）

決定事項は requirements.md「探している人にオファーを送る（出品者 → 探している人）の決定事項」、API は api-design.md 4.19。持ち主は `offer`（SQL は `db/queries/offer.sql`。受け取り手の候補を返す `ListSeekerIDsForItem` だけ `db/queries/demand.sql`）。

### seeker_offer_sends（送信の記録。新しい表）

出品者が「探している人」に送った 1 回 ＝ 1 行。受け取った人は**ここに持たない**（人数だけ）。

| 列 | 型 | 説明 |
| --- | --- | --- |
| `id` | uuid PK | |
| `item_id` | uuid → `items`（CASCADE） | 商品 |
| `seller_id` | uuid → `users`（CASCADE） | 送った出品者 |
| `listing_price` | integer（300〜9,999,999） | 送った時点の出品価格 |
| `price` | integer（300〜9,999,999） | オファーの金額。CHECK：`price < listing_price`、`price * 2 >= listing_price` |
| `message` | text（100 文字まで） | ひとこと |
| `recipient_count` | integer（3〜100） | 届いた人数（k = 3 と 100 人の上限を CHECK でも守る） |
| `sent_at` | timestamptz | 送った時刻。「24 時間に 1 回」「合計 3 回」を数える元 |

索引：`seeker_offer_sends_item_idx (item_id, sent_at DESC)`。

### price_offers への足し算

- `direction` の CHECK を `('buyer_to_seller', 'seller_to_seekers')` に広げた。`seller_to_seekers` の行は、受け取った人が `buyer_id`、送った出品者が `seller_id`。はじめから `status = 'approved'`・`expires_at = 送信から 48 時間`。
- `send_id uuid → seeker_offer_sends（CASCADE）`。CHECK `price_offers_send_id_matches_direction`：`seller_to_seekers` の行だけ `send_id` を持つ。索引 `price_offers_send_idx (send_id) WHERE send_id IS NOT NULL`（送信ごとの「買われた数」）。
- 一意制約 `(item_id, buyer_id, direction)` はそのまま：同じ人は同じ商品に、値下げ交渉の行とオファーの行を 1 行ずつ持てる。前の送信の行（期限切れなど）が残っている人に次の送信が届くときは、同じ行を `ON CONFLICT DO UPDATE` で新しい送信の内容に置きかえる（有効なオファーを持つ人の行は、先に `UPDATE` で更新する）。
- 値下げ交渉の側（`ListOffersForSeller`）は `direction = 'buyer_to_seller'` だけ読む。`GetMyOfferForItem` は向きを問わず、使えるものを安い順に先に返す。`RedeemApprovedOffer` は買い手の期限内の承認済みのうち、いちばん安い 1 件を `purchased` にする。

### 送信の流れ（二重送信の防止）

1 つの DB トランザクションで、`SELECT ... FROM items WHERE id = $1 FOR UPDATE`（商品の行をロック）→ `seeker_offer_sends` の履歴を読み直す → 24 時間・3 回・金額の検査 → 受け取る人を選ぶ（`ListSeekerRecipients`。`ORDER BY random() LIMIT 100`。すでに有効なオファーを持つ人は `has_offer` で印をつけるだけで外さない）→ `INSERT seeker_offer_sends`（人数は両方の合計）→ 持つ人は `UpdateSeekerOffers`（同じ行を 1 回の UPDATE で新しい金額・期限・`send_id` に）→ 新しい人だけ `INSERT price_offers ... SELECT ... FROM unnest(buyer_ids)`（1 回）→ `CreateNotificationsEach`（1 回）。購入（`items` の `listed → sold` の更新）も同じ行を更新するので、送信と購入は順番に処理される。

### 既存の表への足し算

- `notifications.type` の CHECK に `seeker_offer`（受け取った人へ。出品者の名前は入れない）。
- down（`018_seeker_offers.down.sql`）：`seeker_offer` の通知と `seller_to_seekers` の行を消してから CHECK・列・索引を戻し、`seeker_offer_sends` を落とす。ローカルで「up → down → up」を確かめた。
- 本番への適用：自動デプロイの前に、本番のマイグレーションのスクリプトを実行する（コードが新しい表・列を読むので、先に）。

## 追記（2026-11-05）：需要のリアルタイム表示の NOTIFY チャンネル（マイグレーションなし）

表・列は増やさない。PostgreSQL の LISTEN / NOTIFY を 1 つだけ使う。

| チャンネル | 送る側 | 受ける側 |
|---|---|---|
| `demand_events` | `demand` の `InsertEvent`（search_events に 1 行書いた直後、**同じリクエストの中で** `SELECT pg_notify('demand_events', '')`）。閲覧（view）は「探している人」に数えないので送らない | `realtime` の listener（サーバーごとに専用の接続を 1 本。画面が 1 つ以上つながっている間だけ LISTEN する） |

- 中身（payload）は空。受けた側が「購読中の商品の人数を数え直す」（`CountSeekersForItems`、1 回の SQL）ので、中身はいらない
- NOTIFY は DB のコミットのあとに届く。受けた側は約 1 秒まとめてから数え直す
- LISTEN は直接つなぐ接続が必要（PgBouncer のトランザクションモードでは使えない。本番の Cloud SQL への接続（`--add-cloudsql-instances`）は直接つなぐのでそのまま使える）
- つなぎ直したあと・最初の接続のときは、取りこぼしを埋めるために必ず 1 回数え直す

## 020 見張りと値下げ提案（2026-11-08）

- **closet_watches**（持ち主は demand）：`id`、`user_id`（FK users, CASCADE）、`category_code`（FK）、`color_code`（FK, NULL＝色の指定なし）、`gender_target`（mens/womens/unisex）、`fit_height_min/max`（合う身長の幅。両方 NULL か両方あり）、`media_id`（FK item_media, ON DELETE SET NULL。チェックで上げた写真。pending のまま使う。**掃除のジョブはこの表が指すメディアを消さない**）、`title`（100 文字まで）、`people_at_save`、`created_at`、`last_alerted_at`（見張りの売りどきを最後に知らせた時刻。14 日に 1 回）。`UNIQUE (user_id, media_id) WHERE media_id IS NOT NULL`（同じ写真で 2 回保存しない）。1 人 20 件までは usecase（保存の SQL の中で数える）で止める。
- **price_hint_dismissals**：`item_id`（PK, FK items, CASCADE）、`dismissed_at`。「このままにする」を押した商品（14 日は提案を出さない・知らせない）。
- **notifications.type** に `closet_watch`（見張りの売りどき）・`price_hint`（値下げ提案）を足す。1 日 1 件（日本時間）と 14 日 1 回の確認のため、`notifications_demand_alert_idx (user_id, created_at DESC) WHERE type IN ('sell_timing','closet_watch','price_hint')` を足す。
- 売りどきアラート（`ListSellTimingCandidates`）の「1 日 1 件」は、売りどき・見張り・値下げ提案をまとめて数えるように変えた（14 日に 1 回は売りどき自身だけ）。

## 021 ピックアップの掲載（2026-11-09）

- **item_promotions**（持ち主は pickup）：`item_id`（PK, FK items, CASCADE）、`seller_id`（FK users, CASCADE。出品者ごとの上限を数えやすくするため。items.seller_id と同じ値）、`started_at`、`ends_at`（`> started_at`）。1 商品に 1 行。**`ends_at` が今より先で、商品が出品中・非表示でないものが「掲載中」**。やめるときは行を消す。期限が切れた行は「載せる」で同じ行を作り直す（`ON CONFLICT … DO UPDATE … WHERE ends_at <= now()`）。売れた・非表示は読むときに items の状態で外す（行は残る）。履歴・表示回数・料金の列は持たない（無料。表示回数は記録しない）。
- 上限（出品者ごとに掲載中 3 件）は、載せる SQL の中で数える（数えてから入れる間に同時のリクエストが入ると、まれに超える。デモの規模では許す）。
- 他の表（items・item_media・categories・likes・item_saves・item_views）は**読み取り専用の JOIN の例外**で読むだけ（architecture.md）。新しい索引は `item_promotions_seller_idx (seller_id, ends_at DESC)`・`item_promotions_ends_idx (ends_at DESC)`。
