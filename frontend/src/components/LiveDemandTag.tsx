// DemandTag のライブ版：商品の「探している人」を WebSocket で受けて、変わったら光って数え上げる（lib/live.ts）。
// つながらなければ、渡された label（REST の値）のまま。「少数」を出すかどうかは DemandTag（showFew）のきまりのまま。
import { useLiveConnected, useLiveLabel } from '../lib/live'
import { DemandTag } from './DemandTag'
import { LiveDot } from './LiveDot'

type Props = Omit<React.ComponentProps<typeof DemandTag>, 'label'> & {
  itemId: string
  label: string | null | undefined
  /** false ならライブにしない（人数を持っていない一覧など） */
  live?: boolean
  /** つながっているときだけ、札の右に「● ライブ」を出す（商品詳細） */
  liveDot?: boolean
}

export function LiveDemandTag({ itemId, label, live = true, liveDot = false, ...rest }: Props) {
  const current = useLiveLabel(itemId, label, live)
  const connected = useLiveConnected()
  return <DemandTag label={current} extra={liveDot && live && connected ? <LiveDot /> : undefined} {...rest} />
}
