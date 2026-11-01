// 画面の上の見出し。back を付けると「戻る」ボタンが出る。right があれば右はしに置く（例：「すべて既読にする」）。
import type { ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'

export function PageHeader({ title, back, right }: { title: string; back?: boolean; right?: ReactNode }) {
  const navigate = useNavigate()
  return (
    <header className="topbar">
      {back && (
        <button type="button" className="icon-btn" onClick={() => navigate(-1)} aria-label="戻る">
          ‹
        </button>
      )}
      <h1>{title}</h1>
      {right && <div className="topbar-right">{right}</div>}
    </header>
  )
}
