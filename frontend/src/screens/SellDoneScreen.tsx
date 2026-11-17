// 出品完了。出品した商品の「探している人」（GET /api/items/{itemId} の demandPeopleLabel）を読み、
// 「探している ○人の新着に表示されます」と出す（その人たちのホームの「あなたの検索から生まれた新着」に並ぶ）。
// 出品した服（写真・名前・価格）と、このあとの流れ（質問・交渉 → 売れたら発送 → 評価で売上金）も見せる。
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { ItemMini } from '../components/ItemMini'
import { api } from '../lib/api'
import { celebrateOnce } from '../lib/celebrate'
import type { ItemDetail, ItemResponse } from '../lib/types'

/** 「探している 8人」「探している人（少数）」。いなければ null */
function whoText(label: string | null): string | null {
  if (!label) return null
  return label === '少数' ? '探している人（少数）' : `探している ${label}`
}

const NEXT_STEPS = [
  { t: '質問・交渉', s: '届いたらお知らせします' },
  { t: '売れたら発送', s: '取引画面から送ります' },
  { t: '評価で売上金', s: '買い物にも使えます' },
]

export function SellDoneScreen() {
  const { itemId } = useParams()
  const [res, setRes] = useState<{ id: string; item: ItemDetail | null } | null>(null)

  useEffect(() => {
    celebrateOnce(`listed:${itemId}`, '出品しました！探している人に届けます')
  }, [itemId])

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => alive && setRes({ id: itemId ?? '', item: r.item }),
      () => alive && setRes({ id: itemId ?? '', item: null }),
    )
    return () => {
      alive = false
    }
  }, [itemId])

  const loaded = res?.id === itemId
  const item = loaded ? res?.item ?? null : null
  const who = whoText(item?.demandPeopleLabel ?? null)
  const text = who ? `${who}の新着に表示されます` : 'これからこの条件を探す人の新着に表示されます'

  return (
    <main className="screen tabbed center">
      <section className="done stack">
        <span className="done-ic" aria-hidden="true">
          ✓
        </span>
        <h1>出品しました</h1>
        {item && (
          <ItemMini title={item.title} price={item.price} thumbnailUrl={item.media.find((m) => m.type === 'photo')?.url ?? null} />
        )}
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
        <section className="done-next" aria-labelledby="done-next-h">
          <h2 className="done-next-h" id="done-next-h">
            このあと
          </h2>
          <ol className="dc-steps">
            {NEXT_STEPS.map((st, i) => (
              <li key={st.t} className="dc-step">
                <span className="dc-step-n" aria-hidden="true">
                  {i + 1}
                </span>
                <b className="dc-step-t">{st.t}</b>
                <span className="dc-step-s">{st.s}</span>
              </li>
            ))}
          </ol>
        </section>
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
