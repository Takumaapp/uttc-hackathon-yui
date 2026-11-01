// いいね・保存（api-design.md 4.5）。押したらすぐ画面を変え（楽観的な更新）、失敗したら元に戻す。
// いいねは出品者に数が見える。保存は自分だけに見える（数も出さない）。
import { useState } from 'react'
import { api, ApiError } from './api'
import { showToast } from './toast'
import type { LikeResponse, ReactionSource } from './types'

type Reactable = { id: string; likeCount: number; likedByMe?: boolean; savedByMe?: boolean }

function errorMessage(err: unknown, what: 'いいね' | '保存'): string {
  if (err instanceof ApiError && (err.code === 'CANNOT_LIKE_OWN_ITEM' || err.code === 'CANNOT_SAVE_OWN_ITEM')) {
    return `自分の商品は${what}できません。`
  }
  if (err instanceof ApiError && err.status === 404) return 'この商品は見つかりませんでした。'
  return `${what}できませんでした。もう一度お試しください。`
}

/** 1 つの商品のいいね・保存の状態と、切り替える関数 */
export function useReactions(item: Reactable, source: ReactionSource) {
  const [liked, setLiked] = useState(item.likedByMe ?? false)
  const [likeCount, setLikeCount] = useState(item.likeCount)
  const [saved, setSaved] = useState(item.savedByMe ?? false)
  const [busy, setBusy] = useState<{ like: boolean; save: boolean }>({ like: false, save: false })

  async function toggleLike() {
    if (busy.like) return
    const next = !liked
    const before = { liked, likeCount }
    setLiked(next)
    setLikeCount((n) => Math.max(0, n + (next ? 1 : -1)))
    setBusy((b) => ({ ...b, like: true }))
    try {
      const r = await api<LikeResponse>(next ? 'PUT' : 'DELETE', `/items/${item.id}/like`, next ? { source } : undefined)
      setLiked(r.liked)
      setLikeCount(r.likeCount)
      // サーバーが需要（探している人）として数えたときだけ伝える（「需要に含めない」の人・フィードの偶然のいいねは数えない）
      if (r.liked && r.countedAsDemand) showToast('いいねしました（需要として数えます）')
    } catch (err) {
      setLiked(before.liked)
      setLikeCount(before.likeCount)
      showToast(errorMessage(err, 'いいね'))
    } finally {
      setBusy((b) => ({ ...b, like: false }))
    }
  }

  async function toggleSave() {
    if (busy.save) return
    const next = !saved
    setSaved(next)
    setBusy((b) => ({ ...b, save: true }))
    try {
      const r = await api<{ saved: boolean }>(next ? 'PUT' : 'DELETE', `/items/${item.id}/save`, next ? { source } : undefined)
      setSaved(r.saved)
      if (r.saved) showToast('保存しました（保存は自分だけに見えます）')
    } catch (err) {
      setSaved(!next)
      showToast(errorMessage(err, '保存'))
    } finally {
      setBusy((b) => ({ ...b, save: false }))
    }
  }

  return { liked, likeCount, saved, toggleLike, toggleSave }
}
