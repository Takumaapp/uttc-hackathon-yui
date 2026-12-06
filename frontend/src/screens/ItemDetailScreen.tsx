// 商品詳細（GET /api/items/{itemId}）。自分の商品なら「編集」「出品を取り下げる」（押すと確認のシートが出る）、他人の出品中の商品なら「購入手続きへ」。動画があれば「動画で見る」で再生できる。
// 取引の当事者（買い手・出品者）には「取引画面へ」も出す。
// DM：他人の商品なら「出品者にメッセージ」（すでに始めていればそのスレッドへ）。自分の商品なら、届いたメッセージがあれば「メッセージ（N）」。
// 公開の「質問・コメント」（CommentPanel）。値下げのお願いは公開のコメントでは止まり、相談できる商品なら出品者へのメッセージ（DM）へ案内する。
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { portalRoot, scrollToTop } from '../lib/phoneFrame'
import { Link, useLocation, useParams } from 'react-router-dom'
import { CommentPanel } from '../components/CommentPanel'
import { DealTag } from '../components/DealTag'
import { LiveDemandTag } from '../components/LiveDemandTag'
import { PageHeader } from '../components/PageHeader'
import { PhotoViewer } from '../components/PhotoViewer'
import { PriceSuggestionCard } from '../components/PriceSuggestionCard'
import { OfferStatusCard } from '../components/BuyerOffer'
import { BuyerActionBar, SellerActionBar } from '../components/ItemActionBar'
import { Disclosure } from '../components/Disclosure'
import { Recommendations } from '../components/Recommendations'
import { PickupPromoCard } from '../components/PickupPromoCard'
import { PriceHintCard } from '../components/PriceHintCard'
import { ReceivedOffers } from '../components/ReceivedOffers'
import { SeekerOfferPanel } from '../components/SeekerOffers'
import { ResaleCard } from '../components/ResaleCard'
import { ReactionButtons } from '../components/ReactionButtons'
import { api, ApiError } from '../lib/api'
import { celebrateOnce } from '../lib/celebrate'
import { threadsForItem } from '../lib/dm'
import { fetchMyOffer, usableOffer, type Offer } from '../lib/offers'
import { fetchPromotion } from '../lib/pickups'
import { showToast } from '../lib/toast'
import { referenceSourceLabel } from '../lib/referencePrice'
import { conditionLabels, genderTargetLabels, shippingLabels, statusLabels, yen } from '../lib/labels'
import type { DmThread, ItemDetail, ItemResponse } from '../lib/types'

// ItemDetailRoute は商品が変わるたびに画面を作り直す（おすすめから別の商品へ移ったとき、前の商品の中身・DM・コメントを残さない）。
export function ItemDetailRoute() {
  const { itemId } = useParams()
  return <ItemDetailScreen key={itemId} />
}

export function ItemDetailScreen() {
  const { itemId } = useParams()
  const [item, setItem] = useState<ItemDetail | null>(null)

  // 開いたら一番上から見せる（おすすめのカードを押して別の商品に移ったときも）。
  // お知らせから「質問・コメント」へ来たとき（#comments）は、下の effect が下げるのでここでは動かさない
  useEffect(() => {
    if (window.location.hash !== '#comments') scrollToTop()
  }, [itemId])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [threads, setThreads] = useState<DmThread[]>([]) // この商品の、自分が当事者の DM
  const [commentCount, setCommentCount] = useState<number | null>(null)
  const [seekerOpen, setSeekerOpen] = useState(false)
  const [myOffer, setMyOffer] = useState<Offer | null>(null) // 値下げ交渉：買い手の自分の提案
  const [withdraw, setWithdraw] = useState<{ pickup: boolean } | null>(null) // 取り下げの確認シート（pickup：ピックアップ掲載中か）

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => {
        if (!alive) return
        setItem(r.item)
        // DM は読めなくても商品詳細はそのまま使えるので、失敗は気にしない
        threadsForItem(r.item.id).then(
          (ts) => {
            if (alive) setThreads(ts)
          },
          () => {},
        )
        // 値下げ交渉：他人の出品中の商品なら、自分の提案を読む（読めなくても商品詳細はそのまま使える）
        if (!r.item.isMine && r.item.status === 'listed') {
          fetchMyOffer(r.item.id).then(
            (o) => {
              if (alive) setMyOffer(o)
            },
            () => {},
          )
        }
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

  // お知らせ（質問・返信）から来たとき（/items/{id}#comments）は、商品を読み終えたら「質問・コメント」まで下げる
  const { hash } = useLocation()
  const loadedId = item?.id
  useEffect(() => {
    if (!loadedId || hash !== '#comments') return
    document.getElementById('comments')?.scrollIntoView({ block: 'start' })
  }, [loadedId, hash])

  // 値下げ交渉が承認されたとき（買い手）、一度だけ祝う
  const approved = usableOffer(myOffer)
  const approvedId = approved?.id
  const approvedPrice = approved?.price
  useEffect(() => {
    if (approvedId && approvedPrice != null) celebrateOnce(`offer:${approvedId}`, `承認されました！${yen(approvedPrice)}で買えます`)
  }, [approvedId, approvedPrice])

  async function changeStatus(status: 'listed' | 'standby') {
    if (!item) return
    setBusy(true)
    setError(null)
    try {
      const r = await api<ItemResponse>('PATCH', `/items/${item.id}`, { status })
      setItem(r.item)
      if (status === 'standby') showToast('出品を取り下げました（非公開にしました）')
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

  // 取り下げる前に確認する。ピックアップに載せているなら、それも終わることを伝える（読めなかったときは載せていない扱い）
  async function askWithdraw() {
    if (!item) return
    setBusy(true)
    const pickup = await fetchPromotion(item.id).then(
      (p) => p.active,
      () => false,
    )
    setBusy(false)
    setWithdraw({ pickup })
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
  const video = item.media.find((m) => m.type === 'video')
  const usable = usableOffer(myOffer) // 承認済みで期限内の提案（あれば、購入ボタンに交渉成立価格を出す）
  return (
    <main className={`screen tabbed detail pdp has-bar${item.isMine ? ' mine' : ''}`}>
      <PageHeader title="商品詳細" back />
      <div className="detail-media">
        <Carousel urls={photos.map((p) => p.url)} />
        {item.status === 'sold' && <span className="ph-sold big">SOLD</span>}
      </div>

      {/* 1. 題名 → 価格・おトク札 → 需要の札 → いいね・保存 → 大事な情報（サイズ・状態・色）。
            メルカリ・ZOZO と同じく商品名を先に（2026-11-16。前は価格が先で、何の商品かが 3 行目だった） */}
      <section className="stack-s">
        <h2 className="item-title">{item.title}</h2>
        {item.inherited && (
          <span className="inherited-badge" title="このアプリで買った人が、もう一度出品した服です">
            このアプリで受け継がれた服
          </span>
        )}
        <div className="price-row">
          <span className="price">{yen(item.price)}</span>
          <span className="muted">送料込み</span>
          {item.status !== 'listed' && <span className={`status-tag ${item.status}`}>{statusLabels[item.status]}</span>}
          {item.status === 'listed' && <DealTag percent={item.referenceDiscountPercent} variant="lg" />}
        </div>
        {item.referencePrice != null && (
          <p className="ref-price">
            新品参考価格 {yen(item.referencePrice)}（AI調べ・目安）
            {referenceSourceLabel(item.referencePriceSource) && (
              <span className="ref-src">
                {item.referencePriceUrl ? (
                  <a href={item.referencePriceUrl} target="_blank" rel="noopener noreferrer">
                    {referenceSourceLabel(item.referencePriceSource)}
                  </a>
                ) : (
                  referenceSourceLabel(item.referencePriceSource)
                )}
              </span>
            )}
          </p>
        )}
        {/* 取り下げ（非公開）・停止中の商品には「探している人」の札を出さない（買える状態でない商品に人気の札が付くと食い違うため。人数は出品の分析で見られる） */}
        {(item.status === 'listed' || item.status === 'sold') && (
          <LiveDemandTag itemId={item.id} label={item.demandPeopleLabel} variant="hero" countUp liveDot />
        )}
        {!item.isMine && <ReactionButtons key={item.id} item={item} source="detail" size="lg" />}
        <div className="chips">
          {item.sizeLabel && <span className="tag">サイズ {item.sizeLabel}</span>}
          <span className="tag">{conditionLabels[item.condition]}</span>
          {item.color && (
            <span className="tag">
              <span className="sw" style={{ background: item.color.hex }} />
              {item.color.nameJa}
            </span>
          )}
          {item.material && <span className="tag">素材 {item.material.nameJa}</span>}
          {item.isMine && <span className="tag">♡ {item.likeCount}</span>}
        </div>
        {item.fitHeight && (
          <div className="fit">
            合う身長の目安 {item.fitHeight.min}〜{item.fitHeight.max}cm{item.fitHeight.source === 'ai' ? '（AI推定）' : ''}
          </div>
        )}
      </section>

      {/* 着なくなったら：買う人に、同じ条件を探している人の数と売るときの目安を見せる（出品中だけ。3 人未満なら出ない） */}
      {!item.isMine && item.status === 'listed' && <ResaleCard key={`resale-${item.id}`} item={item} />}

      {/* 値下げ交渉：出品者には届いた交渉（承認・お断り）、買い手には自分の提案の状態 */}
      {item.isMine && item.status === 'listed' && <ReceivedOffers itemId={item.id} hideWhenEmpty heading="届いた交渉" />}
      {/* 値下げの提案：探している人はいるのに売れていないとき（5 日以上・3 人以上・価格が高め）。通知がなくても出す */}
      {item.isMine && item.status === 'listed' && item.price != null && (
        <PriceHintCard
          key={`${item.id}-${item.price}`}
          itemId={item.id}
          audienceLabel={item.priceDropAudienceLabel}
          onPriceChanged={(price) => setItem((prev) => (prev ? { ...prev, price } : prev))}
        />
      )}
      {!item.isMine && item.status === 'listed' && <OfferStatusCard offer={myOffer} />}

      {/* 2. 説明 */}
      <section className="stack-s">
        <h2 className="sec-h">商品の説明</h2>
        <p className="desc">{item.description || '（説明はありません）'}</p>
      </section>

      {video && (
        <section className="stack-s">
          <h2 className="sec-h">動画で見る</h2>
          {/* 自動では再生しない。音は出品者の声なので、ミュートにもしない（再生ボタンを押したときだけ流れる） */}
          <video className="detail-video" src={video.url} poster={photos[0]?.url} controls playsInline preload="metadata" />
          <p className="hint">
            出品者が話しながら撮った動画です{video.durationSec ? `（約${video.durationSec}秒）` : ''}
          </p>
        </section>
      )}

      {/* 商品の情報は最初から開いておく（メルカリの「商品の情報」と同じ。閉じていると、ブランドや配送を見るのに 1 手かかった） */}
      <Disclosure title="商品の情報" defaultOpen>
        <dl className="spec">
          <dt>カテゴリ</dt>
          <dd>{item.category.nameJa}</dd>
          <dt>ブランド</dt>
          <dd>{item.brand || 'ノーブランド'}</dd>
          {item.sizeLabel && (
            <>
              <dt>サイズ</dt>
              <dd>{item.sizeLabel}</dd>
            </>
          )}
          <dt>商品の状態</dt>
          <dd>{conditionLabels[item.condition]}</dd>
          <dt>どちら向け</dt>
          <dd>{genderTargetLabels[item.genderTarget]}</dd>
          <dt>配送</dt>
          <dd>{item.shippingMethod ? shippingLabels[item.shippingMethod] : '—'}</dd>
          <dt>値下げ交渉</dt>
          <dd>{negotiationLabel(item)}</dd>
        </dl>
      </Disclosure>

      {/* 3. 出品者 → 配送 → 取引・メッセージ */}
      <section className="stack-s">
        <h2 className="sec-h">出品者</h2>
        <div className="seller seller-card">
          <span className="avatar" aria-hidden="true">
            {item.seller.displayName.charAt(0)}
          </span>
          <span className="seller-main">
            <span className="li-t">{item.seller.displayName}</span>
            <SellerReviews r={item.seller.reviewSummary} />
          </span>
        </div>
        {item.transactionId && (
          <Link to={`/transactions/${item.transactionId}`} className="btn secondary block">
            取引画面へ
          </Link>
        )}
        <DmButton item={item} threads={threads} />
      </section>

      {/* 出品者の道具 */}
      {item.isMine && item.status === 'listed' && <PickupPromoCard key={`promo-${item.id}`} itemId={item.id} />}
      {item.isMine && item.status === 'listed' && item.price != null && (
        <Disclosure title="価格の見直し（AI）">
          <PriceSuggestionCard
            key={`${item.id}-${item.price}`}
            itemId={item.id}
            onPriceChanged={(price) => setItem((prev) => (prev ? { ...prev, price } : prev))}
          />
        </Disclosure>
      )}
      {item.isMine && (item.status === 'listed' || item.status === 'sold') && (
        <Disclosure title="探している人にオファー" id="seeker-offer" open={seekerOpen} onToggle={setSeekerOpen}>
          <SeekerOfferPanel key={item.id} itemId={item.id} title={item.title} />
        </Disclosure>
      )}

      {/* 4. コメント */}
      <section className="stack-s" id="comments">
        <h2 className="sec-h">質問・コメント{commentCount != null ? `（${commentCount}）` : ''}</h2>
        <CommentPanel
          key={item.id}
          itemId={item.id}
          isMine={item.isMine}
          canPost={item.status === 'listed' || item.status === 'sold'}
          source="detail"
          onCount={setCommentCount}
        />
      </section>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      {item.isMine && item.status === 'listed' && (
        <button type="button" className="btn ghost block" disabled={busy} onClick={() => void askWithdraw()}>
          出品を取り下げる（非公開にする）
        </button>
      )}

      {withdraw && (
        <WithdrawSheet
          pickup={withdraw.pickup}
          busy={busy}
          onClose={() => setWithdraw(null)}
          onOk={() => void changeStatus('standby').then(() => setWithdraw(null))}
        />
      )}

      {/* 5. おすすめ */}
      <Recommendations key={`reco-${item.id}`} itemId={item.id} />

      {item.isMine ? (
        <SellerActionBar
          item={item}
          busy={busy}
          onOfferSeekers={() => {
            setSeekerOpen(true)
            window.setTimeout(() => document.getElementById('seeker-offer')?.scrollIntoView({ block: 'center', behavior: 'smooth' }), 50)
          }}
          onRelist={() => void changeStatus('listed')}
        />
      ) : (
        (item.status === 'listed' || item.status === 'sold') && (
          <BuyerActionBar item={item} usable={usable} myOffer={myOffer} onOffer={setMyOffer} />
        )
      )}
    </main>
  )
}

// 出品を取り下げる前の確認シート（PickupPromoCard の確認シートと同じ作り）。ピックアップ掲載中なら、それも終わることを書く。
function WithdrawSheet({ pickup, busy, onClose, onOk }: { pickup: boolean; busy: boolean; onClose: () => void; onOk: () => void }) {
  const sheetRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    sheetRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prevOverflow
    }
  }, [onClose])

  return createPortal(
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="閉じる" onClick={onClose} />
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby="withdraw-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="withdraw-sheet-title">出品を取り下げますか？</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body stack">
          <ul className="promo-points">
            <li>商品は非公開になり、ほかの人には見えなくなります。</li>
            {pickup && <li>ホームのピックアップへの掲載も終わります。</li>}
            <li>あとから「出品する」を押せば、もう一度出品できます。</li>
          </ul>
          <button type="button" className="btn primary block" disabled={busy} onClick={onOk}>
            {busy ? '取り下げています…' : '取り下げる'}
          </button>
          <button type="button" className="btn ghost block" disabled={busy} onClick={onClose}>
            やめておく
          </button>
        </div>
      </div>
    </div>,
    portalRoot(),
  )
}

// DM の入口。自分の商品：届いたメッセージがあれば「メッセージ（N）」。他人の商品：「出品者にメッセージ」
// （出品中か、自分が買った商品か、すでに始めたスレッドがあるときだけ。始めていればそのスレッドを開く）。
// 出品者の評価。まだ 1 件もないときは「良い 0・普通 0・悪い 0」と並べず、ひとことにする（0 が並ぶと不安に見えるため）
function SellerReviews({ r }: { r: { good: number; normal: number; bad: number } }) {
  const total = r.good + r.normal + r.bad
  if (total === 0) return <span className="seller-rev muted">まだ評価はありません</span>
  return (
    <span className="seller-rev">
      <span className="seller-rev-good">良い {r.good}</span>
      <span className="muted">
        {' '}・ 普通 {r.normal} ・ 悪い {r.bad}（{total}件）
      </span>
    </span>
  )
}

function DmButton({ item, threads }: { item: ItemDetail; threads: DmThread[] }) {
  const unread = threads.reduce((n, t) => n + t.unreadCount, 0)
  const badge = unread > 0 && (
    <span className="badge" aria-label={`未読 ${unread}件`}>
      {unread}
    </span>
  )
  if (item.isMine) {
    if (threads.length === 0) return null
    return (
      <Link to={`/messages?itemId=${item.id}`} className="btn ghost block">
        メッセージ（{threads.length}）{badge}
      </Link>
    )
  }
  const mine = threads.find((t) => t.myRole === 'buyer')
  if (mine) {
    return (
      <Link to={`/dm/${mine.id}`} className="btn ghost block">
        出品者とのメッセージ{badge}
      </Link>
    )
  }
  if (item.status !== 'listed' && !item.transactionId) return null
  return (
    <Link to={`/items/${item.id}/dm`} className="btn secondary block">
      出品者にメッセージ
    </Link>
  )
}

// 写真を横にスワイプして見る（scroll-snap）。左右のボタンでも動かせる。写真を押すと全画面（components/PhotoViewer。つまんで拡大できる）。
function Carousel({ urls }: { urls: string[] }) {
  const ref = useRef<HTMLDivElement>(null)
  const [index, setIndex] = useState(0)
  const [viewer, setViewer] = useState<number | null>(null) // 全画面で見ているとき、その写真の番号
  const viewedRef = useRef(0)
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
            <button
              type="button"
              className="slide-btn"
              aria-label={`写真 ${i + 1} を大きく見る`}
              onClick={() => {
                viewedRef.current = i
                setViewer(i)
              }}
            >
              <img src={u} alt={`商品写真 ${i + 1}`} />
            </button>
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
      {viewer !== null && (
        <PhotoViewer
          urls={urls}
          start={viewer}
          onIndexChange={(i) => {
            viewedRef.current = i
          }}
          onClose={() => {
            // 閉じたとき、詳細の写真も最後に見ていた位置にそろえる
            setViewer(null)
            requestAnimationFrame(() => ref.current?.scrollTo({ left: ref.current.clientWidth * viewedRef.current }))
          }}
        />
      )}
    </div>
  )
}

// 値下げ交渉の設定の表示。「〇円まで」の下限は出品者本人にだけ見せる（ほかの人には「相談できます」）。
function negotiationLabel(item: ItemDetail): string {
  if (item.priceNegotiation === 'none') return '受け付けない'
  if (item.isMine && item.priceNegotiationMin != null) return `${yen(item.priceNegotiationMin)}まで受け付ける`
  return '相談できます'
}
