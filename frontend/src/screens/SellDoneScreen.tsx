// 出品完了。出品した商品の「探している人」（GET /api/items/{itemId} の demandPeopleLabel）を読み、
// 「探している ○人の新着に表示されます」と出す（その人たちのホームの「あなたの検索から生まれた新着」に並ぶ）。
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { api } from '../lib/api'
import { celebrateOnce } from '../lib/celebrate'
import type { ItemResponse } from '../lib/types'

/** 「探している 8人」「探している人（少数）」。いなければ null */
function whoText(label: string | null): string | null {
  if (!label) return null
  return label === '少数' ? '探している人（少数）' : `探している ${label}`
}

export function SellDoneScreen() {
  const { itemId } = useParams()
  const [res, setRes] = useState<{ id: string; label: string | null } | null>(null)

  useEffect(() => {
    celebrateOnce(`listed:${itemId}`, '出品しました！探している人に届けます')
  }, [itemId])

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => alive && setRes({ id: itemId ?? '', label: r.item.demandPeopleLabel }),
      () => alive && setRes({ id: itemId ?? '', label: null }),
    )
    return () => {
      alive = false
    }
  }, [itemId])

  const loaded = res?.id === itemId
  const who = loaded && res ? whoText(res.label) : null
  const text = who ? `${who}の新着に表示されます` : 'これからこの条件を探す人の新着に表示されます'

  return (
    <main className="screen tabbed center">
      <section className="done stack">
        <span className="done-ic" aria-hidden="true">
          ✓
        </span>
        <h1>出品しました</h1>
        {loaded && (
          <div className="reach-box" aria-live="polite">
            <span className="eyebrow-hot">
              <FlameIcon size={16} />
              届く人
            </span>
            <p className="reach-t">{text}</p>
            <p className="note">名前は出ません。この条件を検索・保存した人のホームの「あなたの検索から生まれた新着」に並びます。</p>
          </div>
        )}
        <Link to={`/items/${itemId}`} className="btn primary block">
          商品ページを見る
        </Link>
        <Link to="/sell" className="btn ghost block">
          続けて出品する
        </Link>
      </section>
    </main>
  )
}
