// 一覧の 1 枚（写真・価格・タイトル）。reactions を渡すと、下にいいね・保存のボタンが付く。
// ボタンはリンクの中に入れられないので、カードは「リンク ＋ ボタンの行」の 2 つに分けている。
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { statusLabels, yen } from '../lib/labels'
import type { ItemStatus, ReactionSource } from '../lib/types'
import { ReactionButtons } from './ReactionButtons'

type Props = {
  id: string
  title: string
  price: number | null
  thumbnailUrl: string | null
  status?: ItemStatus
  showStatus?: boolean
  /** 写真の下に出す小さな札（例：「探している人 8人」） */
  badge?: ReactNode
  reactions?: { source: ReactionSource; likeCount: number; likedByMe?: boolean; savedByMe?: boolean }
}

export function ItemCard({ id, title, price, thumbnailUrl, status, showStatus, badge, reactions }: Props) {
  return (
    <div className="item-card">
      <Link to={`/items/${id}`} className="item-link">
        <span className="ph">
          {thumbnailUrl ? <img src={thumbnailUrl} alt="" loading="lazy" /> : <span className="ph-none">写真なし</span>}
          <span className="ph-price">{yen(price)}</span>
          {status === 'sold' && <span className="ph-sold">SOLD</span>}
        </span>
        {badge}
        {showStatus && status && <span className={`status-tag ${status}`}>{statusLabels[status]}</span>}
        <span className="card-t">{title}</span>
      </Link>
      {reactions && <ReactionButtons item={{ id, title, ...reactions }} source={reactions.source} />}
    </div>
  )
}
