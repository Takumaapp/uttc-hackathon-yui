#!/usr/bin/env bash
# デモ用の商品写真を、photos.csv の URL からダウンロードする。バケット名を渡したときだけ、Cloud Storage にも上げる。
#
#   ./fetch_photos.sh                  … ダウンロードだけ（photos/ フォルダに保存。Git には載らない）
#   ./fetch_photos.sh <バケット名>      … ダウンロードして、gs://<バケット名>/demo/ にアップロード
#
# 何度実行しても同じ結果になる（すでにある写真は取り直さない。アップロードも同じ名前で上書き）。
# Git Bash（Windows）でも動く。アップロードには gcloud が必要（gcloud auth login 済みであること）。
# 写真は Unsplash / Pexels の無料ライセンス（CREDITS.md）。ダウンロードのとき 0.3 秒ずつ間をあける。
set -euo pipefail

cd "$(dirname "$0")"
BUCKET="${1:-}"
CSV="photos.csv"
DIR="photos"
mkdir -p "$DIR"

ok=0; skipped=0; failed=0
# 1 行目（見出し）を飛ばして読む。列：file,item,position,image_url,source_page,photographer,license
tail -n +2 "$CSV" | tr -d '\r' | while IFS=, read -r file item position url page by license; do
  [ -z "$file" ] && continue
  dest="$DIR/$file"
  # すでにあって、JPEG として読めるならそのまま使う
  if [ -s "$dest" ] && [ "$(head -c 2 "$dest" | od -An -tx1 | tr -d ' \n')" = "ffd8" ]; then
    echo "skip    $file"
    continue
  fi
  tmp="$dest.part"
  code=$(curl -sSL --retry 3 --retry-delay 2 -o "$tmp" -w '%{http_code} %{content_type}' "$url" || true)
  status="${code%% *}"; ctype="${code#* }"
  if [ "$status" = "200" ] && [[ "$ctype" == image/jpeg* ]] && [ "$(head -c 2 "$tmp" | od -An -tx1 | tr -d ' \n')" = "ffd8" ] && [ "$(wc -c < "$tmp")" -gt 5000 ]; then
    mv "$tmp" "$dest"
    echo "ok      $file ($(wc -c < "$dest") bytes)"
  else
    rm -f "$tmp"
    echo "FAILED  $file  (status=$status type=$ctype) $url" >&2
    exit 1
  fi
  sleep 0.3
done

count=$(ls "$DIR"/*.jpg 2>/dev/null | wc -l | tr -d ' ')
echo "ダウンロード済み：$count 枚（$DIR/）"

if [ -z "$BUCKET" ]; then
  echo "バケット名がないので、アップロードはしていません。上げるときは：./fetch_photos.sh <バケット名>"
  exit 0
fi

# Git Bash（Windows）では gcloud（bash 版）が Python を探して止まるので、gcloud.cmd があればそちらを使う
GCLOUD=gcloud
if command -v gcloud.cmd >/dev/null 2>&1; then GCLOUD=gcloud.cmd; fi
if ! command -v "$GCLOUD" >/dev/null 2>&1; then
  echo "gcloud が見つかりません。Google Cloud SDK を入れてから、もう一度実行してください。" >&2
  exit 1
fi

echo "gs://$BUCKET/demo/ にアップロードします（同じ名前は上書き）"
for f in "$DIR"/*.jpg; do
  name="$(basename "$f")"
  "$GCLOUD" storage cp "$f" "gs://$BUCKET/demo/$name" --content-type=image/jpeg --cache-control="public, max-age=86400" --quiet
done
echo "アップロード完了：$count 枚 → https://storage.googleapis.com/$BUCKET/demo/<ファイル名>"
