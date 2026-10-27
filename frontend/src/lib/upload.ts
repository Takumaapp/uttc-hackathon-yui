// 写真のアップロード（docs/api-design.md 4.3）。
// ① 画面で写真を小さくする（長い辺 1600px の JPEG）→ ② POST /media/upload-urls → ③ 返ってきた URL に PUT
// → ④ POST /media/{id}/complete。③ はファイル本体を Go を通さず直接送る（本番は Cloud Storage）。
import { api, ApiError } from './api'

const MAX_EDGE = 1600
const JPEG_QUALITY = 0.85

type UploadTarget = {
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
      else reject(new ApiError(xhr.status, 'UPLOAD_FAILED', `写真を送れませんでした（${xhr.status}）`))
    }
    xhr.onerror = () => reject(new ApiError(0, 'NETWORK_ERROR', '写真を送れませんでした。通信状態を確かめてください。'))
    xhr.send(blob)
  })
}

/** 「送り終わった」をサーバーに知らせる。サーバーがファイルを確かめて uploaded にする */
export async function completeUpload(mediaId: string): Promise<string> {
  const { media } = await api<{ media: { id: string; url: string } }>('POST', `/media/${mediaId}/complete`)
  return media.url
}
