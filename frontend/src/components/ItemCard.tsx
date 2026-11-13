// 一覧の 1 枚（写真・価格・タイトル）。reactions を渡すと、下にいいね・保存のボタンが付く。
// ボタンはリンクの中に入れられないので、カードは「リンク ＋ ボタンの行」の 2 つに分けている。
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { statusLabels, yen } from '../lib/labels'
import type { ItemStatus, ReactionSource } from '../lib/types'
import { DealTag } from './DealTag'
import { LiveDemandTag } from './LiveDemandTag'
import { ReactionButtons } from './ReactionButtons'

type Props = {
  id: string
  title: string
  price: number | null
  thumbnailUrl: string | null
  /** 動画つきの商品なら、写真の右上に小さな「▶ 動画」の札を出す */
  hasVideo?: boolean
  status?: ItemStatus
  showStatus?: boolean
  /** 写真の下に出す小さな札（例：「探している人 8人」） */
  badge?: ReactNode
  reactions?: { source: ReactionSource; likeCount: number; likedByMe?: boolean; savedByMe?: boolean }
  /** 探している人（「8人」「少数」）。あればオレンジの札を出す */
  demandLabel?: string | null
  /** 新品参考価格より安いときの「○%お得」の○（あれば写真の左上に小さな札。売り切れには出さない） */
  discountPercent?: number | null
  /** 最初の画面に見える写真なら true（すぐ読み込む。それ以外は見えそうになってから読む） */
  priority?: boolean
}

export function ItemCard({ id, title, price, thumbnailUrl, hasVideo, status, showStatus, badge, reactions, demandLabel, discountPercent, priority }: Props) {
  return (
    <div className={`item-card${reactions ? ' grid' : ''}`}>
      <Link to={`/items/${id}`} className="item-link">
        <span className="ph">
          {thumbnailUrl ? (
            <img
              src={thumbnailUrl}
              alt=""
              loading={priority ? 'eager' : 'lazy'}
              fetchPriority={priority ? 'high' : undefined}
              decoding="async"
            />
          ) : <span className="ph-none">写真なし</span>}
          {hasVideo && (
            <span className="ph-badge">
              <span aria-hidden="true">▶</span> 動画
            </span>
          )}
          <span className="ph-price">{yen(price)}</span>
          {status === 'sold' && <span className="ph-sold">SOLD</span>}
          {status !== 'sold' && <DealTag percent={discountPercent} />}
        </span>
        {/* 一覧（いいねの付くカード）では、札が無くても同じ高さの行を空けて、横に並べたカードの高さをそろえる */}
        {reactions ? (
          <span className="card-chip">{badge ?? <LiveDemandTag itemId={id} label={demandLabel} live={demandLabel !== undefined} />}</span>
        ) : (
          (badge ?? <LiveDemandTag itemId={id} label={demandLabel} live={demandLabel !== undefined} />)
        )}
        {showStatus && status && <span className={`status-tag ${status}`}>{statusLabels[status]}</span>}
        <span className="card-t">{title}</span>
      </Link>
      {reactions && <ReactionButtons item={{ id, title, ...reactions }} source={reactions.source} />}
    </div>
  )
}
