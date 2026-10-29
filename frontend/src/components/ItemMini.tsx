// 商品の小さな 1 行（写真・名前・価格）。購入確認・購入完了・取引画面で使う。
import { yen } from '../lib/labels'

type Props = {
  title: string
  price: number | null
  thumbnailUrl: string | null
}

export function ItemMini({ title, price, thumbnailUrl }: Props) {
  return (
    <div className="mini">
      <span className="mini-ph">{thumbnailUrl ? <img src={thumbnailUrl} alt="" /> : null}</span>
      <span className="mini-main">
        <span className="mini-t">{title}</span>
        <span className="mini-p">{yen(price)}</span>
      </span>
    </div>
  )
}
