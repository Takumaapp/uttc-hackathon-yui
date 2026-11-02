// 商品詳細の下のおすすめ（GET /api/items/{itemId}/recommendations）：
//   「この商品を見た人は、こんな商品も見ています」（2 人以上が一緒に見た商品が 2 件以上あるときだけ。サーバーが決める）
//   「似た商品」（カテゴリ・色・ブランド・合う身長・価格が近い順）
// どちらも横にスクロールする 1 列。出せない列・読めなかったときは何も出さない。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import type { ItemSummary, RecommendationsResponse } from '../lib/types'
import { ItemCard } from './ItemCard'
import { SkeletonRow } from './Skeleton'

export function Recommendations({ itemId }: { itemId: string }) {
  // 読み込み中は undefined、読めなかったら null
  const [data, setData] = useState<RecommendationsResponse | null | undefined>(undefined)

  useEffect(() => {
    let alive = true
    api<RecommendationsResponse>('GET', `/items/${itemId}/recommendations`).then(
      (r) => alive && setData(r),
      () => alive && setData(null), // おすすめが出せなくても商品詳細は使えるので、列を出さないだけ
    )
    return () => {
      alive = false
    }
  }, [itemId])

  if (data === undefined) {
    return (
      <section className="stack-s">
        <h2 className="sec-h">似た商品</h2>
        <SkeletonRow />
      </section>
    )
  }
  if (data === null) return null
  return (
    <>
      <RecRow
        title="この商品を見た人は、こんな商品も見ています"
        sub="2人以上が一緒に見た商品です（誰が見たかは出ません）"
        items={data.coViewed}
      />
      <RecRow title="似た商品" sub="カテゴリ・色・ブランド・サイズ感・価格が近い順" items={data.similar} />
    </>
  )
}

function RecRow({ title, sub, items }: { title: string; sub: string; items: ItemSummary[] }) {
  if (items.length === 0) return null
  return (
    <section className="stack-s">
      <div className="sec-h-wrap">
        <h2 className="sec-h">{title}</h2>
        <p className="sec-sub">{sub}</p>
      </div>
      <div className="hscroll">
        {items.map((it) => (
          <ItemCard
            key={it.id}
            id={it.id}
            title={it.title}
            price={it.price}
            thumbnailUrl={it.thumbnailUrl}
            hasVideo={it.hasVideo}
            status={it.status}
            demandLabel={it.demandPeopleLabel}
            discountPercent={it.referenceDiscountPercent}
          />
        ))}
      </div>
    </section>
  )
}
