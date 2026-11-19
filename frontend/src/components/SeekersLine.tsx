// 出品フォームの「この条件を探している人 ○人／予算の中心 ¥○」（GET /api/demand/seekers）。
// カテゴリ・色・どちら向け・合う身長を変えるたびに、少し待って（0.4 秒）から数え直す。
// 3 人未満は「少数」、予算の中心は 3 人以上が予算を入れていたときだけ（サーバーが決める）。自分の検索は数えない。
// この条件が 0 人・少数のときは、条件をゆるめて（身長 → 対象 → 色の順に外して）3 人以上いる一番近い条件の人数を、もう 1 行で見せる
// （AI が選んだ対象が違うだけで「いません」に見えるのを防ぐ。条件は lib/demandCheck.ts の CheckCondition・insightQuery で作る）。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { insightQuery, type CheckCondition } from '../lib/demandCheck'
import { genderTargetLabels, yen } from '../lib/labels'
import { useMasters } from '../lib/masters'
import type { GenderTarget, Seekers } from '../lib/types'
import { condPhrase } from '../lib/cond'
import { FlameIcon } from './Icons'

type Props = {
  categoryCode: string
  colorCode: string
  gender: string
  fitMin: string
  fitMax: string
  /** 予算の中心がわかったとき（なければ null）。価格の入力欄の目安に使う */
  onBudget?: (center: number | null) => void
  /** hero：AI の下書きのすぐ下に出す大きなカード（3 人以上のときだけ。押すと価格の欄へ）。ゆるめた条件は探さない */
  variant?: 'line' | 'hero'
}

const DEBOUNCE_MS = 400

function validHeight(s: string): number | null {
  const n = Number(s)
  return s.trim() !== '' && Number.isInteger(n) && n >= 100 && n <= 230 ? n : null
}

/** ゆるめた条件で見つかった、3 人以上の人数（label は「ジャケット／ブラック」。画面では「全体では」を足す） */
type Broader = { people: number; label: string }

export function SeekersLine({ categoryCode, colorCode, gender, fitMin, fitMax, onBudget, variant = 'line' }: Props) {
  const [res, setRes] = useState<{ key: string; data: Seekers | null } | null>(null)
  const [broad, setBroad] = useState<{ key: string; found: Broader | null } | null>(null)
  const { masters } = useMasters()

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

  // 人数が 3 人未満（0 人・少数）のとき：条件をゆるめて、3 人以上いる一番近い条件を探す（多くても 3 回）
  const s = res?.key === key ? res.data : undefined
  const sparse = variant === 'line' && categoryCode !== '' && s != null && (s.peopleCount == null || s.peopleCount < 3)
  useEffect(() => {
    if (!sparse) return
    let alive = true
    const a = validHeight(fitMin)
    const b = validHeight(fitMax)
    const base: CheckCondition = {
      category: categoryCode,
      color: colorCode,
      gender: gender as GenderTarget,
      height: a != null && b != null && a <= b ? Math.round((a + b) / 2) : null,
    }
    const catName = (code: string) => {
      for (const c of masters?.categories ?? []) {
        if (c.code === code) return c.nameJa
        const k = c.children?.find((x) => x.code === code)
        if (k) return k.nameJa
      }
      return ''
    }
    const colName = masters?.colors.find((c) => c.code === colorCode)?.nameJa ?? ''
    const name = (withColor: boolean, g: GenderTarget | null) =>
      condPhrase([withColor ? colName : '', catName(categoryCode), g && g !== 'unisex' ? genderTargetLabels[g] : ''].filter(Boolean).join('／'))
    // 身長を外す → 対象も外す（メンズ・レディースの全体）→ 色も外す。いまの条件と同じになるものは試さない
    const steps: { cond: CheckCondition; label: string; same: boolean }[] = [
      { cond: { ...base, height: null }, label: name(true, base.gender), same: base.height == null },
      { cond: { ...base, gender: 'unisex', height: null }, label: name(true, null), same: base.gender === 'unisex' && base.height == null },
      { cond: { ...base, gender: 'unisex', color: '', height: null }, label: name(false, null), same: colorCode === '' && base.gender === 'unisex' && base.height == null },
    ]
    void (async () => {
      let found: Broader | null = null
      for (const st of steps) {
        const q = st.same ? null : insightQuery(st.cond)
        if (!q) continue
        try {
          const r = await api<Seekers>('GET', `/demand/seekers?${q}`)
          if (r.peopleCount != null && r.peopleCount >= 3) {
            found = { people: r.peopleCount, label: st.label }
            break
          }
        } catch {
          break // 数えられなければ、何も足さない
        }
      }
      if (alive) setBroad({ key, found })
    })()
    return () => {
      alive = false
    }
  }, [sparse, key, categoryCode, colorCode, gender, fitMin, fitMax, masters])
  const broader = sparse && broad?.key === key ? broad.found : null

  if (!categoryCode) return null
  if (s === null) return null
  if (variant === 'hero') {
    if (s === undefined || s.peopleCount == null || s.peopleCount < 3) return null
    return (
      <a
        href="#price"
        className="seek-hero"
        onClick={(e) => {
          e.preventDefault()
          const el = document.getElementById('price')
          el?.scrollIntoView({ behavior: 'smooth', block: 'center' })
          el?.focus({ preventScroll: true })
        }}
      >
        <span className="seek-hero-k">
          <FlameIcon size={16} />
          この服を探している人
        </span>
        <span className="seek-hero-row">
          <b className="seek-hero-n">
            {s.peopleCount}
            <small>人</small>
          </b>
          {s.budgetCenter != null && (
            <span className="seek-hero-b">
              予算の中心
              <b>{yen(s.budgetCenter)}</b>
            </span>
          )}
        </span>
        <span className="seek-hero-go">価格を決める ↓</span>
      </a>
    )
  }
  if (s === undefined) {
    return (
      <p className="seek-line muted-line" aria-live="polite">
        この条件を探している人を数えています…
      </p>
    )
  }
  if (!s.peopleLabel) {
    return (
      <>
        <p className="seek-line muted-line" aria-live="polite">
          この条件を探している人は、いまはいません（出品すると、これから探す人に届きます）
        </p>
        {broader && <BroaderLine b={broader} />}
      </>
    )
  }
  return (
    <>
      <p className="seek-line" aria-live="polite">
        <FlameIcon size={16} />
        <span>
          この条件を探している人 <b className="hot-n">{s.peopleLabel}</b>
          {s.budgetCenter != null && <>／予算の中心 {yen(s.budgetCenter)}</>}
        </span>
      </p>
      {broader && <BroaderLine b={broader} />}
    </>
  )
}

/** 「ジャケット／ブラック 全体では 19人が探しています」（この条件が 0 人・少数のときだけ、すぐ下に出す） */
function BroaderLine({ b }: { b: Broader }) {
  return (
    <p className="seek-line" aria-live="polite">
      <FlameIcon size={16} />
      <span>
        {b.label} 全体では <b className="hot-n">{b.people}人</b>が探しています
      </span>
    </p>
  )
}
