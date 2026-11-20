#!/usr/bin/env bash
# デモ用の「動画で探す」の動画を、デモの写真（photos/）から作る。バケット名を渡したときだけ、Cloud Storage にも上げる。
#
#   ./make_videos.sh                  … 作るだけ（videos/ フォルダに保存。Git には載らない）
#   ./make_videos.sh <バケット名>      … 作って、gs://<バケット名>/demo/ にアップロード
#
# 先に ./fetch_photos.sh で photos/ に写真をそろえておく。
# 縦 720×1280・約 6〜9 秒・音なしの MP4（H.264）。写真をゆっくり寄せて、2〜3 枚あればつないで見せる。
# 縦の画面に収まらない部分は、同じ写真をぼかして敷く（服が切れない）。
# ffmpeg が無ければ Docker の ffmpeg（jrottenberg/ffmpeg:6.1-alpine）を使う。何度実行しても同じ結果になる。
#
# 本物の出品の動画（しゃべりながら撮る）の代わりの、見た目を確かめるための動画です。発表では「デモ用のデータ」と言う。
set -euo pipefail

cd "$(dirname "$0")"
BUCKET="${1:-}"
mkdir -p videos

# 動画の名前と、使う写真（左から順につなぐ）。demo_seed.sql の「5. デモの動画」と同じ並び
LIST='
v-jacket-leather jacket-leather-1 jacket-leather-2 jacket-leather-3
v-down-white down-white-1
v-coat-fur coat-fur-1
v-hoodie-print hoodie-print-1
v-knit-brown knit-brown-1 knit-brown-2
v-denim-1 denim-1-1 denim-1-2
v-sneaker-af1 sneaker-af1-1
v-boots-chelsea boots-chelsea-1
'

if command -v ffmpeg >/dev/null 2>&1; then
  run_ffmpeg() { ffmpeg "$@"; }
  ROOT="."
else
  # Git Bash で /work が Windows のパスに書きかえられないようにする
  run_ffmpeg() { MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W 2>/dev/null || pwd):/work" -w /work jrottenberg/ffmpeg:6.1-alpine "$@"; }
  ROOT="/work"
fi

echo "$LIST" | while read -r name photos; do
  [ -z "$name" ] && continue
  set -- $photos
  n=$#
  # 1 枚なら 6 秒、2 枚なら 3.5 秒ずつ、3 枚なら 3 秒ずつ
  case $n in 1) sec=6 ;; 2) sec=3.5 ;; *) sec=3 ;; esac
  frames=$(awk "BEGIN{print int($sec*30)}")
  inputs=(); filters=""; joins=""
  i=0
  for p in "$@"; do
    [ -s "photos/$p.jpg" ] || { echo "photos/$p.jpg がありません。先に ./fetch_photos.sh を実行してください" >&2; exit 1; }
    inputs+=(-i "$ROOT/photos/$p.jpg")
    # 背景：画面いっぱいに広げてぼかす／前景：横幅に合わせる → 重ねて、ゆっくり寄せる（1.00 → 約 1.10 倍）
    filters+="[$i:v]split[b$i][f$i];"
    filters+="[b$i]scale=1440:2560:force_original_aspect_ratio=increase,crop=1440:2560,boxblur=40:2,eq=brightness=-0.08[bb$i];"
    filters+="[f$i]scale=1440:2560:force_original_aspect_ratio=decrease[ff$i];"
    filters+="[bb$i][ff$i]overlay=(W-w)/2:(H-h)/2,zoompan=z='min(zoom+0.0006,1.10)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=$frames:s=720x1280:fps=30,setsar=1[v$i];"
    joins+="[v$i]"
    i=$((i+1))
  done
  filters+="${joins}concat=n=$n:v=1:a=0,format=yuv420p[out]"
  run_ffmpeg -nostdin -y -loglevel error "${inputs[@]}" -filter_complex "$filters" -map "[out]" \
    -c:v libx264 -profile:v high -preset medium -crf 26 -movflags +faststart -an "$ROOT/videos/$name.mp4"
  echo "ok      $name.mp4 ($(wc -c < "videos/$name.mp4") bytes)"
done

count=$(ls videos/*.mp4 2>/dev/null | wc -l | tr -d ' ')
echo "作った動画：$count 本（videos/）"

if [ -z "$BUCKET" ]; then
  echo "バケット名がないので、アップロードはしていません。上げるときは：./make_videos.sh <バケット名>"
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
for f in videos/*.mp4; do
  name="$(basename "$f")"
  "$GCLOUD" storage cp "$f" "gs://$BUCKET/demo/$name" --content-type=video/mp4 --cache-control="public, max-age=86400" --quiet
done
echo "アップロード完了：$count 本 → https://storage.googleapis.com/$BUCKET/demo/<ファイル名>"
