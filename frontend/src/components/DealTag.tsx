// 「○%お得」のオレンジの札（商品カードの写真の左上・商品詳細の価格のよこ）。
// ○ はサーバーが決める（新品参考価格より安いときだけ入る。安くなければ何も出さない。docs/requirements.md「新品参考価格」）。
type Props = {
  percent: number | null | undefined
  variant?: 'card' | 'lg'
}

export function DealTag({ percent, variant = 'card' }: Props) {
  if (percent == null || percent <= 0) return null
  return (
    <span className={`deal-tag ${variant}`} title="新品の参考価格（AI調べ・目安）と比べた安さです">
      {percent}%お得
    </span>
  )
}
