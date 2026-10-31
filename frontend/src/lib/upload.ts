// 写真・動画のアップロード（docs/api-design.md 4.3）。
// ① 画面で写真を小さくする（長い辺 1600px の JPEG）→ ② POST /media/upload-urls → ③ 返ってきた URL に PUT
// → ④ POST /media/{id}/complete。③ はファイル本体を Go を通さず直接送る（本番は Cloud Storage）。
import { api, ApiError } from './api'

const MAX_EDGE = 1600
const JPEG_QUALITY = 0.85

export type UploadTarget = {
  mediaId: string
  method: 'PUT'
  uploadUrl: string
  headers: Record<string, string>
  expiresAt: string
}

/**
 * 写真を長い辺 1600px までの JPEG にする（通信量を減らし、10MB の上限にもかかりにくくするため）。
 * もともと小さければ大きくはしない。読み込めない形式（HEIC など）のときは元のファイルをそのまま返す。
 */
export async function downscalePhoto(file: File): Promise<Blob> {
  let bitmap: ImageBitmap
  try {
    // 写真の向き（スマホの縦横の情報）を反映して読み込む
    bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch {
    return file
  }
  const scale = Math.min(1, MAX_EDGE / Math.max(bitmap.width, bitmap.height))
  const w = Math.round(bitmap.width * scale)
  const h = Math.round(bitmap.height * scale)
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    bitmap.close()
    return file
  }
  ctx.drawImage(bitmap, 0, 0, w, h)
  bitmap.close()
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', JPEG_QUALITY))
  return blob ?? file
}

/** 写真の URL をまとめて発行してもらう（1 回 10 枚まで） */
export async function requestPhotoUploads(blobs: Blob[]): Promise<UploadTarget[]> {
  const { uploads } = await api<{ uploads: UploadTarget[] }>('POST', '/media/upload-urls', {
    files: blobs.map((b) => ({ mediaType: 'photo', contentType: b.type || 'image/jpeg', sizeBytes: b.size })),
  })
  return uploads
}

/** 発行された URL にファイルを送る。onProgress には 0〜1 の進み具合が届く */
export function putFile(target: UploadTarget, blob: Blob, onProgress: (ratio: number) => void): Promise<void> {
  // fetch では送信の進み具合がわからないので、XMLHttpRequest を使う
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(target.method, target.uploadUrl)
    for (const [k, v] of Object.entries(target.headers)) xhr.setRequestHeader(k, v)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded / e.total)
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve()
      else reject(new ApiError(xhr.status, 'UPLOAD_FAILED', `ファイルを送れませんでした（${xhr.status}）`))
    }
    xhr.onerror = () => reject(new ApiError(0, 'NETWORK_ERROR', 'ファイルを送れませんでした。通信状態を確かめてください。'))
    xhr.send(blob)
  })
}

/** 「送り終わった」をサーバーに知らせる。サーバーがファイルを確かめて uploaded にする */
export async function completeUpload(mediaId: string): Promise<string> {
  const { media } = await api<{ media: { id: string; url: string } }>('POST', `/media/${mediaId}/complete`)
  return media.url
}

// ---- 動画（しゃべるだけ出品） ----

export const MAX_VIDEO_BYTES = 100 * 1024 * 1024 // 100MB（サーバーの上限と同じ）
export const MAX_VIDEO_SECONDS = 180
export const VIDEO_TYPES = ['video/mp4', 'video/quicktime', 'video/webm']

/** 動画の長さ（秒）と、表紙にする 1 コマ（JPEG）。表紙を作れなかったときは cover が null */
export type VideoInfo = { durationSec: number; cover: Blob | null }

/**
 * 動画を画面の中だけで読み込み、長さを調べて、1 秒あたりの 1 コマを表紙の写真（JPEG）にする。
 * 出品には写真が 1 枚以上いるので、この表紙を 1 枚目の写真として送る（一覧のカードもこの写真を使う）。
 * ブラウザが読めない形式（パソコンの Chrome での一部の .mov など）だと表紙は作れない（null。写真を足してもらう）。
 */
export async function readVideoInfo(file: File): Promise<VideoInfo> {
  const url = URL.createObjectURL(file)
  const video = document.createElement('video')
  video.muted = true
  video.playsInline = true
  video.preload = 'auto'
  video.src = url
  try {
    await waitFor(video, 'loadedmetadata', 10_000)
    let duration = video.duration
    if (!Number.isFinite(duration)) {
      // 録画した webm は長さが入っていないことがあるので、いちばん後ろに飛んで長さを出してもらう
      video.currentTime = 1e9
      await waitFor(video, 'seeked', 5_000).catch(() => {})
      duration = video.duration
    }
    if (!Number.isFinite(duration) || duration <= 0) throw new Error('動画の長さを読み取れませんでした。')
    let cover: Blob | null = null
    try {
      video.currentTime = Math.min(1, duration / 2)
      await waitFor(video, 'seeked', 5_000)
      cover = await frameToJpeg(video)
    } catch {
      cover = null
    }
    return { durationSec: Math.max(1, Math.round(duration)), cover }
  } finally {
    video.removeAttribute('src')
    video.load()
    URL.revokeObjectURL(url)
  }
}

function waitFor(el: HTMLVideoElement, event: string, ms: number): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      cleanup()
      reject(new Error('動画を読み込めませんでした。'))
    }, ms)
    const ok = () => {
      cleanup()
      resolve()
    }
    const ng = () => {
      cleanup()
      reject(new Error('この動画は読み込めませんでした。'))
    }
    const cleanup = () => {
      clearTimeout(timer)
      el.removeEventListener(event, ok)
      el.removeEventListener('error', ng)
    }
    el.addEventListener(event, ok)
    el.addEventListener('error', ng)
  })
}

/** いま映っている 1 コマを、長い辺 1600px までの JPEG にする */
async function frameToJpeg(video: HTMLVideoElement): Promise<Blob | null> {
  const w0 = video.videoWidth
  const h0 = video.videoHeight
  if (!w0 || !h0) return null
  const scale = Math.min(1, MAX_EDGE / Math.max(w0, h0))
  const canvas = document.createElement('canvas')
  canvas.width = Math.round(w0 * scale)
  canvas.height = Math.round(h0 * scale)
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.drawImage(video, 0, 0, canvas.width, canvas.height)
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', JPEG_QUALITY))
}

/** 表紙の写真（あれば）と動画の URL を 1 回で発行してもらう。返る順は [表紙, 動画] か [動画] */
export async function requestVideoUploads(video: File, durationSec: number, cover: Blob | null): Promise<UploadTarget[]> {
  const files: { mediaType: 'photo' | 'video'; contentType: string; sizeBytes: number; durationSec?: number }[] = []
  if (cover) files.push({ mediaType: 'photo', contentType: cover.type || 'image/jpeg', sizeBytes: cover.size })
  files.push({ mediaType: 'video', contentType: videoContentType(video) ?? video.type, sizeBytes: video.size, durationSec })
  const { uploads } = await api<{ uploads: UploadTarget[] }>('POST', '/media/upload-urls', { files })
  return uploads
}

/** 動画の種類（Content-Type）。ブラウザが空にすることがあるので、そのときは拡張子から決める。使えない形式なら null */
export function videoContentType(file: File): string | null {
  if (VIDEO_TYPES.includes(file.type)) return file.type
  if (file.type) return null
  const ext = file.name.split('.').pop()?.toLowerCase()
  return ext === 'mp4' || ext === 'm4v' ? 'video/mp4' : ext === 'mov' ? 'video/quicktime' : ext === 'webm' ? 'video/webm' : null
}
