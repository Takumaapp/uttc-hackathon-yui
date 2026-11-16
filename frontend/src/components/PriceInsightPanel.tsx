// 出品フォームの「価格の目安」（GET /api/demand/price-insight。2026-11-01）。価格の欄のすぐ下に出す。
//   - 予算の届き方のグラフ ＋「¥4,000なら 8人に届きます」
//   - 3 つの作戦「早く売る／バランス／高めに粘る」（押すと価格の欄に入る）
//   - 需要の見通し（直近 14 日と次の 7 日。まっすぐな線を伸ばしただけの見通し）
//   - ライバル（いま出品中の似た商品の数と価格の中央値）
// 数字はすべてサーバー（SQL と Go）が作る。3 人未満の数は出さない（サーバーが null にして「少数」と返す）。
// 予算のデータが足りないときは、AI の相場の目安（下書きの価格）や似た商品の中央値を代わりに出す。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import type { PriceInsight } from '../lib/types'
import { FlameIcon } from './Icons'
import { OutlookChart, ReachChart } from './PriceCharts'

type Props = {
  categoryCode: string
  colorCode: string
  gender: string
  fitMin: string
  fitMax: string
  price: string
  /** AI の下書きの価格（中古相場の目安）。予算のデータが足りないときの代わり */
  aiPrice: number | null
  onPick: (price: number) => void
}

const DEBOUNCE_MS = 500

function validHeight(s: string): number | null {
  const n = Number(s)
  return s.trim() !== '' && Number.isInteger(n) && n >= 100 && n <= 230 ? n : null
}

function validPrice(s: string): number | null {
  const n = Number(s)
  return s.trim() !== '' && Number.isInteger(n) && n >= 300 && n <= 9_999_999 ? n : null
}

/** 「¥4,000なら 8人に届きます」 */
function enteredSentence(price: number, label: string): string {
  if (label === '0人') return `${yen(price)}だと、予算が届く人はまだいません`
  if (label === '少数') return `${yen(price)}なら、少数の人に届きます`
  return `${yen(price)}なら ${label}に届きます`
}

export function PriceInsightPanel({ categoryCode, colorCode, gender, fitMin, fitMax, price, aiPrice, onPick }: Props) {
  // 前の答えは、次の答えが来るまで出しておく（価格を打つたびにグラフが消えないように）
  const [res, setRes] = useState<{ key: string; data: PriceInsight | null } | null>(null)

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
    const p = validPrice(price)
    if (p != null) q.set('price', String(p))
  }
  const key = q.toString()

  useEffect(() => {
    if (!categoryCode) return
    let alive = true
    const t = window.setTimeout(() => {
      api<PriceInsight>('GET', `/demand/price-insight?${key}`).then(
        (r) => alive && setRes({ key, data: r }),
        () => alive && setRes({ key, data: null }), // 出せなくても出品はできるので、何も出さない
      )
    }, DEBOUNCE_MS)
    return () => {
      alive = false
      window.clearTimeout(t)
    }
  }, [key, categoryCode])

  if (!categoryCode) return null
  if (!res) {
    return <p className="hint" aria-live="polite">価格の目安を調べています…</p>
  }
  const s = res.data
  if (!s) return null
  const current = validPrice(price)
  const b = s.budget

  return (
    <section className="pi-panel" aria-label="価格の目安">
      <h3 className="pi-title">
        <FlameIcon size={16} />
        価格の目安（探している人の予算から）
      </h3>

      {b.available ? (
        <>
          {b.entered && current === b.entered.price && <p className="pi-lead">{enteredSentence(b.entered.price, b.entered.label)}</p>}
          <ReachChart points={b.points} entered={current != null && b.entered?.price === current ? b.entered : null} />
          <p className="pi-caption">
            横：価格　縦：予算がその価格以上の人（予算を入れていた {b.budgetPeople}人のうち）
            {b.center != null && <>。予算の中心 {yen(b.center)}</>}
          </p>

          <div className="pi-strategies" role="group" aria-label="3つの作戦（押すと価格に入ります）">
            {s.strategies.map((st) => (
              <button key={st.key} type="button" className={`pi-strategy${current === st.price ? ' on' : ''}`}
                aria-pressed={current === st.price} onClick={() => onPick(st.price)}
                title={st.note}>
                <span className="pi-s-label">{st.label}</span>
                <span className="pi-s-price">{yen(st.price)}</span>
                <span className="pi-s-reach">届く {st.reachLabel}</span>
                <span className="pi-s-ease">{st.ease}</span>
              </button>
            ))}
          </div>
          <p className="pi-caption">
            {s.rivals.count >= 5 && '似た商品が多いので、少し下げています。'}押すと価格の欄に入ります。
          </p>
          {/* 長い説明はたたんでおく（フォームが長くなりすぎていた。2026-11-16） */}
          <details className="pi-more">
            <summary>この数字の見方</summary>
            <p className="pi-caption">
              早く売る＝予算を入れた人のおよそ4人に3人に届く価格、バランス＝予算のまん中、高めに粘る＝およそ4人に1人に届く価格です。早く売るはバランスより1割以上安く、高めに粘るは1割以上高く（いちばん高い予算まで）してあります。
            </p>
          </details>
        </>
      ) : (
        <div className="pi-thin">
          <p>
            {b.reason === 'few_budgets' ? '予算を入れて探した人が少ないため' : 'この条件を探している人がまだ少ないため'}、
            予算のグラフと3つの作戦はまだ出せません（データが足りません）。
          </p>
          <div className="pi-fallback">
            {aiPrice != null && s.rivals.priceMedian == null && ( // 似た商品の相場があるときは、そちらを主にする
              <button type="button" className="chip" onClick={() => onPick(aiPrice)}>
                AIが写真から推定した目安 {yen(aiPrice)} を使う
              </button>
            )}
            {s.rivals.priceMedian != null && (
              <button type="button" className="chip" onClick={() => onPick(s.rivals.priceMedian!)}>
                似た商品の中央値 {yen(s.rivals.priceMedian)} を使う
              </button>
            )}
          </div>
        </div>
      )}

      <p className="pi-rivals">
        いま出品中の似た商品：{s.rivals.count === 0 ? 'ありません' : `${s.rivals.count}件`}
        {s.rivals.priceMedian != null && <>（価格の中央値 {yen(s.rivals.priceMedian)}）</>}
      </p>

      <h3 className="pi-title">
        <FlameIcon size={16} />
        探している人の見通し
      </h3>
      {s.outlook.available ? (
        <>
          {s.outlook.summary && <p className="pi-lead">{s.outlook.summary}</p>}
          <OutlookChart days={s.outlook.days} forecast={s.outlook.forecast} />
          <details className="pi-more">
            <summary>このグラフの見方</summary>
            <p className="pi-caption">
              棒：その日に探した人（薄い棒は1〜2人＝少数）　点線：見通し。{s.outlook.note}
            </p>
          </details>
        </>
      ) : (
        <p className="pi-thin">探している人が少ないため、見通しはまだ出せません（データが足りません）。</p>
      )}
    </section>
  )
}
