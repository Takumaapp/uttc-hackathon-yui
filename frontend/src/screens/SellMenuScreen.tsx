// ＋出品：出品のしかたを選ぶ（動画でしゃべって出品 / 写真で出品）。
// ホット・ジャンルの「この条件で出品する」から来たときは URL にジャンルの条件（category など）が付いているので、
// 一番上に「撮るだけ需要チェック」（出品しなくても、持っている服を探している人がわかる。/check）。
// 「このジャンルを出品します」と見せ、選んだ出品のしかたにそのまま条件を引き継ぐ（requirements.md「動画か写真かを選べる」）。
import { Link, useSearchParams } from 'react-router-dom'
import { CameraIcon, FlameIcon, VideoIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'

export function SellMenuScreen() {
  const [sp] = useSearchParams()
  const query = sp.toString()
  const keep = sp.has('category') // ホットから来た
  const suffix = query ? `?${query}` : ''
  const from = sp.get('from')
  return (
    <main className="screen tabbed">
      <PageHeader title={keep ? '出品方法を選ぶ' : '出品'} back={keep} />
      {keep && (
        <p className="ai-note">
          <FlameIcon size={16} />
          <span>{from ? `「${from}」` : 'このジャンル'}を出品します。出品のしかたを選んでください。</span>
        </p>
      )}
      {!keep && (
        <Link to="/check" className="opt check-card">
          <span className="check-ic" aria-hidden="true">
            <FlameIcon size={26} />
          </span>
          <span>
            <span className="opt-t">
              撮るだけ需要チェック<span className="opt-badge hot">出品しなくてOK</span>
            </span>
            <span className="opt-s">持っている服を撮るだけで、その服を探している人が何人いるかがわかります。</span>
          </span>
        </Link>
      )}
      <div className="opts">
        <Link to={`/sell/video${suffix}`} className="opt feature">
          <span className="oi" aria-hidden="true">
            <VideoIcon size={26} />
          </span>
          <span>
            <span className="opt-t">
              動画でしゃべって出品<span className="opt-badge">おすすめ</span>
            </span>
            <span className="opt-s">30秒ほど話しながら撮るだけ。AIがタイトル・説明・状態・合う身長の目安まで入力します。</span>
          </span>
        </Link>
        <Link to={`/sell/photo${suffix}`} className="opt">
          <span className="oi" aria-hidden="true">
            <CameraIcon size={26} />
          </span>
          <span>
            <span className="opt-t">写真で出品</span>
            <span className="opt-s">いつもの写真出品。写真からAIが下書きします。</span>
          </span>
        </Link>
      </div>
    </main>
  )
}
