# setup-cd.ps1
# 自動デプロイ（CD）の準備。1 回だけ実行する。
# GitHub の main ブランチ（Takumaapp/uttc-hackathon-yui）から、本番のサーバー（Cloud Run）を入れ替えてよい、という権限を作る。
# 鍵ファイルは作らない（Workload Identity 連携：GitHub が自分の身分証を Google に見せて、その場限りの権限をもらう方式）。
# データベースや公開の設定は変えない。

$gcloud  = "$env:LOCALAPPDATA\Google\google-cloud-sdk\bin\gcloud.cmd"
$project = "project-9bad7b0d-7763-4f5a-b88"
$number  = "839981065378"
$repo    = "Takumaapp/uttc-hackathon-yui"
$sa      = "github-deployer@$project.iam.gserviceaccount.com"

function Step($msg) { Write-Host ""; Write-Host "== $msg" }

Step "1/6 必要な機能（STS）をオンにする"
& $gcloud services enable sts.googleapis.com iamcredentials.googleapis.com --project=$project

Step "2/6 GitHub 用の身分証の受け口（プール）を作る"
& $gcloud iam workload-identity-pools create github --location=global --project=$project `
  --display-name="GitHub Actions" 2>$null
& $gcloud iam workload-identity-pools providers create-oidc github-repo --location=global --project=$project `
  --workload-identity-pool=github --display-name="uttc-hackathon-yui" `
  --issuer-uri="https://token.actions.githubusercontent.com" `
  --attribute-mapping="google.subject=assertion.sub,attribute.repository=assertion.repository,attribute.ref=assertion.ref" `
  --attribute-condition="assertion.repository=='$repo' && assertion.ref=='refs/heads/main'" 2>$null

Step "3/6 デプロイ専用のアカウント github-deployer を作る"
& $gcloud iam service-accounts create github-deployer --project=$project `
  --display-name="GitHub Actions deployer" 2>$null

Step "4/6 デプロイに必要な最小限の権限を付ける"
foreach ($role in @("roles/run.developer", "roles/cloudbuild.builds.editor", "roles/artifactregistry.reader",
                    "roles/serviceusage.serviceUsageConsumer", "roles/logging.viewer")) {
  & $gcloud projects add-iam-policy-binding $project --member="serviceAccount:$sa" --role=$role --condition=None --quiet | Out-Null
  if ($LASTEXITCODE -ne 0) { Write-Host "失敗：$role"; exit 1 }
  Write-Host "  OK $role"
}
# ソースのアップロード先のバケットだけ
& $gcloud storage buckets add-iam-policy-binding "gs://run-sources-$project-asia-northeast1" `
  --member="serviceAccount:$sa" --role="roles/storage.admin" --quiet | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Host "失敗：バケットの権限"; exit 1 }
Write-Host "  OK バケット run-sources"
# 送る前にバケットの一覧を見る（storage.buckets.list）。これだけを持つカスタムロールを作って付ける
& $gcloud iam roles create bucketLister --project=$project `
  --title="Bucket lister (CD)" --permissions="storage.buckets.list" --stage=GA --quiet 2>$null
& $gcloud projects add-iam-policy-binding $project --member="serviceAccount:$sa" `
  --role="projects/$project/roles/bucketLister" --condition=None --quiet | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Host "失敗：bucketLister"; exit 1 }
Write-Host "  OK bucketLister（バケットの一覧だけ）"
# サーバー本体のアカウントと、ビルドで使うアカウントとして動いてよい
foreach ($target in @("uttc-backend@$project.iam.gserviceaccount.com", "$number-compute@developer.gserviceaccount.com")) {
  & $gcloud iam service-accounts add-iam-policy-binding $target --project=$project `
    --member="serviceAccount:$sa" --role="roles/iam.serviceAccountUser" --quiet | Out-Null
  if ($LASTEXITCODE -ne 0) { Write-Host "失敗：$target"; exit 1 }
  Write-Host "  OK actAs $target"
}

Step "5/6 GitHub のこのリポジトリだけが github-deployer になれるようにする"
& $gcloud iam service-accounts add-iam-policy-binding $sa --project=$project `
  --role="roles/iam.workloadIdentityUser" `
  --member="principalSet://iam.googleapis.com/projects/$number/locations/global/workloadIdentityPools/github/attribute.repository/$repo" --quiet | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Host "失敗：GitHub との結びつけ"; exit 1 }
Write-Host "  OK"

Step "6/6 確認"
& $gcloud iam workload-identity-pools providers describe github-repo --location=global --workload-identity-pool=github `
  --project=$project --format="value(name,state)"
Write-Host ""
Write-Host "すべて完了しました"
