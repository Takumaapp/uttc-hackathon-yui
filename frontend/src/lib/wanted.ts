// 「探してます」投稿（api-design.md 4.14）の小さな道具：API を呼ぶ・出品フォームへの行き先・「○日前」。
// 投稿はだれでも読めるが、書いた人の名前・ID は API が返さない（自分の投稿かどうか mine だけ）。
import { api } from './api'
import { sellPathFor } from './demand'
import type { CodeName, GenderTarget, Page } from './types'

export const WANTED_NOTE_MAX = 100

export type WantedPost = {
  id: string
  /** 「ブラック・ネイビー／ジャケット／170cm前後／メンズ」 */
  label: string
  category: CodeName
  colors: CodeName[]
  /** null は「どちらでも」 */
  genderTarget: GenderTarget | null
  heightCm: number | null
  sizeLabel: string | null
  budgetMax: number | null
  note: string
  status: 'open' | 'closed' | 'expired'
  createdAt: string
  expiresAt: string
  /** 同じ条件を探している人（3 人未満は「少数」、0 人なら null） */
  seekersLabel: string | null
  seekersCount: number | null
  mine: boolean
}

export type WantedInput = {
  categoryCode: string
  colorCodes: string[]
  genderTarget?: GenderTarget
  heightCm?: number
  sizeLabel?: string
  budgetMax?: number
  note: string
}

export function fetchWanted(category: string | null, cursor: string | null): Promise<Page<WantedPost>> {
  const q = new URLSearchParams({ limit: '20' })
  if (category) q.set('category', category)
  if (cursor) q.set('cursor', cursor)
  return api<Page<WantedPost>>('GET', `/wanted-posts?${q}`)
}

export function fetchMyWanted(cursor: string | null): Promise<Page<WantedPost>> {
  const q = new URLSearchParams({ limit: '20' })
  if (cursor) q.set('cursor', cursor)
  return api<Page<WantedPost>>('GET', `/users/me/wanted-posts?${q}`)
}

export function postWanted(input: WantedInput): Promise<{ post: WantedPost; notifiedLabel: string | null }> {
  return api('POST', '/wanted-posts', input)
}

export function closeWanted(id: string): Promise<{ post: WantedPost }> {
  return api('POST', `/wanted-posts/${id}/close`)
}

/** 「持っている → 出品する」の行き先。投稿の条件（カテゴリ・最初の色・対象・身長）を出品フォームに入れる */
export function wantedSellPath(p: WantedPost): string {
  const q = new URLSearchParams({ category: p.category.code })
  if (p.colors.length > 0) q.set('color', p.colors[0].code)
  if (p.genderTarget) q.set('gender', p.genderTarget)
  if (p.heightCm != null) q.set('height', String(Math.floor((p.heightCm + 2) / 5) * 5))
  return sellPathFor(q, p.label)
}

/** 「今日」「3日前」 */
export function daysAgo(iso: string, now = Date.now()): string {
  const d = Math.floor((now - new Date(iso).getTime()) / 86_400_000)
  return d <= 0 ? '今日' : `${d}日前`
}

/** 「あと12日」（期限まで） */
export function daysLeft(iso: string, now = Date.now()): string {
  const d = Math.ceil((new Date(iso).getTime() - now) / 86_400_000)
  return d <= 1 ? 'あと1日' : `あと${d}日`
}

/** 検索の条件（さがすの URL のクエリ）から投稿フォームの初めの値を作るための URL（/wanted/new?…） */
export function wantedNewPath(q: URLSearchParams): string {
  const keep = new URLSearchParams()
  for (const k of ['category', 'color', 'gender', 'height', 'size', 'priceMax']) {
    const v = q.get(k)
    if (v) keep.set(k, v)
  }
  const s = keep.toString()
  return `/wanted/new${s ? `?${s}` : ''}`
}
