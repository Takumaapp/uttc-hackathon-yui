// 値が変わったときだけ、短いパルス（ふくらんで光る）の CSS クラスを返す。最初の表示では何も返さない。
// 同じクラスのままだとアニメーションがやり直されないので、変わるたびに 2 つのクラス（pulse-a / pulse-b）を交互に返す。
// 動きの弱め方（視差効果を減らす）は CSS の @media (prefers-reduced-motion) に書いてある。
import { useState } from 'react'

export function usePulse(value: unknown): string {
  const [prev, setPrev] = useState(value)
  const [n, setN] = useState(0)
  if (value !== prev) {
    // 描画の途中で「前の値」を更新する（React が勧める書き方。同じ描画のうちにやり直される）
    setPrev(value)
    setN(n + 1)
  }
  if (n === 0) return ''
  return n % 2 === 1 ? 'pulse-a' : 'pulse-b'
}
