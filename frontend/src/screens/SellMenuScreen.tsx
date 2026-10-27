// ＋出品：出品のしかたを選ぶ。いまは「写真で出品」だけ。動画・スタンバイ専用の入口はあとの PR で。
import { Link } from 'react-router-dom'
import { PageHeader } from '../components/PageHeader'

export function SellMenuScreen() {
  return (
    <main className="screen tabbed">
      <PageHeader title="出品" />
      <div className="opts">
        <Link to="/sell/photo" className="opt">
          <span className="oi" aria-hidden="true">
            📷
          </span>
          <span>
            <span className="opt-t">写真で出品</span>
            <span className="opt-s">写真を選んで、商品の情報を入れて出品します。</span>
          </span>
        </Link>
        <div className="opt disabled" aria-disabled="true">
          <span className="oi" aria-hidden="true">
            🎥
          </span>
          <span>
            <span className="opt-t">動画でしゃべって出品（準備中）</span>
            <span className="opt-s">話しながら撮るだけで、AIが下書きします。</span>
          </span>
        </div>
      </div>
      <p className="muted">「写真で出品」の画面から、出品せずにスタンバイ（持ち物として登録だけ）にもできます。</p>
    </main>
  )
}
