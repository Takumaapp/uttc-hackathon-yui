// 読み込み中の「形だけの灰色の箱」（スケルトン）。文字の「読み込み中…」の代わりに、出てくる物と同じ形を先に見せる。
// 光が流れる動きは prefers-reduced-motion では止まる（index.css の .skel）。

/** 商品カードの形（2 列の一覧） */
export function SkeletonGrid({ count = 4 }: { count?: number }) {
  return (
    <div className="grid" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="item-card" aria-hidden="true">
          <span className="ph skel" />
          <span className="skel skel-line" style={{ width: '45%' }} />
          <span className="skel skel-line" style={{ width: '85%' }} />
        </div>
      ))}
    </div>
  )
}

/** ランキングなどの行の形 */
export function SkeletonRows({ count = 3 }: { count?: number }) {
  return (
    <div className="skel-rows" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="skel-row" aria-hidden="true">
          <span className="skel skel-dot" />
          <span className="skel-col">
            <span className="skel skel-line" style={{ width: '70%' }} />
            <span className="skel skel-line" style={{ width: '40%' }} />
          </span>
        </div>
      ))}
    </div>
  )
}

/** 商品カードの形（横にスクロールする 1 列。商品詳細のおすすめ） */
export function SkeletonRow({ count = 3 }: { count?: number }) {
  return (
    <div className="hscroll" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="item-card" aria-hidden="true">
          <span className="ph skel" />
          <span className="skel skel-line" style={{ width: '45%' }} />
          <span className="skel skel-line" style={{ width: '85%' }} />
        </div>
      ))}
    </div>
  )
}
