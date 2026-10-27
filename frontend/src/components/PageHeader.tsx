// 画面の上の見出し。back を付けると「戻る」ボタンが出る。
import { useNavigate } from 'react-router-dom'

export function PageHeader({ title, back }: { title: string; back?: boolean }) {
  const navigate = useNavigate()
  return (
    <header className="topbar">
      {back && (
        <button type="button" className="icon-btn" onClick={() => navigate(-1)} aria-label="戻る">
          ‹
        </button>
      )}
      <h1>{title}</h1>
    </header>
  )
}
