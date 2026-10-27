// 出品完了。
import { Link, useLocation, useParams } from 'react-router-dom'

export function SellDoneScreen() {
  const { itemId } = useParams()
  const standby = (useLocation().state as { status?: string } | null)?.status === 'standby'
  return (
    <main className="screen tabbed center">
      <section className="done stack">
        <span className="done-ic" aria-hidden="true">
          ✓
        </span>
        <h1>{standby ? 'スタンバイに登録しました' : '出品しました'}</h1>
        <p className="muted">
          {standby ? '探している人が増えたら出品してみましょう。' : '探している人に届くまで、少しお待ちください。'}
        </p>
        <Link to={`/items/${itemId}`} className="btn primary block">
          商品ページを見る
        </Link>
        <Link to="/sell" className="btn ghost block">
          続けて出品する
        </Link>
      </section>
    </main>
  )
}
