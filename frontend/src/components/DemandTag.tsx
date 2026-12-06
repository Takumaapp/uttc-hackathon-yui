// 「探している人 ○人」のオレンジの札（商品カード・商品詳細・動画フィード・マイページ・ホームの上位 3 件・探してます）。
// 人数の言葉（「8人」「少数」）はサーバーが決める（3 人未満は「少数」。正確な人数・誰かは出さない）。いなければ何も出さない。
// 「少数」は買う人には「人気がない」と見えて逆効果なので、ふだんは出さない。売る人向けの画面（ホット・出品の分析など）だけ showFew で出す（オーナー決定 2026-11-02）。
// 需要の見た目はアプリ全体で 1 つ：オレンジ（--hot 系）＋ 線の炎のアイコン ＋ 丸い札（docs/requirements.md「画面の見た目のきまり」）。
import { usePulse } from '../lib/usePulse'
import { CountUp, HERO_COUNT_MS } from './CountUp'
import { FlameIcon } from './Icons'

type Props = {
  label: string | null | undefined
  variant?: 'card' | 'lg' | 'reel' | 'hero'
  /** 指を乗せたときの説明（省くと商品の札の説明） */
  hint?: string
  /** 出たときに数字を数え上げる（一覧のカードではうるさいので使わない） */
  countUp?: boolean
  /** 人数の前の言葉（省くと「探している人」。探してますでは「同じ条件を探している人」） */
  prefix?: string
  /** 「少数」（1〜2人）も出す。売る人向けの画面だけで使う */
  showFew?: boolean
  /** 札の右に足すもの（商品詳細の「ライブ」の点など） */
  extra?: React.ReactNode
}

const ITEM_HINT = '過去30日にこの商品の条件で探した・いいねした人の数（名前は出ません）'

export function DemandTag({ label, variant = 'card', hint = ITEM_HINT, countUp = false, prefix = '探している人', showFew = false, extra }: Props) {
  const pulse = usePulse(label) // 人数が変わったとき（ライブ更新）だけ、ぱっと光る
  if (!label || (label === '少数' && !showFew)) return null
  return (
    <span className={`dem-tag ${variant} ${pulse}`.trim()} title={hint}>
      <FlameIcon size={variant === 'card' ? 13 : variant === 'hero' ? 18 : 15} />
      <span>
        {prefix}{' '}
        <span className="dem-tag-n">
          <CountUp value={label} mount={countUp} ms={variant === 'hero' ? HERO_COUNT_MS : undefined} />
        </span>
      </span>
      {extra}
    </span>
  )
}
