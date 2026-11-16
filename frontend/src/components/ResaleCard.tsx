// 商品詳細の「着なくなったら」（買う人向け。2026-11 ZOZOUSED の「売るときの目安」と同じ考え方）。
// これまで「探している人」は出品者にだけ見えていた。買う人にも、同じ条件の服を探している人の数と、
// 売るときの目安（探している人の予算のまん中）を見せる。
// 数字は出品フォームの価格の目安と同じ GET /api/demand/price-insight（この商品の条件と itemId を渡す。lib/itemInsight.ts）。
// itemId を渡すので、人数は商品の上の「探している人」の札と同じ数え方（出品者だけを外す）で、同じ数字になる。
//   - 人数：peopleCount（探している人。需要チェックと同じ数。3 人未満は null）
//   - 売るなら：strategies の balanced（バランス＝予算のまん中）の価格
// 3 人未満・予算のデータなしのときは、カードごと出さない（k = 3）。約束はしない（目安だと書く）。
import { useItemInsight, insightPeople, insightBalanced } from '../lib/itemInsight'
import { yen } from '../lib/labels'
import type { ItemDetail } from '../lib/types'
import { FlameIcon } from './Icons'

export function ResaleCard({ item }: { item: ItemDetail }) {
  const data = useItemInsight(item)
  const people = insightPeople(data)
  const resale = insightBalanced(data)
  if (people == null || resale == null) return null

  // 買った値段より売れそうな値段が低いときだけ、差を書く（高いときは書かない。約束に見えるため）
  const diff = item.price != null && item.price > resale ? item.price - resale : null

  // 2 つの数字（探している人・売るなら）を大きな枠で並べ、いちばん伝えたい「実質いくらで着られるか」を下に強く出す（2026-11-16）
  return (
    <section className="resale-card" aria-label="着なくなったら">
      <h2 className="resale-title">
        <FlameIcon size={16} />
        着なくなったら
      </h2>
      <div className="resale-stats">
        <div className="resale-stat">
          <span className="resale-k">探している人</span>
          <b className="resale-v">
            {people}
            <small>人</small>
          </b>
          <span className="resale-s">同じ種類・色・身長の服</span>
        </div>
        <div className="resale-stat">
          <span className="resale-k">売るなら</span>
          <b className="resale-v">
            {yen(resale)}
            <small>前後</small>
          </b>
          <span className="resale-s">探している人の予算のまん中</span>
        </div>
      </div>
      {diff != null && item.price != null && (
        <p className="resale-net">
          <span className="resale-net-l">
            {yen(item.price)} で買って {yen(resale)} 前後で売れれば
          </span>
          <span className="resale-net-v">
            実質 約<b>{yen(diff)}</b>で着られる
          </span>
        </p>
      )}
      <p className="resale-note">目安です。服の状態や時期で変わります。送料・手数料はふくみません。</p>
    </section>
  )
}
