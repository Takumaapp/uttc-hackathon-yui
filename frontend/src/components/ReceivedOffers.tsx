// 出品者の「届いた交渉」：買い手の提案を承認か、お断りする。
// 商品詳細（itemId を渡す。その商品の分だけ）とマイページ・「届いた交渉」の画面（全部の商品）で使う。
// 買い手の名前はここ（提案の画面）では見える。通知には出さない（DM と同じ）。
import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { celebrate } from '../lib/celebrate'
import { EmptyState } from './EmptyState'
import { MailIcon } from './Icons'
import { yen } from '../lib/labels'
import { answerOffer, discountLabel, fetchReceivedOffers, OFFER_VALID_HOURS, remainingLabel, type Offer } from '../lib/offers'

type Props = {
  /** 渡すと、その商品への提案だけ */
  itemId?: string
  /** 先頭から何件まで出すか（マイページ用）。省略すると全部 */
  limit?: number
  /** 提案がないとき、何も出さずに消える（商品詳細・マイページ）。false なら「ありません」と出す */
  hideWhenEmpty?: boolean
  /** 見出し（なければ出さない） */
  heading?: string
  /** 「すべて見る」のリンク先（マイページ用） */
  moreTo?: string
}

export function ReceivedOffers({ itemId, limit, hideWhenEmpty = false, heading, moreTo }: Props) {
  const [offers, setOffers] = useState<Offer[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)

  const load = useCallback(() => {
    fetchReceivedOffers(itemId).then(
      (list) => {
        setOffers(list)
        setError(null)
      },
      (err: unknown) => setError(err instanceof Error ? err.message : '読み込めませんでした。'),
    )
  }, [itemId])

  useEffect(() => {
    load()
  }, [load])

  async function answer(o: Offer, a: 'approve' | 'decline') {
    setBusyId(o.id)
    setError(null)
    try {
      const updated = await answerOffer(o.id, a)
      setOffers((prev) => prev?.map((x) => (x.id === o.id ? updated : x)) ?? prev)
      if (a === 'approve') celebrate(`承認しました！${yen(updated.price)}で買えるようになりました`)
    } catch (err) {
      setError(err instanceof Error ? err.message : '返事を送れませんでした。')
      load() // 先に誰かが返事をしていた・売り切れたときなど、いまの状態に合わせる
    } finally {
      setBusyId(null)
    }
  }

  if (offers === null) {
    return error ? <p className="error">{error}</p> : hideWhenEmpty ? null : <p className="muted">読み込み中…</p>
  }
  // 返事待ちが先（サーバーが並べる）。承認済みは「返事済み」として下に出る
  const shown = limit ? offers.slice(0, limit) : offers
  if (shown.length === 0) {
    if (hideWhenEmpty) return null
    // 空の状態：次にやること（需要チェック）を 1 つ見せる
    return (
      <EmptyState
        icon={<MailIcon size={28} />}
        title="まだ交渉は届いていません"
        text="持っている服を撮ると、探している人の数がわかります。出品すると、値下げの交渉が届きます。"
        actionTo="/check"
        actionLabel="撮るだけ需要チェック"
      />
    )
  }
  const pending = offers.filter((o) => o.status === 'pending').length

  return (
    <section className="stack-s" aria-label="届いた交渉">
      {heading && (
        <div className="sec-row">
          <h2 className="sec-h">
            {heading}
            {pending > 0 && <span className="offer-count">{pending}</span>}
          </h2>
          {moreTo && offers.length > shown.length && (
            <Link to={moreTo} className="sec-link">
              すべて見る
            </Link>
          )}
        </div>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <ul className="offer-list">
        {shown.map((o) => (
          <li key={o.id} className={`offer-row ${o.status}`}>
            <div className="offer-row-top">
              {!itemId && (
                <Link to={`/items/${o.itemId}`} className="offer-thumb" aria-label={`${o.itemTitle}を見る`}>
                  {o.thumbnailUrl ? <img src={o.thumbnailUrl} alt="" /> : null}
                </Link>
              )}
              <div className="offer-row-main">
                {!itemId && (
                  <Link to={`/items/${o.itemId}`} className="offer-row-title">
                    {o.itemTitle}
                  </Link>
                )}
                <p className="offer-row-price">
                  <b>{yen(o.price)}</b>
                  <span className="offer-row-was">出品価格 {yen(o.listingPrice)}</span>
                </p>
                <p className="muted small">
                  {o.buyer?.displayName ?? '購入希望の方'}さん ・ {discountLabel(o.price, o.listingPrice)}
                </p>
              </div>
            </div>
            {o.message && <p className="offer-row-msg">「{o.message}」</p>}
            {o.status === 'pending' ? (
              <div className="offer-actions">
                <button type="button" className="btn primary" disabled={busyId === o.id} onClick={() => void answer(o, 'approve')}>
                  承認
                </button>
                <button type="button" className="btn secondary" disabled={busyId === o.id} onClick={() => void answer(o, 'decline')}>
                  お断り
                </button>
              </div>
            ) : (
              <p className={`offer-result ${o.status}`}>
                {o.status === 'approved' && `承認しました（${remainingLabel(o.expiresAt)}・${yen(o.price)}で買えます）`}
                {o.status === 'declined' && 'お断りしました'}
                {o.status === 'expired' && '期限が過ぎました'}
              </p>
            )}
          </li>
        ))}
      </ul>
      <p className="note">承認すると、その人だけが{OFFER_VALID_HOURS}時間、提案の金額で買えます。ほかの人は元の価格のままです。</p>
    </section>
  )
}
