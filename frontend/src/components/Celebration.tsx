// celebrate(...) の一言と紙吹雪を、画面の上のほうに 3 秒だけ出す（押せるものをふさがない）。
// 「視差効果を減らす」の人には、紙吹雪は出さず一言だけ。
import { useEffect, useState } from 'react'
import { onCelebrate } from '../lib/celebrate'

const COLORS = ['var(--accent)', 'var(--hot)', 'var(--accent-ink)', 'var(--hot-ink)']
const PIECES = 22

function reduced(): boolean {
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  } catch {
    return false
  }
}

export function Celebration() {
  const [state, setState] = useState<{ message: string; n: number } | null>(null)
  useEffect(() => {
    let timer: number | undefined
    let n = 0
    const off = onCelebrate((message) => {
      n += 1
      setState({ message, n })
      window.clearTimeout(timer)
      timer = window.setTimeout(() => setState(null), 3200)
    })
    return () => {
      off()
      window.clearTimeout(timer)
    }
  }, [])

  return (
    <div className="celebrate" role="status" aria-live="polite">
      {state && (
        <div key={state.n} className="celebrate-in">
          {!reduced() && (
            <div className="confetti" aria-hidden="true">
              {Array.from({ length: PIECES }, (_, i) => {
                // 角度・距離・色は並びから決める（毎回同じ形で、乱数に頼らない）
                const angle = (i / PIECES) * 360 + (i % 2) * 8
                const dist = 70 + ((i * 37) % 60)
                return (
                  <i
                    key={i}
                    style={
                      {
                        '--dx': `${Math.round(Math.cos((angle * Math.PI) / 180) * dist)}px`,
                        '--dy': `${Math.round(Math.sin((angle * Math.PI) / 180) * dist)}px`,
                        '--rot': `${(i * 67) % 360}deg`,
                        background: COLORS[i % COLORS.length],
                      } as React.CSSProperties
                    }
                  />
                )
              })}
            </div>
          )}
          <p className="celebrate-msg">{state.message}</p>
        </div>
      )}
    </div>
  )
}
