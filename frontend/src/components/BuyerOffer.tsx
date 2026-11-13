// 商品詳細の、買い手の値下げ交渉：自分の提案（返事待ち・承認・お断り）のカードと、「値下げを交渉する」ボタン。
// ボタンは購入ボタンの隣（cta-bar）に出し、カードは本文の中に出す。
import { useState } from 'react'
import { buyerStatusLabel, minOfferPrice, type Offer } from '../lib/offers'
import { yen } from '../lib/labels'
import type { ItemDetail } from '../lib/types'
import { OfferSheet } from './OfferSheet'

/** 本文の中に出す、自分の提案のカード（なければ何も出さない） */
export function OfferStatusCard({ offer }: { offer: Offer | null }) {
  if (!offer || offer.status === 'closed' || offer.status === 'purchased') return null
  // 出品者から「探している人」に届いたオファーは、使えるあいだだけ出す（期限が切れたら消える）
  if (offer.direction === 'seller_to_seekers' && offer.status !== 'approved') return null
  return (
    <section className={`offer-card ${offer.status}`} aria-label={offer.direction === 'seller_to_seekers' ? '探していたあなたへのオファー' : 'あなたの値下げ交渉'}>
      <div className="offer-card-head">
        <span className="offer-badge">{offer.direction === 'seller_to_seekers' && offer.status === 'approved' ? '探していたあなたへ' : statusBadge(offer)}</span>
        <span className="offer-card-price">{yen(offer.price)}</span>
      </div>
      <p className="offer-card-text">{buyerStatusLabel(offer)}</p>
      {offer.message && <p className="offer-card-msg">「{offer.message}」</p>}
    </section>
  )
}

function statusBadge(o: Offer): string {
  switch (o.status) {
    case 'pending':
      return '交渉中'
    case 'approved':
      return '承認されました'
    case 'declined':
      return 'お断り'
    default:
      return '期限切れ'
  }
}

type ButtonProps = {
  itemId: string
  title: string
  price: number
  /** 商品の条件（シートに「この条件の予算の中心」を出すため） */
  item?: ItemDetail
  offer: Offer | null
  onOffer: (o: Offer) => void
  className?: string
}

/** cta-bar に出すボタン（購入ボタンの隣）。値下げ交渉を受け付けない商品では呼び出し側が出さない */
export function OfferButton({ itemId, title, price, item, offer, onOffer, className = 'btn ghost block' }: ButtonProps) {
  const [open, setOpen] = useState(false)
  if (minOfferPrice(price) == null) return null
  const label =
    offer?.status === 'pending' ? '値下げ交渉を出し直す' : offer?.status === 'approved' ? '別の金額で交渉し直す' : '値下げを交渉する'
  return (
    <>
      <button type="button" className={className} onClick={() => setOpen(true)}>
        {label}
      </button>
      {open && (
        <OfferSheet
          itemId={itemId}
          title={title}
          listingPrice={price}
          item={item}
          initialPrice={offer?.status === 'pending' ? offer.price : undefined}
          onClose={() => setOpen(false)}
          onSent={(o) => {
            onOffer(o)
            setOpen(false)
          }}
        />
      )}
    </>
  )
}
