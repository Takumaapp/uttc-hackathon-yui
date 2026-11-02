// 「新品の参考価格」（出品フォームの中。POST /ai/reference-price。docs/requirements.md「新品参考価格」）。
// タイトル・ブランド・カテゴリがそろうと（入力が止まって少したつと）自動で、または「新品の参考価格を調べる」ボタンで、
// AI が Google 検索で調べた日本の新品の一般的な価格を、値付けの目安として先に見せる。
// 出品のときは価格そのものではなく、調べたときの jobId だけを送る（サーバーが記録から読む）。
// 調べられなかった・失敗したときも、参考価格なしで出品できる。入力を変えたら前の結果は捨てる（食い違う価格を保存しないため）。
import { useEffect, useRef, useState } from 'react'
import { ApiError } from '../lib/api'
import { referenceSourceLabel, requestReferencePrice } from '../lib/referencePrice'
import { yen } from '../lib/labels'
import type { ReferencePriceResponse } from '../lib/types'

/** 入力が止まってから自動で調べるまでの時間（1 人 1 時間 20 回の上限を使い切らないため、少し長め） */
const AUTO_DELAY_MS = 1500

type State =
  | { status: 'idle' }
  | { status: 'running' }
  | { status: 'error'; message: string }
  | { status: 'done'; result: ReferencePriceResponse }

type Props = {
  brand: string
  title: string
  categoryCode: string
  /** 保存に使うジョブ ID（価格が見つかったときだけ。結果を捨てたら null） */
  onJobChange: (jobId: string | null) => void
}

export function ReferencePricePanel({ brand, title, categoryCode, onJobChange }: Props) {
  const [state, setState] = useState<State>({ status: 'idle' })
  const key = `${brand.trim()}\u0000${title.trim()}\u0000${categoryCode}`
  const doneKey = useRef<string | null>(null) // いま見せている結果を調べたときの入力
  const requestSeq = useRef(0)
  const timer = useRef<number | null>(null) // 自動で調べる予約（ボタンを押したら取り消す）
  const canRun = (brand.trim() !== '' || title.trim() !== '') && state.status !== 'running'
  const ready = brand.trim() !== '' && title.trim() !== '' && categoryCode !== ''

  async function run(forKey: string) {
    if (timer.current != null) window.clearTimeout(timer.current)
    timer.current = null
    const seq = ++requestSeq.current
    setState({ status: 'running' })
    onJobChange(null)
    try {
      const result = await requestReferencePrice({
        brand: brand.trim() || undefined,
        title: title.trim() || undefined,
        categoryCode: categoryCode || undefined,
      })
      if (seq !== requestSeq.current) return // 入力が変わって、もっと新しい調べが始まった
      doneKey.current = forKey
      setState({ status: 'done', result })
      onJobChange(result.referencePrice != null ? result.jobId : null)
    } catch (err) {
      if (seq !== requestSeq.current) return
      doneKey.current = forKey // 同じ入力では自動で何度も呼ばない（ボタンでやり直せる）
      let message = '新品の参考価格を調べられませんでした。参考価格なしでも出品できます。'
      if (err instanceof ApiError && err.status === 429) message = err.message
      setState({ status: 'error', message })
    }
  }

  // 入力を変えたら前の結果は捨てる。そろっていれば、止まって少したってから自動で調べる
  useEffect(() => {
    if (doneKey.current === key) return
    requestSeq.current++ // 実行中の調べの答えも捨てる
    doneKey.current = null
    setState((s) => (s.status === 'idle' ? s : { status: 'idle' }))
    onJobChange(null)
    if (!ready) return
    const t = window.setTimeout(() => void run(key), AUTO_DELAY_MS)
    timer.current = t
    return () => window.clearTimeout(t)
    // run は key（入力）から作られるので、key だけを見ればよい
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  const result = state.status === 'done' ? state.result : null
  const source = referenceSourceLabel(result?.sourceTitle)

  return (
    <section className="card ref-panel" aria-labelledby="ref-h" aria-live="polite">
      <h3 id="ref-h" className="official-h">
        新品の参考価格
      </h3>
      {state.status === 'running' && <p className="hint">Google 検索で新品の価格を調べています（数秒かかります）</p>}
      {result?.referencePrice != null && (
        <>
          <div className="ref-row">
            <span className="ref-big">{yen(result.referencePrice)}</span>
            <span className="hint">AI調べ・目安</span>
          </div>
          {source && (
            <p className="hint">
              {result.sourceUrl ? (
                <a href={result.sourceUrl} target="_blank" rel="noopener noreferrer">
                  {source}
                </a>
              ) : (
                source
              )}
            </p>
          )}
          <p className="hint">値付けの目安にしてください。出品すると、買い手には新品参考価格として表示されます。</p>
        </>
      )}
      {result && result.referencePrice == null && (
        <p className="hint">新品の参考価格は見つかりませんでした。参考価格なしで出品できます。</p>
      )}
      {state.status === 'error' && <p className="hint" role="alert">{state.message}</p>}
      {state.status === 'idle' && !ready && (
        <p className="hint">タイトル・ブランド・カテゴリを入れると、新品の価格の目安を自動で調べます。</p>
      )}
      <button type="button" className="btn secondary block" onClick={() => void run(key)} disabled={!canRun}>
        {state.status === 'running' ? 'AIが調べています…' : result || state.status === 'error' ? '新品の参考価格をもう一度調べる' : '新品の参考価格を調べる'}
      </button>
    </section>
  )
}
