// 商品詳細の下に貼りつく操作バー（ホームのタブの代わりに、この画面だけ出る）。
// 買い手：価格（交渉成立価格があればそれも）＋「購入手続きへ」＋「値下げを交渉する」。出品者：編集・分析・探している人にオファー。
import { Link } from 'react-router-dom'
import { yen } from '../lib/labels'
import type { Offer } from '../lib/offers'
import type { ItemDetail } from '../lib/types'
import { OfferButton } from './BuyerOffer'

type BuyerProps = {
  item: ItemDetail
  usable: Offer | null
  myOffer: Offer | null
  onOffer: (o: Offer) => void
}

export function BuyerActionBar({ item, usable, myOffer, onOffer }: BuyerProps) {
  const listed = item.status === 'listed'
  return (
    <div className="sticky-bar" role="region" aria-label="購入の操作">
      <p className="sb-price">
        {usable ? (
          <>
            <span className="sb-label">交渉成立価格</span> <b>{yen(usable.price)}</b>
            <s className="sb-was">{yen(item.price)}</s>
          </>
        ) : (
          <>
            <b>{yen(item.price)}</b> <span className="sb-label">送料込み</span>
          </>
        )}
      </p>
      <div className="sb-row">
        {listed ? (
          <>
            {item.priceNegotiation !== 'none' && item.price != null && (
              <OfferButton
                itemId={item.id}
                title={item.title}
                price={item.price}
                item={item}
                offer={myOffer}
                onOffer={onOffer}
                className="btn secondary sb-sub"
              />
            )}
            <Link to={`/items/${item.id}/purchase`} className="btn primary sb-main">
              購入手続きへ
            </Link>
          </>
        ) : (
          <button type="button" className="btn primary sb-main" disabled>
            売り切れ
          </button>
        )}
      </div>
    </div>
  )
}

type SellerProps = {
  item: ItemDetail
  busy: boolean
  onOfferSeekers: () => void
  onRelist: () => void
}

export function SellerActionBar({ item, busy, onOfferSeekers, onRelist }: SellerProps) {
  const active = item.status === 'listed' || item.status === 'sold'
  return (
    <div className="sticky-bar" role="region" aria-label="出品者の操作">
      <div className="sb-row">
        <Link to={`/items/${item.id}/edit`} className="btn secondary sb-sub">
          編集
        </Link>
        {active && (
          <Link to={`/mypage/insights/${item.id}`} className="btn secondary sb-sub">
            分析
          </Link>
        )}
        {item.status === 'standby' && (
          <button type="button" className="btn primary sb-main" disabled={busy} onClick={onRelist}>
            出品する
          </button>
        )}
      </div>
      {active && (
        <button type="button" className="btn primary block" onClick={onOfferSeekers}>
          探している人にオファー
        </button>
      )}
    </div>
  )
}
