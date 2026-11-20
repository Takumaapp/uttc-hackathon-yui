// 動画フィードの「コメント」：下からせり上がるシートで、公開の「質問・コメント」を出す（docs/wireframe の openComments）。
// 中身は商品詳細と同じ CommentPanel。出品者だけに聞きたいときのために、DM への入口も残す。
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { portalRoot } from '../lib/phoneFrame'
import { Link } from 'react-router-dom'
import { CommentPanel } from './CommentPanel'

type Props = {
  itemId: string
  onClose: () => void
  /** 数が変わったら知らせる（フィードの「コメント」ボタンの数を合わせる） */
  onCount?: (n: number) => void
}

export function CommentSheet({ itemId, onClose, onCount }: Props) {
  const sheetRef = useRef<HTMLDivElement>(null)
  const [count, setCount] = useState<number | null>(null)
  const changed = useCallback(
    (n: number) => {
      setCount(n)
      onCount?.(n)
    },
    [onCount],
  )

  // 開いたらシートにフォーカス、Esc で閉じる、後ろの画面はスクロールさせない（FilterSheet と同じ）
  useEffect(() => {
    sheetRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prevOverflow
    }
  }, [onClose])

  // 動画フィードの重なり（z-index）に左右されないよう、body の直下に出す
  return createPortal(
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="質問・コメントを閉じる" onClick={onClose} />
      <div className="sheet cm-sheet" role="dialog" aria-modal="true" aria-labelledby="cm-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="cm-sheet-title">質問・コメント{count != null ? `（${count}）` : ''}</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body">
          {/* フィードには自分の出品は出ないので、見ている人はいつも出品者以外 */}
          <CommentPanel itemId={itemId} isMine={false} canPost source="feed" pageSize={20} onCount={changed} />
          <Link to={`/items/${itemId}/dm`} className="btn ghost block">
            出品者だけに聞く（非公開のメッセージ）
          </Link>
        </div>
      </div>
    </div>,
    portalRoot(),
  )
}
