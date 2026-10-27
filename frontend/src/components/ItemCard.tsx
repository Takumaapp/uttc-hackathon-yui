// 一覧の 1 枚（写真・価格・タイトル）。
import { Link } from 'react-router-dom'
import { statusLabels, yen } from '../lib/labels'
import type { ItemStatus } from '../lib/types'

type Props = {
  id: string
  title: string
  price: number | null
  thumbnailUrl: string | null
  status?: ItemStatus
  showStatus?: boolean
}

export function ItemCard({ id, title, price, thumbnailUrl, status, showStatus }: Props) {
  return (
    <Link to={`/items/${id}`} className="item-card">
      <span className="ph">
        {thumbnailUrl ? <img src={thumbnailUrl} alt="" loading="lazy" /> : <span className="ph-none">写真なし</span>}
        <span className="ph-price">{yen(price)}</span>
        {status === 'sold' && <span className="ph-sold">SOLD</span>}
      </span>
      {showStatus && status && <span className={`status-tag ${status}`}>{statusLabels[status]}</span>}
      <span className="card-t">{title}</span>
    </Link>
  )
}
