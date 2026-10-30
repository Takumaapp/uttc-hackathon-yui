# grant-backend-iam.ps1
# 本番サーバー（Cloud Run）用のサービスアカウント uttc-backend に、必要な権限だけを渡す。
# 権限を渡す操作なので、プロジェクトの持ち主が自分で実行する。何度実行しても同じ結果になる。

$gcloud = "$env:LOCALAPPDATA\Google\google-cloud-sdk\bin\gcloud.cmd"
$project = "project-9bad7b0d-7763-4f5a-b88"
$sa = "uttc-backend@$project.iam.gserviceaccount.com"
$bucket = "gs://uttc-media-9bad7b0d"

# プロジェクト全体：Cloud SQL への接続・Gemini の利用・Secret Manager の秘密の値の読み取り
foreach ($role in @("roles/cloudsql.client", "roles/aiplatform.user", "roles/secretmanager.secretAccessor")) {
    & $gcloud projects add-iam-policy-binding $project --member="serviceAccount:$sa" --role=$role --condition=None --quiet | Out-Null
    Write-Host "OK  $role"
}

# 写真の保管場所：サーバーは書き込み・確認・読み取りができる
& $gcloud storage buckets add-iam-policy-binding $bucket --member="serviceAccount:$sa" --role="roles/storage.objectAdmin" | Out-Null
Write-Host "OK  バケットへの書き込み（サーバー）"

# 写真の保管場所：商品の写真は誰でも見られる（読み取りだけ）
& $gcloud storage buckets add-iam-policy-binding $bucket --member="allUsers" --role="roles/storage.objectViewer" | Out-Null
Write-Host "OK  写真の公開（読み取りだけ）"

# アップロード用の期限付き URL に署名するため、サーバー自身が自分の名前で署名できるようにする
& $gcloud iam service-accounts add-iam-policy-binding $sa --project=$project --member="serviceAccount:$sa" --role="roles/iam.serviceAccountTokenCreator" | Out-Null
Write-Host "OK  期限付き URL の署名"

Write-Host "すべて完了しました"
