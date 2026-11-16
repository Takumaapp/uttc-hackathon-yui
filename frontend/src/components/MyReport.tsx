// マイページの一番上「あなたの需要レポート」。市場のアナリストの手元の紙のように、数字を並べる。
//   探している人：出品中の商品ごとの「探している人」の合計（GET /users/me/insights の totals.seekers。同じ人が 2 つの商品を探していれば 2 と数える。3 人未満は「少数」）
//   売上（今月）：今月に完了した売上の合計 ／ 売上金：GET /users/me/balance
//   クローゼットの推定価値（目安）：「持っていそうな物」の予算の中心の合計（GET /users/me/likely-items）
//   ひとこと：持っていそうな物のうち、先週より人数が伸びたジャンル → 出品へ
import { Link } from 'react-router-dom'
import { CondText } from './CondText'
import { sellPath } from '../lib/demand'
import { yen } from '../lib/labels'
import { closetValue, monthlySales, seekersChange, topChance } from '../lib/mypage'
import type { Loaded } from '../lib/useLoad'
import type { BalanceResponse, InsightsOverview, LikelyItemsResponse, Transaction } from '../lib/types'
import { CameraIcon, FlameIcon } from './Icons'

type Props = {
  insights: Loaded<InsightsOverview>
  balance: Loaded<BalanceResponse>
  sellerTx: Loaded<Transaction[]>
  likely: Loaded<LikelyItemsResponse>
  /** ゲストは売上・売上金を隠す */
  hideSales?: boolean
}

function Skel({ w = 60 }: { w?: number }) {
  return <span className="skel skel-line rep-skel" style={{ width: `${w}%` }} aria-hidden="true" />
}

function Unavailable() {
  return <span className="rep-na">読み込めませんでした</span>
}

export function MyReport({ insights, balance, sellerTx, likely, hideSales = false }: Props) {
  const seekers = insights.status === 'ok' ? insights.data.totals.seekers : null
  const change = seekers ? seekersChange(seekers) : null
  const hasListing = insights.status === 'ok' && (insights.data.items.length > 0 || seekers?.label != null)
  const closet = likely.status === 'ok' ? closetValue(likely.data) : null
  const chance = likely.status === 'ok' ? topChance(likely.data) : null

  return (
    <section className="report" aria-label="あなたの需要レポート">
      <h2 className="report-h">あなたの需要レポート</h2>

      {/* 出品がないときは「0」を大きく見せず、最初の一歩（撮るだけ需要チェック）を主なボタンにする */}
      {insights.status === 'ok' && !hasListing && (
        <div className="rep-cta">
          <span className="rep-cta-ic" aria-hidden="true">
            <CameraIcon size={24} />
          </span>
          <p className="rep-cta-t">持っている服を撮るだけで、探している人の数がわかります</p>
          <Link to="/check" className="btn primary block rep-cta-b">
            撮るだけ<wbr />需要チェック
          </Link>
        </div>
      )}
      <div className="rep-main" hidden={insights.status === 'ok' && !hasListing}>
        <p className="rep-label">あなたの出品を探している人</p>
        {insights.status === 'loading' && <Skel w={40} />}
        {insights.status === 'error' && <Unavailable />}
        {insights.status === 'ok' && hasListing && (
          <>
            <p className="rep-big">
              <FlameIcon size={22} />
              {seekers?.label ? (
                <b className="rep-num">{seekers.label === '少数' ? '少数' : seekers.count ?? seekers.label}</b>
              ) : (
                <b className="rep-num">0</b>
              )}
              {seekers?.label && seekers.label !== '少数' && <span className="rep-unit">人</span>}
              {change && <span className={`rep-chg ${change.cls}`}>{change.text}</span>}
            </p>
            <p className="rep-sub">
              {hasListing ? '出品中の商品ごとの人数の合計・先週比（同じ人が複数の商品を探していれば重ねて数えます）' : 'いま出品中の商品がありません。出品すると、探している人の数が出ます'}
            </p>
          </>
        )}
      </div>

      {!hideSales && (
        <div className="rep-grid">
          <div className="rep-cell">
            <p className="rep-label">売上（今月）</p>
            {sellerTx.status === 'loading' && <Skel />}
            {sellerTx.status === 'error' && <Unavailable />}
            {sellerTx.status === 'ok' && <p className="rep-val">{yen(monthlySales(sellerTx.data))}</p>}
          </div>
          <div className="rep-cell">
            <p className="rep-label">売上金残高</p>
            {balance.status === 'loading' && <Skel />}
            {balance.status === 'error' && <Unavailable />}
            {balance.status === 'ok' && <p className="rep-val">{yen(balance.data.balance)}</p>}
          </div>
        </div>
      )}

      {closet && (
        <p className="rep-closet">
          <span className="rep-label">クローゼットの推定価値（目安）</span>
          <b className="rep-val">{yen(closet.total)}</b>
          <span className="rep-sub">「持っていそうな物」{closet.count}ジャンルの、探している人の予算の中心の合計です。実際の価格ではありません</span>
        </p>
      )}
      {likely.status === 'loading' && <Skel w={80} />}

      {chance && (
        <Link to={sellPath(chance.genre)} className="rep-insight">
          <span>
            <b><CondText text={chance.genre.label} /></b>を探している人が先週より<b className="rep-pct">+{chance.percent}%</b>。出品のチャンスです
          </span>
          <span className="rep-go" aria-hidden="true">
            出品する ›
          </span>
        </Link>
      )}
      {/* 出品がないときは、上の大きなボタンが同じ役目なので出さない */}
      {!(insights.status === 'ok' && !hasListing) && (
        <Link to="/check" className="rep-check">
          <span>持っている服を撮って、<span className="nowrap">需要チェック</span></span>
          <span className="rep-go" aria-hidden="true">
            撮る ›
          </span>
        </Link>
      )}
    </section>
  )
}
