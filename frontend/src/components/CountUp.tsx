// 需要の数字を、最初に出たときだけ 0 から数え上げる（0.3 秒）。「12人」「¥8,000」のような先頭の数字だけを動かす。
// 「少数」のような数字でない言葉はそのまま出す。端末で「視差効果を減らす」を選んでいる人には動かさない。
import { useEffect, useState } from 'react'

function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true
}

/** target まで ms ミリ秒で数え上げた、いまの数（はじめて描いたときだけ動く） */
function useCountUp(target: number, ms = 300): number {
  const [animate] = useState(() => !prefersReducedMotion())
  const [progress, setProgress] = useState(animate ? 0 : 1)
  useEffect(() => {
    if (!animate) return
    let raf = 0
    let t0 = 0
    const step = (t: number) => {
      if (!t0) t0 = t
      const k = Math.min(1, (t - t0) / ms)
      setProgress(k)
      if (k < 1) raf = requestAnimationFrame(step)
    }
    raf = requestAnimationFrame(step)
    return () => cancelAnimationFrame(raf)
  }, [animate, ms])
  const eased = 1 - Math.pow(1 - progress, 3) // はじめ速く、終わりはゆっくり
  return Math.round(target * eased)
}

function Num({ n, before, after }: { n: number; before: string; after: string }) {
  const v = useCountUp(n)
  return (
    <>
      {before}
      {v.toLocaleString('ja-JP')}
      {after}
    </>
  )
}

/** 「12人」→ 0人, 1人, … 12人。数字がなければそのまま */
export function CountUp({ value }: { value: string }) {
  const m = /^([^\d]*)([\d,]+)(.*)$/.exec(value)
  if (!m) return <>{value}</>
  const n = Number(m[2].replace(/,/g, ''))
  if (!Number.isFinite(n)) return <>{value}</>
  return <Num n={n} before={m[1]} after={m[3]} />
}
