// 需要の数字を数え上げる（0.3 秒）。「12人」「¥8,000」のような先頭の数字だけを動かす。
// 「少数」のような数字でない言葉はそのまま出す。端末で「視差効果を減らす」を選んでいる人には動かさない。
// はじめて描いたとき（mount が true のとき）は 0 から、あとで値が変わったとき（ライブ更新）は前の数から新しい数へ。
import { useEffect, useRef, useState } from 'react'

/** 大きな数字（需要チェックの結果・需要インデックス・商品詳細の人数）を数え上げる長さ。「お」と目で追える長さ */
export const HERO_COUNT_MS = 900

function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true
}

/** target まで ms ミリ秒で数え上げた、いまの数 */
function useCountUp(target: number, mount: boolean, ms = 300): number {
  const [animate] = useState(() => !prefersReducedMotion())
  const [shown, setShown] = useState(animate && mount ? 0 : target)
  const current = useRef(shown)
  useEffect(() => {
    if (!animate) return
    const from = current.current
    if (from === target) return
    let raf = 0
    let t0 = 0
    const step = (t: number) => {
      if (!t0) t0 = t
      const k = Math.min(1, (t - t0) / ms)
      const eased = 1 - Math.pow(1 - k, 3) // はじめ速く、終わりはゆっくり
      current.current = Math.round(from + (target - from) * eased)
      setShown(current.current)
      if (k < 1) raf = requestAnimationFrame(step)
    }
    raf = requestAnimationFrame(step)
    return () => cancelAnimationFrame(raf)
  }, [animate, target, ms])
  return animate ? shown : target
}

function Num({ n, before, after, mount, ms }: { n: number; before: string; after: string; mount: boolean; ms?: number }) {
  const v = useCountUp(n, mount, ms)
  return (
    <>
      {before}
      {v.toLocaleString('ja-JP')}
      {after}
    </>
  )
}

/** 「12人」→ 0人, 1人, … 12人。数字がなければそのまま。mount=false なら、はじめは動かさず、値が変わったときだけ動かす。
 *  ms は数え上げる長さ（ふだん 0.3 秒。デモで見せる大きな数字は HERO_COUNT_MS で長めに） */
export function CountUp({ value, mount = true, ms }: { value: string; mount?: boolean; ms?: number }) {
  const m = /^([^\d]*)([\d,]+)(.*)$/.exec(value)
  if (!m) return <>{value}</>
  const n = Number(m[2].replace(/,/g, ''))
  if (!Number.isFinite(n)) return <>{value}</>
  return <Num n={n} before={m[1]} after={m[3]} mount={mount} ms={ms} />
}
