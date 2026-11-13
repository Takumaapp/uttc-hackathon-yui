// 「探してます」投稿のカード（ホットの「探してます」・マイページの「自分の探してます」）。
// 書いた人の名前は出さない（API も返さない）。出すのは 条件・予算・ひとこと・「○日前」・同じ条件を探している人。
// 「持っている → 出品する」で、投稿の条件を入れた出品フォームへ。自分の投稿では代わりに「閉じる」。
import { Link } from 'react-router-dom'
import { yen } from '../lib/labels'
import { CondText } from './CondText'
import { daysAgo, daysLeft, wantedSellPath, type WantedPost } from '../lib/wanted'
import { DemandTag } from './DemandTag'

type Props = {
  post: WantedPost
  /** 自分の投稿を閉じる（マイページ）。渡さなければ閉じるボタンを出さない */
  onClose?: (post: WantedPost) => void
  closing?: boolean
}

const statusText: Record<WantedPost['status'], string> = { open: '受付中', closed: '閉じました', expired: '期限切れ' }

export function WantedCard({ post: p, onClose, closing }: Props) {
  const open = p.status === 'open'
  return (
    <article className={`wanted-card${open ? '' : ' done'}`}>
      <div className="wanted-top">
        <span className="wanted-eyebrow">探してます</span>
        <span className="wanted-time">
          {daysAgo(p.createdAt)}
          {p.mine && <> ・ {open ? daysLeft(p.expiresAt) : statusText[p.status]}</>}
        </span>
      </div>
      <h3 className="wanted-label"><CondText text={p.label} /></h3>
      <p className="wanted-budget">
        予算 <b>{p.budgetMax != null ? `〜${yen(p.budgetMax)}` : '指定なし'}</b>
      </p>
      {p.note && <p className="wanted-note">「{p.note}」</p>}
      <DemandTag showFew label={p.seekersLabel} prefix="同じ条件を探している人" hint="過去30日に同じ条件で探した人の数（この投稿も1人。名前は出ません）" />
      {p.mine ? (
        <div className="btn-row">
          <span className="you-chip">あなたの投稿</span>
          {open && onClose && (
            <button type="button" className="btn secondary sm" onClick={() => onClose(p)} disabled={closing}>
              {closing ? '閉じています…' : '見つかった・閉じる'}
            </button>
          )}
        </div>
      ) : (
        open && (
          <Link to={wantedSellPath(p)} className="btn primary sm block">
            持っている → 出品する
          </Link>
        )
      )}
    </article>
  )
}
