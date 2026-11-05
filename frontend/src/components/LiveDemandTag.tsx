// DemandTag のライブ版：商品の「探している人」を WebSocket で受けて、変わったら光って数え上げる（lib/live.ts）。
// つながらなければ、渡された label（REST の値）のまま。「少数」を出すかどうかは DemandTag（showFew）のきまりのまま。
import { useLiveLabel } from '../lib/live'
import { DemandTag } from './DemandTag'

type Props = Omit<React.ComponentProps<typeof DemandTag>, 'label'> & {
  itemId: string
  label: string | null | undefined
  /** false ならライブにしない（人数を持っていない一覧など） */
  live?: boolean
}

export function LiveDemandTag({ itemId, label, live = true, ...rest }: Props) {
  const current = useLiveLabel(itemId, label, live)
  return <DemandTag label={current} {...rest} />
}
