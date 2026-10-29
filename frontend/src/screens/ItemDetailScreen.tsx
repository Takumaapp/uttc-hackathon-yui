// 商品詳細（GET /api/items/{itemId}）。自分の商品なら「編集」「出品を取り下げる」、他人の出品中の商品なら「購入手続きへ」。
// 取引の当事者（買い手・出品者）には「取引画面へ」も出す。
import { useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { conditionLabels, genderTargetLabels, shippingLabels, statusLabels, yen } from '../lib/labels'
import type { ItemDetail, ItemResponse } from '../lib/types'

export function ItemDetailScreen() {
  const { itemId } = useParams()
  const [item, setItem] = useState<ItemDetail | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => {
        if (alive) setItem(r.item)
      },
      (err: unknown) => {
        if (!alive) return
        if (err instanceof ApiError && err.status === 404) setError('この商品は見つかりませんでした。')
        else setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [itemId])

  async function changeStatus(status: 'listed' | 'standby') {
    if (!item) return
    setBusy(true)
    setError(null)
    try {
      const r = await api<ItemResponse>('PATCH', `/items/${item.id}`, { status })
      setItem(r.item)
    } catch (err) {
      if (err instanceof ApiError && err.fields.mediaIds) {
        setError('出品するには写真が1枚以上必要です。「編集する」から写真を入れてください。')
      } else if (err instanceof ApiError && (err.fields.price || err.fields.shippingMethod)) {
        setError('出品するには価格と配送方法が必要です。「編集する」から入れてください。')
      } else {
        setError(err instanceof Error ? err.message : '変更できませんでした。')
      }
    } finally {
      setBusy(false)
    }
  }

  if (!item) {
    return (
      <main className="screen tabbed">
        <PageHeader title="商品詳細" back />
        {error ? <p className="error">{error}</p> : <p className="muted">読み込み中…</p>}
      </main>
    )
  }

  const photos = item.media.filter((m) => m.type === 'photo')
  return (
    <main className="screen tabbed detail">
      <PageHeader title="商品詳細" back />
      <div className="detail-media">
        <Carousel urls={photos.map((p) => p.url)} />
        {item.status === 'sold' && <span className="ph-sold big">SOLD</span>}
      </div>

      <section className="stack-s">
        <div className="price-row">
          <span className="price">{yen(item.price)}</span>
          <span className="muted">送料込み</span>
          {item.status !== 'listed' && <span className={`status-tag ${item.status}`}>{statusLabels[item.status]}</span>}
        </div>
        <h2 className="item-title">{item.title}</h2>
        <div className="chips">
          {item.color && (
            <span className="tag">
              <span className="sw" style={{ background: item.color.hex }} />
              {item.color.nameJa}
            </span>
          )}
          {item.material && <span className="tag">素材 {item.material.nameJa}</span>}
          {item.sizeLabel && <span className="tag">サイズ {item.sizeLabel}</span>}
          <span className="tag">{conditionLabels[item.condition]}</span>
          <span className="tag">♡ {item.likeCount}</span>
        </div>
        {item.fitHeight && (
          <div className="fit">
            合う身長の目安 {item.fitHeight.min}〜{item.fitHeight.max}cm{item.fitHeight.source === 'ai' ? '（AI推定）' : ''}
          </div>
        )}
      </section>

      <section className="stack-s">
        <h2 className="sec-h">商品の説明</h2>
        <p className="desc">{item.description || '（説明はありません）'}</p>
        <dl className="spec">
          <dt>カテゴリ</dt>
          <dd>{item.category.nameJa}</dd>
          <dt>ブランド</dt>
          <dd>{item.brand ?? '—'}</dd>
          <dt>どちら向け</dt>
          <dd>{genderTargetLabels[item.genderTarget]}</dd>
          <dt>配送</dt>
          <dd>{item.shippingMethod ? shippingLabels[item.shippingMethod] : '—'}</dd>
        </dl>
      </section>

      <section className="stack-s">
        <h2 className="sec-h">出品者</h2>
        <div className="seller">
          <span className="avatar" aria-hidden="true">
            {item.seller.displayName.charAt(0)}
          </span>
          <span>
            <span className="li-t">{item.seller.displayName}</span>
            <span className="muted"> 良い {item.seller.reviewSummary.good} ・ 普通 {item.seller.reviewSummary.normal} ・ 悪い {item.seller.reviewSummary.bad}</span>
          </span>
        </div>
      </section>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      <div className="cta-bar col">
        {item.isMine ? (
          <>
            <Link to={`/items/${item.id}/edit`} className="btn secondary block">
              編集する
            </Link>
            {item.status === 'listed' && (
              <button type="button" className="btn ghost block" disabled={busy} onClick={() => void changeStatus('standby')}>
                出品を取り下げる（スタンバイに戻す）
              </button>
            )}
            {item.status === 'standby' && (
              <button type="button" className="btn primary block" disabled={busy} onClick={() => void changeStatus('listed')}>
                出品する
              </button>
            )}
          </>
        ) : item.status === 'listed' ? (
          <Link to={`/items/${item.id}/purchase`} className="btn primary block">
            購入手続きへ
          </Link>
        ) : (
          <button type="button" className="btn primary block" disabled>
            売り切れました
          </button>
        )}
        {item.transactionId && (
          <Link to={`/transactions/${item.transactionId}`} className="btn secondary block">
            取引画面へ
          </Link>
        )}
      </div>
    </main>
  )
}

// 写真を横にスワイプして見る（scroll-snap）。左右のボタンでも動かせる。
function Carousel({ urls }: { urls: string[] }) {
  const ref = useRef<HTMLDivElement>(null)
  const [index, setIndex] = useState(0)
  if (urls.length === 0) return <div className="slide empty">写真なし</div>

  const go = (i: number) => {
    const el = ref.current
    if (el) el.scrollTo({ left: el.clientWidth * i, behavior: 'smooth' })
  }
  return (
    <div className="car-wrap">
      <div
        className="carousel"
        ref={ref}
        aria-label="商品写真"
        onScroll={(e) => setIndex(Math.round(e.currentTarget.scrollLeft / e.currentTarget.clientWidth))}
      >
        {urls.map((u, i) => (
          <div key={u} className="slide">
            <img src={u} alt={`商品写真 ${i + 1}`} />
          </div>
        ))}
      </div>
      {urls.length > 1 && (
        <>
          <button type="button" className="car-nav prev" onClick={() => go(index - 1)} disabled={index === 0} aria-label="前の写真">
            ‹
          </button>
          <button
            type="button"
            className="car-nav next"
            onClick={() => go(index + 1)}
            disabled={index === urls.length - 1}
            aria-label="次の写真"
          >
            ›
          </button>
        </>
      )}
      <span className="car-count">
        {index + 1} / {urls.length}
      </span>
    </div>
  )
}
