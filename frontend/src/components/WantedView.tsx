// ホットの「探してます」：受付中の投稿を新しい順に（GET /api/wanted-posts）。カテゴリで絞れる（?wcat=jacket）。
// 上に「「探してます」を投稿」。各カードの「持っている → 出品する」で、その条件を入れた出品フォームへ。
import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMasters } from '../lib/masters'
import { fetchWanted, type WantedPost } from '../lib/wanted'
import { FlameIcon } from './Icons'
import { SkeletonRows } from './Skeleton'
import { WantedCard } from './WantedCard'

/** 「探してます」カード 1 枚の高さ（px）。スケルトンをこれに合わせる（CLS 対策） */
const WANTED_CARD_H = 226

export function WantedView() {
  const [sp, setSp] = useSearchParams()
  const category = sp.get('wcat')
  const { masters } = useMasters()
  // 結果は「どのカテゴリの結果か（key）」と一緒に持つ。切り替えたら、新しい結果が届くまで読み込み中にする
  const key = category ?? ''
  const [res, setRes] = useState<{ key: string; items: WantedPost[]; cursor: string | null; error?: string } | null>(null)
  const [more, setMore] = useState(false)
  const current = res?.key === key ? res : null

  useEffect(() => {
    let alive = true
    fetchWanted(category, null).then(
      (p) => alive && setRes({ key: category ?? '', items: p.items, cursor: p.nextCursor }),
      (err: unknown) =>
        alive && setRes({ key: category ?? '', items: [], cursor: null, error: err instanceof Error ? err.message : '読み込めませんでした。' }),
    )
    return () => {
      alive = false
    }
  }, [category])

  function pick(code: string | null) {
    const q = new URLSearchParams(sp)
    if (code) q.set('wcat', code)
    else q.delete('wcat')
    setSp(q, { replace: true })
  }

  async function loadMore() {
    if (!current?.cursor) return
    setMore(true)
    try {
      const p = await fetchWanted(category, current.cursor)
      setRes({ key, items: [...current.items, ...p.items], cursor: p.nextCursor })
    } catch (err) {
      setRes({ ...current, error: err instanceof Error ? err.message : '読み込めませんでした。' })
    } finally {
      setMore(false)
    }
  }

  return (
    <section className="stack">
      <div className="wanted-intro">
        <p className="sec-sub">
          買いたい人が「こんな服を探しています」と書いた投稿です。名前は出ません。持っていたら、そのまま出品できます。
        </p>
        <Link to="/wanted/new" className="btn primary block">
          「探してます」を投稿
        </Link>
      </div>

      {/* マスタが届く前から 1 行ぶんの高さを取っておく（カテゴリの行が後から入って、下の一覧が動かないように） */}
      <div className="chips wanted-cats" role="group" aria-label="カテゴリで絞る">
        {masters && (
          <>
            <button type="button" className="cchip txt" aria-pressed={!category} onClick={() => pick(null)}>
              すべて
            </button>
            {masters.categories.map((c) => (
              <button key={c.code} type="button" className="cchip txt" aria-pressed={category === c.code} onClick={() => pick(c.code)}>
                {c.nameJa}
              </button>
            ))}
          </>
        )}
      </div>

      {current?.error && (
        <p className="error" role="alert">
          {current.error}
        </p>
      )}
      {!current && <SkeletonRows count={3} rowHeight={WANTED_CARD_H} />}
      {current && !current.error && current.items.length === 0 && (
        <div className="empty-state">
          <span className="empty-ic" aria-hidden="true">
            <FlameIcon size={28} />
          </span>
          <p className="empty-t">{category ? 'このカテゴリの「探してます」はまだありません' : 'まだ「探してます」はありません'}</p>
          <p className="muted small">探している服を書くと、持っている人に届きます。</p>
        </div>
      )}
      {current && current.items.length > 0 && (
        <ul className="wanted-list">
          {current.items.map((p) => (
            <li key={p.id}>
              <WantedCard post={p} />
            </li>
          ))}
        </ul>
      )}
      {current?.cursor && (
        <button type="button" className="btn secondary block" onClick={() => void loadMore()} disabled={more}>
          {more ? '読み込み中…' : 'もっと見る'}
        </button>
      )}
      <p className="note">
        「同じ条件を探している人」は、過去30日に同じ条件で探した人の数です（この投稿も1人に数えます）。3人未満は「少数」と表示します。投稿は30日で閉じます。
      </p>
    </section>
  )
}
