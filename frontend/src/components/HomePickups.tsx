// ホームの「ピックアップ」（ZOZOTOWN のように、見出し ＋ 横にスクロールする商品の行）。GET /api/home/pickups。
// 行は需要（探している人）から自動で作られる（例：「いま探されている」＋「170cm前後のメンズが探しているジャケット」）。
// 「PR」の札がある商品は、出品者が「ピックアップに載せる」にしたもの（広告だとわかるようにするため、必ず出す）。
// 探している人は 3 人以上のときだけ出る（サーバーが 3 人未満は null にする）。読めなかったときは何も出さない（新着は見られるので）。
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { yen } from '../lib/labels'
import { fetchPickups, type PickupCard, type PickupRow } from '../lib/pickups'
import { useLoad } from '../lib/useLoad'
import { LiveDemandTag } from './LiveDemandTag'

export function HomePickups() {
  const state = useLoad(fetchPickups)
  if (state.status === 'loading') {
    return (
      <div className="pk-skel" aria-busy="true">
        <span className="visually-hidden">読み込み中…</span>
      </div>
    )
  }
  if (state.status === 'error' || state.data.rows.length === 0) return null
  return (
    <div className="pk-rows">
      {state.data.rows.map((row, i) => (
        <PickupSection key={row.id} row={row} firstScreen={i === 0} />
      ))}
    </div>
  )
}

function PickupSection({ row, firstScreen }: { row: PickupRow; firstScreen: boolean }) {
  const ref = useRef<HTMLDivElement>(null)
  const [more, setMore] = useState(false) // 右にまだ続きがあるか（› ボタンを出す）

  const update = () => {
    const el = ref.current
    if (el) setMore(el.scrollLeft + el.clientWidth < el.scrollWidth - 4)
  }
  useEffect(() => {
    update()
    window.addEventListener('resize', update)
    return () => window.removeEventListener('resize', update)
  }, [])

  return (
    <section className="pk-sec" aria-label={row.title}>
      <div className="sec-row">
        <div className="sec-h-wrap">
          <p className="pk-eyebrow">{row.eyebrow}</p>
          <h2 className="sec-h pk-title">{row.title}</h2>
        </div>
        {row.moreLink && (
          <Link to={row.moreLink} className="sec-link">
            すべて見る
          </Link>
        )}
      </div>
      <div className="pk-box">
        <div className="pk-track" ref={ref} onScroll={update}>
          {row.items.map((c, i) => (
            <PickupItem key={c.id} card={c} priority={firstScreen && i < 3} />
          ))}
        </div>
        {more && (
          <button
            type="button"
            className="pk-next"
            aria-label="右の商品を見る"
            onClick={() => ref.current?.scrollBy({ left: ref.current.clientWidth * 0.8, behavior: 'smooth' })}
          >
            ›
          </button>
        )}
      </div>
    </section>
  )
}

function PickupItem({ card, priority }: { card: PickupCard; priority: boolean }) {
  // 新着（ItemCard）と同じ形：価格は写真の上、下に「探している人」の札 → 商品名（2 行まで）→ ブランド。
  // 「ノーブランド / ジャケット」だけでは何の商品かわからなかったので、商品名を出す（2026-11-15）
  return (
    <Link to={`/items/${card.id}`} className="pk-card">
      <span className="pk-ph">
        {card.thumbnailUrl ? (
          <img src={card.thumbnailUrl} alt="" loading={priority ? 'eager' : 'lazy'} decoding="async" />
        ) : (
          <span className="ph-none">写真なし</span>
        )}
        {card.promoted && (
          <span className="pk-pr" title="出品者がピックアップに載せた商品です">
            PR
          </span>
        )}
        <span className="ph-price">{yen(card.price)}</span>
      </span>
      <span className="pk-chip">
        <LiveDemandTag itemId={card.id} label={card.demandPeopleLabel} />
      </span>
      <span className="pk-t">{card.title}</span>
      {card.brand && <span className="pk-brand">{card.brand}</span>}
    </Link>
  )
}
