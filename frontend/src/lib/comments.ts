// 公開の「質問・コメント」の小さな道具（api-design.md 4.13）。
import { api } from './api'
import type { CommentPage, CommentPostResponse } from './types'

export const COMMENT_MAX = 300

export function fetchComments(itemId: string, limit: number, cursor: string | null): Promise<CommentPage> {
  const q = new URLSearchParams({ limit: String(limit) })
  if (cursor) q.set('cursor', cursor)
  return api<CommentPage>('GET', `/items/${itemId}/comments?${q}`)
}

export function postComment(
  itemId: string,
  body: string,
  opts: { parentId?: string; source: 'detail' | 'feed' },
): Promise<CommentPostResponse> {
  return api<CommentPostResponse>('POST', `/items/${itemId}/comments`, { body, parentId: opts.parentId, source: opts.source })
}

export function deleteComment(id: string): Promise<void> {
  return api<void>('DELETE', `/comments/${id}`)
}

export function reportComment(id: string): Promise<void> {
  return api<void>('POST', `/comments/${id}/report`)
}

/** 値下げのお願いの DM を開く URL（入力欄に下書きを入れておく。送るのは本人） */
export function discountDmPath(itemId: string, threadId?: string): string {
  const text = '値下げのご相談です。いくらまでならお値下げいただけますか？'
  const base = threadId ? `/dm/${threadId}` : `/items/${itemId}/dm`
  return `${base}?text=${encodeURIComponent(text)}`
}

/** 「3分前」「2時間前」「10/28」のような短い時刻 */
export function agoLabel(iso: string): string {
  const d = new Date(iso)
  const sec = Math.max(0, (Date.now() - d.getTime()) / 1000)
  if (sec < 60) return 'たった今'
  if (sec < 3600) return `${Math.floor(sec / 60)}分前`
  if (sec < 86400) return `${Math.floor(sec / 3600)}時間前`
  if (sec < 86400 * 7) return `${Math.floor(sec / 86400)}日前`
  return `${d.getMonth() + 1}/${d.getDate()}`
}
