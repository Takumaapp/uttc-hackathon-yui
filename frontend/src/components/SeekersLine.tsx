// 出品フォームの「この条件を探している人 ○人／予算の中心 ¥○」（GET /api/demand/seekers）。
// カテゴリ・色・どちら向け・合う身長を変えるたびに、少し待って（0.4 秒）から数え直す。
// 3 人未満は「少数」、予算の中心は 3 人以上が予算を入れていたときだけ（サーバーが決める）。自分の検索は数えない。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import type { Seekers } from '../lib/types'
import { FlameIcon } from './Icons'

type Props = {
  categoryCode: string
  colorCode: string
  gender: string
  fitMin: string
  fitMax: string
  /** 予算の中心がわかったとき（なければ null）。価格の入力欄の目安に使う */
  onBudget?: (center: number | null) => void
}

const DEBOUNCE_MS = 400

function validHeight(s: string): number | null {
  const n = Number(s)
  return s.trim() !== '' && Number.isInteger(n) && n >= 100 && n <= 230 ? n : null
}

export function SeekersLine({ categoryCode, colorCode, gender, fitMin, fitMax, onBudget }: Props) {
  const [res, setRes] = useState<{ key: string; data: Seekers | null } | null>(null)

  const q = new URLSearchParams()
  if (categoryCode) {
    q.set('category', categoryCode)
    if (colorCode) q.set('color', colorCode)
    q.set('gender', gender)
    const a = validHeight(fitMin)
    const b = validHeight(fitMax)
    if (a != null && b != null && a <= b) {
      q.set('heightMin', String(a))
      q.set('heightMax', String(b))
    }
  }
  const key = q.toString()

  useEffect(() => {
    if (!categoryCode) return
    let alive = true
    const t = window.setTimeout(() => {
      api<Seekers>('GET', `/demand/seekers?${key}`).then(
        (r) => alive && setRes({ key, data: r }),
        () => alive && setRes({ key, data: null }), // 数えられなくても出品はできるので、何も出さない
      )
    }, DEBOUNCE_MS)
    return () => {
      alive = false
      window.clearTimeout(t)
    }
  }, [key, categoryCode])

  // 条件を変えて数え直している間は、古い目安を出さない（null にもどす）
  const settled = categoryCode && res?.key === key ? (res.data?.budgetCenter ?? null) : null
  useEffect(() => {
    onBudget?.(settled)
  }, [settled, onBudget])

  if (!categoryCode) return null
  const s = res?.key === key ? res.data : undefined
  if (s === null) return null
  if (s === undefined) {
    return (
      <p className="seek-line muted-line" aria-live="polite">
        この条件を探している人を数えています…
      </p>
    )
  }
  if (!s.peopleLabel) {
    return (
      <p className="seek-line muted-line" aria-live="polite">
        この条件を探している人は、いまはいません（出品すると、これから探す人に届きます）
      </p>
    )
  }
  return (
    <p className="seek-line" aria-live="polite">
      <FlameIcon size={16} />
      <span>
        この条件を探している人 <b className="hot-n">{s.peopleLabel}</b>
        {s.budgetCenter != null && <>／予算の中心 {yen(s.budgetCenter)}</>}
      </span>
    </p>
  )
}
