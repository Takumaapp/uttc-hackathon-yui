// Go の API を呼ぶための小さな道具。
// ログイン中なら毎回 "Authorization: Bearer <ID トークン>" を付ける（docs/api-design.md 1 章）。
import { auth } from './firebase'

const baseUrl = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '')

// API の共通のエラーの形：{ "error": { "code": "...", "message": "...", "fields": {...} } }
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>

  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

/**
 * API を呼んで JSON を返す。失敗したら ApiError を投げる。
 * path は "/api" のあとの部分（例："/users/me"）。
 * signal を渡すと、あとから abort() で通信をやめられる（入力のたびに出す検索候補で、古い通信を捨てるのに使う）。
 */
export async function api<T>(method: Method, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {}
  const user = auth.currentUser
  if (user) {
    // getIdToken は期限（1 時間）が近ければ自動で新しいトークンに取り替えてくれる
    headers.Authorization = `Bearer ${await user.getIdToken()}`
  }
  // FormData（音声などのファイル）はそのまま送る（Content-Type はブラウザが境界つきで付ける）
  const isForm = typeof FormData !== 'undefined' && body instanceof FormData
  if (body !== undefined && !isForm) {
    headers['Content-Type'] = 'application/json'
  }

  let res: Response
  try {
    res = await fetch(`${baseUrl}/api${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : isForm ? (body as FormData) : JSON.stringify(body),
      signal,
    })
  } catch {
    throw new ApiError(0, 'NETWORK_ERROR', 'サーバーにつながりませんでした。通信状態を確かめて、もう一度お試しください。')
  }

  if (res.status === 204) {
    return undefined as T
  }

  const data: unknown = await res.json().catch(() => null)
  if (!res.ok) {
    const err = (data as { error?: { code?: string; message?: string; fields?: Record<string, string> } } | null)
      ?.error
    throw new ApiError(
      res.status,
      err?.code ?? 'UNKNOWN',
      err?.message ?? `サーバーでエラーが起きました（${res.status}）`,
      err?.fields ?? {},
    )
  }
  return data as T
}
