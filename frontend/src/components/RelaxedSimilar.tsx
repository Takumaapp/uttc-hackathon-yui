// 検索が 0 件のとき：条件を 1 段ずつゆるめて見つかった商品（GET /api/items/similar-search）。
// ゆるめる順はサーバーが決める（サイズ・身長 → 色・素材 → 価格・状態 → カテゴリを親に → キーワード）。
// どの条件を外したかを「色の条件を外しています」のように出す。見つからなければ何も出さない。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import type { Masters } from '../lib/masters'
import { toApiQuery, type SearchState } from '../lib/search'
import type { Normalized, RelaxedCondition, SimilarSearchResponse } from '../lib/types'
import { ItemCard } from './ItemCard'
import { SkeletonGrid } from './Skeleton'

/** 外した条件の言葉。カテゴリは別の文（「〜に広げています」） */
const relaxedNames: Record<Exclude<RelaxedCondition, 'category'>, string> = {
  size: 'サイズ',
  height: '身長',
  color: '色',
  material: '素材',
  price: '価格',
  condition: '状態',
  keyword: 'キーワード',
}

/** 「サイズ・色の条件を外しています」「カテゴリを「アウター」に広げています」 */
function relaxedNotes(relaxed: RelaxedCondition[], parentName: string | null): string[] {
  const notes: string[] = []
  const dropped = relaxed
    .filter((r): r is Exclude<RelaxedCondition, 'category'> => r !== 'category')
    .map((r) => relaxedNames[r])
  if (dropped.length > 0) notes.push(`${dropped.join('・')}の条件を外しています`)
  if (relaxed.includes('category')) notes.push(parentName ? `カテゴリを「${parentName}」に広げています` : 'カテゴリを広げています')
  return notes
}

type Props = { state: SearchState; masters: Masters | null; normalized: Normalized | null }

export function RelaxedSimilar({ state, masters, normalized }: Props) {
  const apiKey = toApiQuery(state, null, 10).toString()
  // 結果は「どの条件の結果か（key）」と一緒に持つ。res が null なら読めなかった
  const [data, setData] = useState<{ key: string; res: SimilarSearchResponse | null } | null>(null)
  useEffect(() => {
    let alive = true
    api<SimilarSearchResponse>('GET', `/items/similar-search?${apiKey}`).then(
      (res) => alive && setData({ key: apiKey, res }),
      () => alive && setData({ key: apiKey, res: null }), // 出せなくても 0 件の画面はそのまま使える
    )
    return () => {
      alive = false
    }
  }, [apiKey])

  const current = data?.key === apiKey ? data : null
  if (current == null) {
    return (
      <section className="stack-s">
        <h2 className="sec-h">条件を少しゆるめた似た商品</h2>
        <SkeletonGrid count={2} />
      </section>
    )
  }
  const res = current.res
  if (!res || res.items.length === 0) return null

  // 親カテゴリの名前（画面で選んだカテゴリか、キーワードから読み取ったカテゴリの親）
  const code = state.filters.category ?? normalized?.categoryCode ?? null
  const parent = masters && code ? masters.categories.find((p) => p.children?.some((c) => c.code === code)) : undefined
  const notes = relaxedNotes(res.relaxed, parent?.nameJa ?? null)
  return (
    <section className="stack-s" aria-live="polite">
      <div className="sec-h-wrap">
        <h2 className="sec-h">条件を少しゆるめた似た商品</h2>
        {notes.map((n) => (
          <p key={n} className="sec-sub">
            {n}
          </p>
        ))}
      </div>
      <div className="grid">
        {res.items.map((it) => (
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
