// 取引の 4 段階（支払い → 発送 → 受け取り → 評価・完了）の進み具合の線。マイページの「取引中」と取引画面の上で使う。
// 済んだ段階は紺の塗り（✓）、いまの段階は紺の輪、これからは灰色。
import { txStepIndex, txStepLabels } from '../lib/mypage'
import type { TransactionStatus } from '../lib/types'

export function TxProgress({ status }: { status: TransactionStatus }) {
  const now = txStepIndex(status)
  return (
    <ol className="txp" aria-label={`取引の進み具合：${now >= 4 ? 'すべて完了' : `いまは「${txStepLabels[now]}」`}`}>
      {txStepLabels.map((label, i) => (
        <li key={label} className={i < now ? 'done' : i === now ? 'now' : ''} aria-current={i === now ? 'step' : undefined}>
          <span className="txp-dot" aria-hidden="true">
            {i < now ? '✓' : i + 1}
          </span>
          <span className="txp-l">{label}</span>
        </li>
      ))}
    </ol>
  )
}
