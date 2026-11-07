// マイページの「取引中」：まだ終わっていない取引（買い手・出品者のどちらも）を 1 件 1 枚のカードで。
// 4 段階の線（TxProgress）で「いまどこか」を見せ、自分の番なら大きな「次にやること」ボタン（取引画面へ）を出す。
import { Link } from 'react-router-dom'
import { yen } from '../lib/labels'
import { isMyTurn, nextActionLabel, waitingText } from '../lib/mypage'
import type { Loaded } from '../lib/useLoad'
import type { Transaction } from '../lib/types'
import { TxProgress } from './TxProgress'

type Props = { buyer: Loaded<Transaction[]>; seller: Loaded<Transaction[]> }

export function MyInProgress({ buyer, seller }: Props) {
  const loading = buyer.status === 'loading' || seller.status === 'loading'
  const failed = buyer.status === 'error' || seller.status === 'error'
  const list = [...(buyer.status === 'ok' ? buyer.data : []), ...(seller.status === 'ok' ? seller.data : [])]
    .filter((t) => t.status !== 'completed')
    .sort((a, b) => Number(isMyTurn(b.nextAction)) - Number(isMyTurn(a.nextAction)) || b.purchasedAt.localeCompare(a.purchasedAt))

  return (
    <section className="stack-s" aria-label="取引中">
      <div className="sec-row">
        <h2 className="sec-h">取引中{list.length > 0 && <span className="cnt-chip">{list.length}</span>}</h2>
      </div>
      {loading && list.length === 0 && (
        <div className="card txc" aria-busy="true">
          <span className="skel skel-line" style={{ width: '60%' }} />
          <span className="skel skel-line" style={{ width: '100%', height: 28 }} />
          <span className="skel skel-line" style={{ width: '100%', height: 48 }} />
        </div>
      )}
      {failed && <p className="muted small">取引の一部を読み込めませんでした。</p>}
      {!loading && list.length === 0 && !failed && <p className="muted txc-empty">いま進行中の取引はありません。商品が売れる・買うと、ここに出ます。</p>}
      {list.map((t) => {
        const label = nextActionLabel(t)
        const turn = isMyTurn(t.nextAction)
        return (
          <article key={t.id} className="card txc">
            <Link to={`/transactions/${t.id}`} className="txc-head">
              <span className="mini-ph">{t.item.thumbnailUrl ? <img src={t.item.thumbnailUrl} alt="" /> : null}</span>
              <span className="mini-main">
                <span className="mini-t">{t.item.title}</span>
                <span className="mini-p">
                  {yen(t.price)} ・ {t.myRole === 'seller' ? '売った' : '買った'}
                </span>
              </span>
            </Link>
            <TxProgress status={t.status} />
            {label ? (
              <Link to={`/transactions/${t.id}`} className={`btn block txc-btn ${turn ? 'primary' : 'secondary'}`}>
                <span className="txc-next">次にやること</span>
                {label}
              </Link>
            ) : (
              <p className="txc-wait">{waitingText(t.nextAction)}</p>
            )}
          </article>
        )
      })}
    </section>
  )
}
