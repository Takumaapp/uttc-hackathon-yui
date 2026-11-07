// 1 つの読み込み（成功・失敗・読み込み中）を持つ小さな道具。マイページの各ブロックが、別々に失敗できるように使う。
import { useEffect, useState } from 'react'

export type Loaded<T> = { status: 'loading' } | { status: 'error' } | { status: 'ok'; data: T }

export function useLoad<T>(load: () => Promise<T>, enabled = true): Loaded<T> {
  const [state, setState] = useState<Loaded<T>>({ status: 'loading' })
  useEffect(() => {
    if (!enabled) return
    let alive = true
    load().then(
      (data) => alive && setState({ status: 'ok', data }),
      () => alive && setState({ status: 'error' }),
    )
    return () => {
      alive = false
    }
    // load は毎回作り直されるので、最初の 1 回だけ読む
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [enabled])
  return state
}
