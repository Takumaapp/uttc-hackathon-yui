// 商品写真の全画面ビューア（商品詳細の写真を押すと開く）。黒い背景の上で：
//   ・ふたつの指でつまんで拡大（1〜4 倍）。拡大中は指でずらす。2 回すばやく押すと 2 倍 ⇄ もとに戻す
//   ・拡大していないときは、左右にスワイプで前後の写真へ。下にスワイプ・✕・Esc で閉じる
//   ・ブラウザの「戻る」でも閉じる（開くときに履歴を 1 つ足す。react-router の状態を壊さないよう、今の state を引き継ぐ）
// 開いている間は後ろの画面を動かさない。閉じたら、押した場所にフォーカスを戻す。
// 動きは pointer events だけで作る（ライブラリなし）。動画は写真ではないので、ここには入れない。
import { useCallback, useEffect, useRef, useState, type PointerEvent as RPointerEvent } from 'react'

const MAX_SCALE = 4
const DOUBLE_TAP_MS = 300

type Pt = { x: number; y: number }
type View = { s: number; x: number; y: number } // 拡大率とずれ（中心から）

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

export function PhotoViewer({
  urls,
  start,
  onIndexChange,
  onClose,
}: {
  urls: string[]
  start: number
  /** 見ている写真が変わったとき（閉じたあと、詳細の写真を同じ位置にそろえるため） */
  onIndexChange: (i: number) => void
  onClose: () => void
}) {
  const [index, setIndex] = useState(start)
  const [view, setView] = useState<View>({ s: 1, x: 0, y: 0 })
  const [drag, setDrag] = useState<Pt>({ x: 0, y: 0 }) // 指に合わせて動かす分（拡大していないとき）
  const [dragging, setDragging] = useState(false)
  const dialogRef = useRef<HTMLDivElement>(null)
  const stageRef = useRef<HTMLDivElement>(null)
  const closeBtn = useRef<HTMLButtonElement>(null)
  const closing = useRef(false)
  const onCloseRef = useRef(onClose) // 親が毎回つくり直しても、下の effect をやり直さない
  useEffect(() => {
    onCloseRef.current = onClose
  })

  // 指の状態（再描画いらないので ref）
  const ptrs = useRef(new Map<number, Pt>())
  const g = useRef({
    mode: 'none' as 'none' | 'pinch' | 'pan' | 'swipe-h' | 'swipe-v' | 'undecided',
    start: { x: 0, y: 0, t: 0 },
    base: { s: 1, x: 0, y: 0 },
    d0: 1,
    mid0: { x: 0, y: 0 },
    moved: 0,
    lastTap: { t: 0, x: 0, y: 0 },
  })
  const viewRef = useRef(view)
  useEffect(() => {
    viewRef.current = view
  })

  const size = () => {
    const r = stageRef.current?.getBoundingClientRect()
    return { w: r?.width ?? 1, h: r?.height ?? 1, l: r?.left ?? 0, t: r?.top ?? 0 }
  }
  // 拡大したとき、写真の端より先へはずらせない
  const limit = useCallback((v: View): View => {
    const { w, h } = size()
    const mx = ((v.s - 1) * w) / 2
    const my = ((v.s - 1) * h) / 2
    return { s: v.s, x: clamp(v.x, -mx, mx), y: clamp(v.y, -my, my) }
  }, [])

  const go = useCallback(
    (i: number) => {
      if (i < 0 || i > urls.length - 1) return
      setIndex(i)
      setView({ s: 1, x: 0, y: 0 })
      onIndexChange(i)
    },
    [urls.length, onIndexChange],
  )

  // 閉じる：履歴を足していたら「戻る」で閉じる（popstate で onClose）。なければそのまま閉じる
  const close = useCallback(() => {
    if (closing.current) return
    if ((window.history.state as { photoViewer?: boolean } | null)?.photoViewer) window.history.back()
    else {
      closing.current = true
      onCloseRef.current()
    }
  }, [])

  // 開いている間：履歴を足す・「戻る」で閉じる・後ろを動かさない・フォーカスを入れて、閉じたら戻す
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null
    if (!(window.history.state as { photoViewer?: boolean } | null)?.photoViewer) {
      window.history.pushState({ ...(window.history.state as object | null), photoViewer: true }, '')
    }
    const onPop = () => {
      closing.current = true
      onCloseRef.current()
    }
    window.addEventListener('popstate', onPop)
    const body = document.body
    const prev = body.style.overflow
    body.style.overflow = 'hidden'
    closeBtn.current?.focus()
    return () => {
      window.removeEventListener('popstate', onPop)
      body.style.overflow = prev
      opener?.focus?.()
    }
  }, [])

  // キーボード：Esc で閉じる・左右で前後・Tab はこの中だけで回す
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if (e.key === 'Escape') close()
      else if (e.key === 'ArrowLeft') go(index - 1)
      else if (e.key === 'ArrowRight') go(index + 1)
      else if (e.key === 'Tab') {
        const els = dialogRef.current?.querySelectorAll<HTMLElement>('button:not(:disabled)')
        if (!els || els.length === 0) return
        const first = els[0]
        const last = els[els.length - 1]
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault()
          last.focus()
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault()
          first.focus()
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [close, go, index])

  function beginSingle(p: Pt) {
    const s = g.current
    s.start = { x: p.x, y: p.y, t: Date.now() }
    s.base = { ...viewRef.current }
    s.moved = 0
    s.mode = viewRef.current.s > 1 ? 'pan' : 'undecided'
  }

  function onDown(e: RPointerEvent<HTMLDivElement>) {
    e.currentTarget.setPointerCapture(e.pointerId)
    ptrs.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    setDragging(true)
    const s = g.current
    if (ptrs.current.size === 2) {
      const [a, b] = [...ptrs.current.values()]
      s.mode = 'pinch'
      s.d0 = Math.hypot(a.x - b.x, a.y - b.y) || 1
      s.mid0 = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
      s.base = { ...viewRef.current }
      setDrag({ x: 0, y: 0 })
    } else if (ptrs.current.size === 1) {
      beginSingle({ x: e.clientX, y: e.clientY })
    }
  }

  function onMove(e: RPointerEvent<HTMLDivElement>) {
    if (!ptrs.current.has(e.pointerId)) return
    ptrs.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    const s = g.current
    const { w, h, l, t } = size()
    if (s.mode === 'pinch' && ptrs.current.size >= 2) {
      const [a, b] = [...ptrs.current.values()]
      const d = Math.hypot(a.x - b.x, a.y - b.y)
      const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
      const ns = clamp(s.base.s * (d / s.d0), 1, MAX_SCALE)
      // つまんだ中心の下にある点が、そのまま中心の下に残るように
      const cx = l + w / 2
      const cy = t + h / 2
      const px = (s.mid0.x - cx - s.base.x) / s.base.s
      const py = (s.mid0.y - cy - s.base.y) / s.base.s
      setView(limit({ s: ns, x: mid.x - cx - px * ns, y: mid.y - cy - py * ns }))
      return
    }
    if (ptrs.current.size !== 1) return
    const dx = e.clientX - s.start.x
    const dy = e.clientY - s.start.y
    s.moved = Math.max(s.moved, Math.hypot(dx, dy))
    if (s.mode === 'pan') {
      setView(limit({ s: s.base.s, x: s.base.x + dx, y: s.base.y + dy }))
    } else if (s.mode === 'undecided' && s.moved > 8) {
      s.mode = Math.abs(dy) > Math.abs(dx) && dy > 0 ? 'swipe-v' : Math.abs(dx) >= Math.abs(dy) ? 'swipe-h' : 'none'
    }
    if (s.mode === 'swipe-h') {
      // いちばん端では、引っぱっても少ししか動かさない
      const edge = (dx > 0 && index === 0) || (dx < 0 && index === urls.length - 1)
      setDrag({ x: edge ? dx / 4 : dx, y: 0 })
    } else if (s.mode === 'swipe-v') {
      setDrag({ x: 0, y: Math.max(0, dy) })
    }
  }

  function onUp(e: RPointerEvent<HTMLDivElement>) {
    if (!ptrs.current.has(e.pointerId)) return
    const p = ptrs.current.get(e.pointerId) as Pt
    ptrs.current.delete(e.pointerId)
    const s = g.current
    const { w, l, t, h } = size()

    if (s.mode === 'pinch') {
      if (viewRef.current.s < 1.05) setView({ s: 1, x: 0, y: 0 })
      // 片方の指が残っていれば、そこから「ずらす」を続ける
      const rest = [...ptrs.current.values()][0]
      if (rest) beginSingle(rest)
      else s.mode = 'none'
      if (ptrs.current.size === 0) setDragging(false)
      return
    }

    const dx = p.x - s.start.x
    const dy = p.y - s.start.y
    const dt = Date.now() - s.start.t
    const mode = s.mode
    s.mode = 'none'
    setDragging(false)

    if (mode === 'swipe-h') {
      setDrag({ x: 0, y: 0 })
      const fast = Math.abs(dx) / Math.max(dt, 1) > 0.5
      if (Math.abs(dx) > w * 0.2 || (fast && Math.abs(dx) > 30)) go(index + (dx < 0 ? 1 : -1))
      return
    }
    if (mode === 'swipe-v') {
      if (dy > 100 || (dy > 40 && dy / Math.max(dt, 1) > 0.6)) close()
      else setDrag({ x: 0, y: 0 })
      return
    }
    setDrag({ x: 0, y: 0 })

    // ほとんど動かさず離した = 押した。2 回すばやく押したら 2 倍 ⇄ もとに戻す
    if (s.moved < 10 && dt < 300) {
      const now = Date.now()
      const lt = s.lastTap
      if (now - lt.t < DOUBLE_TAP_MS && Math.hypot(p.x - lt.x, p.y - lt.y) < 30) {
        if (viewRef.current.s > 1) setView({ s: 1, x: 0, y: 0 })
        else {
          const cx = l + w / 2
          const cy = t + h / 2
          setView(limit({ s: 2, x: -(p.x - cx), y: -(p.y - cy) }))
        }
        s.lastTap = { t: 0, x: 0, y: 0 }
      } else {
        s.lastTap = { t: now, x: p.x, y: p.y }
      }
    }
  }

  // パソコン：ホイールで拡大・縮小（中心をそのまま）
  function onWheel(e: React.WheelEvent<HTMLDivElement>) {
    const cur = viewRef.current
    const ns = clamp(cur.s * (e.deltaY < 0 ? 1.15 : 1 / 1.15), 1, MAX_SCALE)
    setView(ns <= 1.02 ? { s: 1, x: 0, y: 0 } : limit({ s: ns, x: (cur.x * ns) / cur.s, y: (cur.y * ns) / cur.s }))
  }

  const fade = Math.max(0.35, 1 - drag.y / 400) // 下へ引くほど背景がうすくなる
  return (
    <div
      className="pv"
      role="dialog"
      aria-modal="true"
      aria-label={`写真を大きく見る（${index + 1} / ${urls.length}）`}
      ref={dialogRef}
      style={{ background: `rgba(0, 0, 0, ${fade})` }}
    >
      <div className="pv-top">
        <span className="pv-count" aria-live="polite">
          {index + 1} / {urls.length}
        </span>
        <button type="button" className="pv-btn" ref={closeBtn} onClick={close} aria-label="閉じる">
          ✕
        </button>
      </div>
      <div
        className="pv-stage"
        ref={stageRef}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
        onWheel={onWheel}
      >
        <div
          className={`pv-strip${dragging ? ' dragging' : ''}`}
          style={{ transform: `translate3d(calc(${-index * 100}% + ${drag.x}px), ${drag.y}px, 0)` }}
        >
          {urls.map((u, i) => (
            <div key={u} className="pv-slide" aria-hidden={i !== index}>
              <img
                src={u}
                alt={`商品写真 ${i + 1}`}
                draggable={false}
                style={
                  i === index
                    ? { transform: `translate3d(${view.x}px, ${view.y}px, 0) scale(${view.s})` }
                    : undefined
                }
              />
            </div>
          ))}
        </div>
      </div>
      {urls.length > 1 && (
        <>
          <button type="button" className="pv-btn pv-nav prev" onClick={() => go(index - 1)} disabled={index === 0} aria-label="前の写真">
            ‹
          </button>
          <button
            type="button"
            className="pv-btn pv-nav next"
            onClick={() => go(index + 1)}
            disabled={index === urls.length - 1}
            aria-label="次の写真"
          >
            ›
          </button>
        </>
      )}
      <p className="pv-hint">
        {view.s > 1 ? 'ダブルタップでもとにもどす' : 'ふたつの指で拡大 ・ 下にスワイプで閉じる'}
      </p>
    </div>
  )
}
