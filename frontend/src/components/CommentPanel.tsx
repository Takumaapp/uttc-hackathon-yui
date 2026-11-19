// 公開の「質問・コメント」（api-design.md 4.13。docs/wireframe の commentSection と同じ見た目）。
// 商品詳細と、動画フィードのシート（CommentSheet）で同じものを使う。
//
//   - 質問を新しい順に並べ、その下に返信（出品者の返信・AIの回答）を古い順に出す。「もっと見る」で前の質問を読む
//   - 書くと、サーバーが投稿の前にチェックする（連絡先・外部での取引・値下げのお願い・乱暴な言葉は 422 で止まる）。
//     止まったら理由をやさしい文で出す。値下げを相談できる商品への値下げのお願いなら、出品者へのメッセージ（DM。非公開）へのリンクも出す
//   - 買い手の質問は、説明文などから答えられれば、同じ応答で「AIの回答」が返ってくる（待っている間は「AIが確認しています」）
//   - 出品者は質問に返信でき、自分の商品のコメントを消せる。書いた人は自分のコメントを消せる。だれでも通報できる
//   - 人が書いたコメントにはいいねできる（自分のコメント・AI の回答・消したコメントはできない。需要ログには書かない）
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { ApiError } from '../lib/api'
import {
  agoLabel,
  COMMENT_MAX,
  deleteComment,
  fetchComments,
  likeComment,
  postComment,
  reportComment,
} from '../lib/comments'
import { showToast } from '../lib/toast'
import { LockIcon, SendIcon } from './Icons'
import type { ItemComment } from '../lib/types'

type Props = {
  itemId: string
  /** 見ている人がこの商品の出品者か */
  isMine: boolean
  /** 書けるか（出品中・売り切れの商品だけ） */
  canPost: boolean
  source: 'detail' | 'feed'
  /** 1 回に読む質問の数 */
  pageSize?: number
  onCount?: (n: number) => void
}

type Rejection = { message: string; reason: string }

export function CommentPanel({ itemId, isMine, canPost, source, pageSize = 5, onCount }: Props) {
  const [items, setItems] = useState<ItemComment[]>([])
  const [cursor, setCursor] = useState<string | null>(null)
  const [count, setCount] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    let alive = true
    fetchComments(itemId, pageSize, null).then(
      (page) => {
        if (!alive) return
        setItems(page.items)
        setCursor(page.nextCursor)
        setCount(page.count)
        setError(null)
        setLoading(false)
      },
      (err: unknown) => {
        if (!alive) return
        setError(err instanceof Error ? err.message : '読み込めませんでした。')
        setLoading(false)
      },
    )
    return () => {
      alive = false
    }
  }, [itemId, pageSize, reloadKey])

  useEffect(() => {
    onCount?.(count)
  }, [count, onCount])

  async function more() {
    if (!cursor) return
    try {
      const page = await fetchComments(itemId, pageSize, cursor)
      setItems((prev) => [...prev, ...page.items.filter((c) => !prev.some((p) => p.id === c.id))])
      setCursor(page.nextCursor)
    } catch (err) {
      showToast(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  const reload = useCallback(() => setReloadKey((k) => k + 1), [])

  // 書いたコメントを一覧に足す（質問なら先頭に、返信ならその質問の下に）
  function added(c: ItemComment, ai: ItemComment | null, parentId: string | null) {
    if (parentId) {
      setItems((prev) => prev.map((t) => (t.id === parentId ? { ...t, replies: [...(t.replies ?? []), c] } : t)))
    } else {
      setItems((prev) => [{ ...c, replies: c.replies ?? (ai ? [ai] : []) }, ...prev])
    }
    setCount((n) => n + 1) // 数は人が書いたものだけ（AI の回答は数えない。サーバーと同じ）
  }

  return (
    <div className="cm-panel">
      {loading ? (
        <p className="muted">読み込み中…</p>
      ) : error ? (
        <p className="error">{error}</p>
      ) : items.length === 0 ? (
        <p className="cm-empty">まだ質問・コメントはありません。気になることを聞いてみましょう。</p>
      ) : (
        <div className="cm-list">
          {items.map((t) => (
            <CommentThread key={t.id} thread={t} isMine={isMine} canPost={canPost} itemId={itemId} source={source} onAdded={added} onChanged={reload} />
          ))}
          {cursor && (
            <button type="button" className="btn ghost sm" onClick={() => void more()}>
              前の質問をもっと見る
            </button>
          )}
        </div>
      )}
      {canPost && (
        <Composer itemId={itemId} isMine={isMine} source={source} onAdded={added} />
      )}
      <p className="note cm-note">
        <LockIcon size={14} />
        <span>質問とその答えはみんなに公開されます。投稿の前にAIが内容をチェックします。</span>
      </p>
    </div>
  )
}

type ThreadProps = {
  thread: ItemComment
  isMine: boolean
  canPost: boolean
  itemId: string
  source: 'detail' | 'feed'
  onAdded: (c: ItemComment, ai: ItemComment | null, parentId: string | null) => void
  onChanged: () => void
}

function CommentThread({ thread, isMine, canPost, itemId, source, onAdded, onChanged }: ThreadProps) {
  const [replying, setReplying] = useState(false)
  // 返信できるのは、出品者と、質問を書いた本人（消した質問には返信できない）
  const canReply = canPost && !thread.deleted && (isMine || thread.mine)
  return (
    <div className="cm-thread">
      <CommentRow c={thread} onChanged={onChanged} />
      {(thread.replies ?? []).map((r) => (
        <div key={r.id} className="cm-reply">
          <CommentRow c={r} onChanged={onChanged} />
        </div>
      ))}
      {canReply &&
        (replying ? (
          <div className="cm-reply">
            <Composer
              itemId={itemId}
              isMine={isMine}
              source={source}
              parent={thread}
              onAdded={(c, ai, p) => {
                onAdded(c, ai, p)
                setReplying(false)
              }}
              onCancel={() => setReplying(false)}
            />
          </div>
        ) : (
          <button type="button" className="cm-reply-btn" onClick={() => setReplying(true)}>
            {isMine ? '出品者として返信する' : '返信する'}
          </button>
        ))}
    </div>
  )
}

function CommentRow({ c, onChanged }: { c: ItemComment; onChanged: () => void }) {
  const [menu, setMenu] = useState(false)
  const [busy, setBusy] = useState(false)
  if (c.deleted) {
    return (
      <div className="cm deleted">
        <span className="avatar" aria-hidden="true" />
        <div className="cm-main">
          <p className="cm-text">削除されたコメント</p>
        </div>
      </div>
    )
  }
  const ai = c.authorKind === 'ai'
  const name = ai ? 'AI' : (c.author?.displayName ?? '')

  async function run(kind: 'report' | 'delete') {
    if (kind === 'delete' && !window.confirm('このコメントを削除しますか？')) return
    setBusy(true)
    try {
      if (kind === 'report') {
        await reportComment(c.id)
        showToast('通報しました。運営が内容を確認します')
      } else {
        await deleteComment(c.id)
        showToast('コメントを削除しました')
        onChanged()
      }
      setMenu(false)
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'うまくいきませんでした。')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={`cm k-${c.authorKind}`}>
      <span className="avatar" aria-hidden="true">
        {ai ? '✦' : name.charAt(0)}
      </span>
      <div className="cm-main">
        <div className="cm-head">
          <b>{name}</b>
          {c.authorKind === 'seller' && <span className="cm-badge seller">出品者</span>}
          {ai && <span className="cm-badge ai">✦ AIの回答</span>}
          <span className="cm-ago">{agoLabel(c.createdAt)}</span>
        </div>
        <p className="cm-text">{c.body}</p>
        {ai && <p className="cm-ainote">商品の説明などから回答しました。出品者の回答もお待ちください</p>}
        {!ai && <LikeButton c={c} />}
        {menu && (
          <div className="cm-menu">
            {!c.mine && (
              <button type="button" className="btn secondary sm" disabled={busy} onClick={() => void run('report')}>
                通報する
              </button>
            )}
            {c.canDelete && (
              <button type="button" className="btn secondary sm" disabled={busy} onClick={() => void run('delete')}>
                削除する
              </button>
            )}
          </div>
        )}
      </div>
      {(!c.mine || c.canDelete) && (
        <button
          type="button"
          className="cm-more"
          aria-expanded={menu}
          aria-label={`${name}さんのコメントのその他の操作`}
          onClick={() => setMenu((m) => !m)}
        >
          <span aria-hidden="true">・・・</span>
        </button>
      )}
    </div>
  )
}

type ComposerProps = {
  itemId: string
  isMine: boolean
  source: 'detail' | 'feed'
  parent?: ItemComment
  onAdded: (c: ItemComment, ai: ItemComment | null, parentId: string | null) => void
  onCancel?: () => void
}

function Composer({ itemId, isMine, source, parent, onAdded, onCancel }: ComposerProps) {
  const [text, setText] = useState('')
  const [posting, setPosting] = useState(false)
  const [rejected, setRejected] = useState<Rejection | null>(null)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const body = text.trim()
  const tooLong = body.length > COMMENT_MAX
  // 買い手の質問は、AI が答えを探すので少し時間がかかる
  const askingAi = !isMine && !parent

  useEffect(() => {
    if (parent) inputRef.current?.focus()
  }, [parent])

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!body || tooLong || posting) return
    setPosting(true)
    setRejected(null)
    setError(null)
    try {
      const r = await postComment(itemId, body, { parentId: parent?.id, source })
      setText('')
      onAdded(r.comment, r.aiAnswer, parent?.id ?? null)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'COMMENT_REJECTED') {
        setRejected({ message: err.message, reason: err.fields.body ?? '' })
      } else {
        setError(err instanceof Error ? err.message : '投稿できませんでした。')
      }
    } finally {
      setPosting(false)
    }
  }

  const placeholder = parent
    ? `${parent.author?.displayName ?? ''}さんへの返信`
    : isMine
      ? '出品者として書く'
      : '質問・コメントを書く'

  return (
    <div className="cm-compose">
      <form className="dm-form" onSubmit={(e) => void submit(e)}>
        <textarea
          ref={inputRef}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setRejected(null)
          }}
          placeholder={placeholder}
          aria-label={parent ? '返信' : '質問・コメント'}
          rows={1}
        />
        <button type="submit" className="send-btn" disabled={!body || tooLong || posting} aria-label="投稿する">
          <SendIcon size={20} />
        </button>
      </form>
      {onCancel && (
        <button type="button" className="cm-reply-btn" onClick={onCancel}>
          返信をやめる
        </button>
      )}
      {tooLong && <p className="error small">{COMMENT_MAX}文字までです（いま{body.length}文字）。</p>}
      {posting && askingAi && <p className="muted small">✦ AIが内容を確認して、説明文から答えを探しています…</p>}
      {error && (
        <p className="error small" role="alert">
          {error}
        </p>
      )}
      {rejected && (
        <div className="warnbox cm-wbox" role="alert">
          <span aria-hidden="true">⚠</span>
          <div>
            <span>{rejected.message}</span>
            <span className="sub">（投稿の前のチェック）</span>
            <div className="btn-row">
              <button
                type="button"
                className="btn secondary sm"
                onClick={() => {
                  setRejected(null)
                  inputRef.current?.focus()
                }}
              >
                書き直す
              </button>
              {rejected.reason === 'discount_ask_privately' && (
                <Link to={`/items/${itemId}/dm`} className="btn primary sm">
                  出品者にメッセージで相談する
                </Link>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

/** コメントへのいいね。自分のコメントは数だけ（押せない）。押したらすぐ見た目を変え、失敗したら戻す */
function LikeButton({ c }: { c: ItemComment }) {
  const [liked, setLiked] = useState(c.likedByMe)
  const [count, setCount] = useState(c.likeCount)
  const [busy, setBusy] = useState(false)

  async function toggle() {
    if (busy) return
    const next = !liked
    setBusy(true)
    setLiked(next)
    setCount((n) => n + (next ? 1 : -1))
    try {
      const r = await likeComment(c.id, next)
      setLiked(r.liked)
      setCount(r.likeCount)
    } catch (err) {
      setLiked(!next)
      setCount((n) => n + (next ? -1 : 1))
      showToast(err instanceof Error ? err.message : 'いいねできませんでした。')
    } finally {
      setBusy(false)
    }
  }

  if (c.mine) {
    return (
      <span className="cm-like mine" aria-label={`いいね ${count}件`}>
        <span aria-hidden="true">♡</span> {count}
      </span>
    )
  }
  return (
    <button
      type="button"
      className="cm-like"
      aria-pressed={liked}
      aria-label={`このコメントにいいね（${count}件）`}
      disabled={busy}
      onClick={() => void toggle()}
    >
      <span aria-hidden="true">{liked ? '♥' : '♡'}</span> {count}
    </button>
  )
}
