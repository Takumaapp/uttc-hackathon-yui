// 空の状態の共通の部品：線のアイコン・見出し・1 行の説明・主なボタン 1 つ。
// 何もないときに文字だけを置かず、「次にやること」を 1 つ見せる（届いた交渉・お知らせ・メッセージ・出品の分析）。
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

export function EmptyState({
  icon,
  title,
  text,
  actionTo,
  actionLabel,
}: {
  icon: ReactNode
  title: string
  text?: string
  actionTo: string
  actionLabel: string
}) {
  return (
    <section className="empty-card">
      <span className="empty-ic" aria-hidden="true">
        {icon}
      </span>
      <h2 className="empty-t">{title}</h2>
      {text && <p className="muted small empty-x">{text}</p>}
      <Link to={actionTo} className="btn primary empty-act">
        {actionLabel}
      </Link>
    </section>
  )
}
