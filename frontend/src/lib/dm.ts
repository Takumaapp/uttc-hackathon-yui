// DM の小さな道具（api-design.md 4.10）。
import { api } from './api'
import type { DmThread, Page } from './types'

/** その商品について、自分が当事者の DM スレッド（買い手なら 0〜1 件、出品者なら買い手の数だけ） */
export async function threadsForItem(itemId: string): Promise<DmThread[]> {
  const page = await api<Page<DmThread>>('GET', `/users/me/dm-threads?itemId=${encodeURIComponent(itemId)}&limit=50`)
  return page.items
}

/** チャットの時刻の表示。今日なら「14:05」、それ以外は「10/28 14:05」 */
export function chatTime(iso: string): string {
  const d = new Date(iso)
  const hm = d.toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' })
  const today = new Date()
  if (d.toDateString() === today.toDateString()) return hm
  return `${d.getMonth() + 1}/${d.getDate()} ${hm}`
}
