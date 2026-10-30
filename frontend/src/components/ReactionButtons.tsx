// いいね（♡ と数）・保存（しおり）のボタン。一覧のカードでは小さく、商品詳細では大きく出す。
import { useReactions } from '../lib/reactions'
import type { ReactionSource } from '../lib/types'

type Props = {
  item: { id: string; title: string; likeCount: number; likedByMe?: boolean; savedByMe?: boolean }
  source: ReactionSource
  size?: 'sm' | 'lg'
}

export function ReactionButtons({ item, source, size = 'sm' }: Props) {
  const r = useReactions(item, source)
  return (
    <div className={`reacts ${size}`}>
      <button
        type="button"
        className={`react like${r.liked ? ' on' : ''}`}
        aria-pressed={r.liked}
        aria-label={`いいね（${r.likeCount}）${size === 'sm' ? `：${item.title}` : ''}`}
        onClick={() => void r.toggleLike()}
      >
        <span aria-hidden="true">{r.liked ? '♥' : '♡'}</span>
        <span aria-hidden="true">{size === 'lg' ? `いいね ${r.likeCount}` : r.likeCount}</span>
      </button>
      <button
        type="button"
        className={`react save${r.saved ? ' on' : ''}`}
        aria-pressed={r.saved}
        aria-label={`保存${size === 'sm' ? `：${item.title}` : ''}`}
        onClick={() => void r.toggleSave()}
      >
        <BookmarkIcon filled={r.saved} />
        {size === 'lg' && <span aria-hidden="true">{r.saved ? '保存済み' : '保存'}</span>}
      </button>
    </div>
  )
}

function BookmarkIcon({ filled }: { filled: boolean }) {
  return (
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true">
      <path
        d="M6 3.5h12a.5.5 0 0 1 .5.5v16.3a.4.4 0 0 1-.65.3L12 16.2l-5.85 4.4a.4.4 0 0 1-.65-.3V4a.5.5 0 0 1 .5-.5z"
        fill={filled ? 'currentColor' : 'none'}
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinejoin="round"
      />
    </svg>
  )
}
