// 画面の部品を読み込んでいる間に出す、軽い「形だけの箱」（見出しの棒 + カード 3 枚。components/Skeleton.tsx）。
// 速く読み込めたときにチラッと出ないよう、150ms 待ってから出す。
import { useEffect, useState } from 'react'
import { SkeletonScreen } from './Skeleton'

export function LazyFallback() {
  const [show, setShow] = useState(false)
  useEffect(() => {
    const id = setTimeout(() => setShow(true), 150)
    return () => clearTimeout(id)
  }, [])
  if (!show) return null
  return (
    <main className="screen tabbed">
      <SkeletonScreen />
    </main>
  )
}
