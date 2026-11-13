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

/** ランキングなどの行の形。rowHeight は本物の 1 行の高さに合わせる（出てきたときに下の物が動かないように） */
export function SkeletonRows({ count = 3, rowHeight }: { count?: number; rowHeight?: number }) {
  return (
    <div className="skel-rows" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="skel-row" aria-hidden="true" style={rowHeight ? { minHeight: rowHeight } : undefined}>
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

/** 大きなカード 1 枚の形（ホットの「あなたが持っていそうな物」。本物のカード .mine-card と同じ高さを先に取っておく） */
export function SkeletonCards({ count = 1 }: { count?: number }) {
  return (
    <div className="stack-s" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      {Array.from({ length: count }, (_, i) => (
        <div key={i} className="skel-card" aria-hidden="true">
          <span className="skel skel-line" style={{ width: '30%' }} />
          <span className="skel skel-line" style={{ width: '80%', height: 18 }} />
          <span className="skel skel-line" style={{ width: '60%' }} />
        </div>
      ))}
    </div>
  )
}

/** 画面まるごとの形（見出しの棒 + カード 3 枚）。画面の部品を読み込んでいる間・ログイン状態を確かめている間に出す */
export function SkeletonScreen() {
  return (
    <div className="skel-screen" aria-busy="true">
      <span className="visually-hidden">読み込み中…</span>
      <span className="skel skel-head" aria-hidden="true" />
      {[0, 1, 2].map((i) => (
        <div key={i} className="skel-block" aria-hidden="true">
          <span className="skel skel-line" style={{ width: '35%' }} />
          <span className="skel skel-line" style={{ width: '85%', height: 16 }} />
          <span className="skel skel-line" style={{ width: '60%' }} />
        </div>
      ))}
    </div>
  )
}
