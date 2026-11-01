// 「探している人 ○人」のオレンジの札（商品カード・商品詳細・動画フィード・マイページ・ホームの上位 3 件・探してます）。
// 人数の言葉（「8人」「少数」）はサーバーが決める（3 人未満は「少数」。正確な人数・誰かは出さない）。いなければ何も出さない。
// 需要の見た目はアプリ全体で 1 つ：オレンジ（--hot 系）＋ 線の炎のアイコン ＋ 丸い札（docs/requirements.md「画面の見た目のきまり」）。
import { CountUp } from './CountUp'
import { FlameIcon } from './Icons'

type Props = {
  label: string | null | undefined
  variant?: 'card' | 'lg' | 'reel'
  /** 指を乗せたときの説明（省くと商品の札の説明） */
  hint?: string
  /** 出たときに数字を数え上げる（一覧のカードではうるさいので使わない） */
  countUp?: boolean
  /** 人数の前の言葉（省くと「探している人」。探してますでは「同じ条件を探している人」） */
  prefix?: string
}

const ITEM_HINT = '過去30日にこの商品の条件で探した・いいねした人の数（名前は出ません）'

export function DemandTag({ label, variant = 'card', hint = ITEM_HINT, countUp = false, prefix = '探している人' }: Props) {
  if (!label) return null
  return (
    <span className={`dem-tag ${variant}`} title={hint}>
      <FlameIcon size={variant === 'card' ? 13 : 15} />
      <span>
        {prefix} {countUp ? <CountUp value={label} /> : label}
      </span>
    </span>
  )
}
