// 「探している人 ○人」のオレンジの札（商品カード・商品詳細・動画フィード・マイページ）。
// 人数の言葉（「8人」「少数」）はサーバーが決める（3 人未満は「少数」。正確な人数・誰かは出さない）。いなければ何も出さない。
type Props = { label: string | null | undefined; variant?: 'card' | 'lg' | 'reel' }

export function DemandTag({ label, variant = 'card' }: Props) {
  if (!label) return null
  return (
    <span className={`dem-tag ${variant}`} title="過去30日にこの商品の条件で探した・いいねした人の数（名前は出ません）">
      <span aria-hidden="true">🔥</span> 探している人 {label}
    </span>
  )
}
