// ホームの「動画で探す」：出品動画を 1 本ずつ縦に流す（リール・ショートのような画面。docs/wireframe の試作と同じ形）。
// GET /api/feed/videos（本人の身長・好みに合う商品が先 → 新しい順）を読み、下までスクロールしたら続きを読む。
//
//   - 1 画面に 1 本（CSS の scroll-snap）。画面に見えている 1 本だけを音なし（muted）・playsInline で自動再生し、ほかは止める
//     （IntersectionObserver で「いま見えている 1 本」を決める）
//   - 動画をタップすると音のオン・オフ（全部の動画で共通）
//   - 通信量を減らすため、動画を読み込むのは「いま・次」（preload=auto）と「前・2 本先」（preload=metadata）だけ。
//     それより遠い動画は表紙の写真だけを出す
//   - 重ねる情報：タイトル・価格・サイズ／ブランド・合う身長、いいね・保存（source: "feed"）・コメント（公開の質問・コメントのシート）・詳しく見る・購入へ
//
// TODO(AI 字幕)：AI の字幕・見どころを重ねるのは段階 2（requirements.md）。
//   - 2 秒見続けたら閲覧として数える（POST /items/{id}/views。閲覧数だけで、需要ログは書かない）。開いている間は 1 本 1 回
//   - 「コメント」は公開の「質問・コメント」のシート（CommentSheet）を開く。開いている間は動画を止める。出品者だけに聞く DM はシートの中から
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { CommentSheet } from './CommentSheet'
import { LiveDemandTag } from './LiveDemandTag'
import { yen } from '../lib/labels'
import { useReactions } from '../lib/reactions'
import type { FeedItem, Page } from '../lib/types'

const PAGE_SIZE = 10
const VIEW_AFTER_MS = 2000 // これだけ見続けたら閲覧として数える

// もう閲覧として送った商品（ページを開いている間は同じ商品を何度も送らない。サーバー側でも同じ人は 1 回）
const viewed = new Set<string>()

function fetchFeed(cursor: string | null): Promise<Page<FeedItem>> {
  const q = new URLSearchParams({ limit: String(PAGE_SIZE) })
  if (cursor) q.set('cursor', cursor)
  return api<Page<FeedItem>>('GET', `/feed/videos?${q}`)
}

export function VideoFeed({ top, left, banner }: { top: ReactNode; left?: ReactNode; banner?: ReactNode }) {
  const [items, setItems] = useState<FeedItem[]>([])
  const [cursor, setCursor] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [active, setActive] = useState(0)
  const [muted, setMuted] = useState(true)
  const loadingMore = useRef(false)

  useEffect(() => {
    let alive = true
    fetchFeed(null)
      .then(
        (page) => {
          if (!alive) return
          setItems(page.items)
          setCursor(page.nextCursor)
        },
        (err: unknown) => {
          if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
        },
      )
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  // 残りが 2 本になったら続きを読む
  const loadMore = useCallback(async () => {
    if (!cursor || loadingMore.current) return
    loadingMore.current = true
    try {
      const page = await fetchFeed(cursor)
      setItems((prev) => [...prev, ...page.items])
      setCursor(page.nextCursor)
    } catch {
      // 続きが読めなくても、今ある動画はそのまま見られる（次にスクロールしたときにもう一度試す）
    } finally {
      loadingMore.current = false
    }
  }, [cursor])

  const onActive = useCallback(
    (i: number) => {
      setActive(i)
      if (i >= items.length - 2) void loadMore()
    },
    [items.length, loadMore],
  )

  let body: ReactNode
  if (loading) body = <p className="feed-empty">読み込み中…</p>
  else if (error)
    body = (
      <p className="feed-empty" role="alert">
        {error}
      </p>
    )
  else if (items.length === 0)
    body = (
      <div className="feed-empty">
        <p>動画つきの出品はまだありません。</p>
        <Link to="/sell/video" className="btn glass">
          動画でしゃべって出品する
        </Link>
      </div>
    )
  else
    body = items.map((it, i) => (
      <Reel
        key={it.id}
        item={it}
        index={i}
        active={i === active}
        // いま・次は読み込む。前・2 本先は長さなどだけ。それより遠いものは表紙だけ
        load={i === active || i === active + 1 ? 'auto' : i === active - 1 || i === active + 2 ? 'metadata' : 'none'}
        muted={muted}
        onToggleSound={() => setMuted((m) => !m)}
        onMutedByBrowser={() => setMuted(true)}
        onVisible={onActive}
      />
    ))

  return (
    <div className="feed-wrap">
      <div className="feed" aria-label="動画フィード（上下にスクロールで切り替え）">
        {body}
      </div>
      <div className="feed-top">
        {left ?? <span aria-hidden="true" />}
        {top}
        <button
          type="button"
          className="r-ic-btn"
          aria-pressed={!muted}
          aria-label={muted ? '音声をオンにする' : 'ミュートする'}
          onClick={() => setMuted((m) => !m)}
        >
          {muted ? <MuteIcon /> : <SoundIcon />}
        </button>
      </div>
      {banner && <div className="feed-banner">{banner}</div>}
    </div>
  )
}

type ReelProps = {
  item: FeedItem
  index: number
  active: boolean
  load: 'auto' | 'metadata' | 'none'
  muted: boolean
  onToggleSound: () => void
  onMutedByBrowser: () => void
  onVisible: (index: number) => void
}

function Reel({ item, index, active, load, muted, onToggleSound, onMutedByBrowser, onVisible }: ReelProps) {
  const ref = useRef<HTMLElement>(null)
  const videoRef = useRef<HTMLVideoElement>(null)
  const [progress, setProgress] = useState(0)
  const [flash, setFlash] = useState(false)
  const [broken, setBroken] = useState(false) // 動画を読み込めなかった（ファイルがない・形式が読めない）
  const r = useReactions(item, 'feed')
  const [commentsOpen, setCommentsOpen] = useState(false) // 質問・コメントのシートを開いている（その間は動画を止める）
  const [commentCount, setCommentCount] = useState(item.commentCount) // 「コメント」ボタンの数（シートで書いたら合わせる）
  const playing = active && !commentsOpen
  const closeComments = useCallback(() => setCommentsOpen(false), [])

  // 画面の 6 割以上が見えたら「いま見えている 1 本」にする
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) onVisible(index)
      },
      { threshold: 0.6 },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [index, onVisible])

  // 見えている 1 本だけ再生し、ほかは止める。音つきの自動再生をブラウザが止めたら、音なしでやり直す
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    v.muted = muted
    if (!playing) {
      v.pause()
      return
    }
    v.play().catch(() => {
      if (!v.muted) {
        v.muted = true
        onMutedByBrowser()
        void v.play().catch(() => {})
      }
    })
  }, [playing, muted, load, onMutedByBrowser])

  // 2 秒見続けたら閲覧として数える（途中で次の動画に移ったら数えない）
  useEffect(() => {
    if (!active || viewed.has(item.id)) return
    const t = window.setTimeout(() => {
      viewed.add(item.id)
      api<void>('POST', `/items/${item.id}/views`).catch(() => {
        viewed.delete(item.id) // 送れなかったら、次に見たときにまた送る
      })
    }, VIEW_AFTER_MS)
    return () => window.clearTimeout(t)
  }, [active, item.id])

  function tap() {
    onToggleSound()
    setFlash(true)
    setTimeout(() => setFlash(false), 650)
  }

  const sizeLine = [item.sizeLabel && `サイズ ${item.sizeLabel}`, item.brand].filter(Boolean).join(' ・ ')
  const range = item.fitHeight ? `${item.fitHeight.min}–${item.fitHeight.max}cm` : null

  return (
    <article ref={ref} className="reel" aria-label={`${item.title} ${yen(item.price)}`}>
      {load === 'none' ? (
        item.posterUrl ? <img className="reel-video" src={item.posterUrl} alt="" loading="lazy" /> : <span className="reel-video" />
      ) : (
        <video
          ref={videoRef}
          className="reel-video"
          src={item.video.url}
          poster={item.posterUrl ?? undefined}
          preload={load}
          muted={muted}
          playsInline
          loop
          onError={() => setBroken(true)}
          onTimeUpdate={(e) => {
            const v = e.currentTarget
            if (v.duration > 0) setProgress(v.currentTime / v.duration)
          }}
        />
      )}
      {broken && <p className="reel-broken">動画を読み込めませんでした。「詳しく見る」から写真を見られます。</p>}
      <button type="button" className="reel-tap" onClick={tap} aria-label={muted ? '音声をオンにする' : 'ミュートする'} />
      <span className="reel-scrim-t" aria-hidden="true" />
      <span className="reel-scrim-b" aria-hidden="true" />
      <span className="reel-prog" aria-hidden="true">
        <i style={{ transform: `scaleX(${active ? progress : 0})` }} />
      </span>
      <span className={`reel-pp${flash ? ' show' : ''}`} aria-hidden="true">
        {muted ? <MuteIcon size={34} /> : <SoundIcon size={34} />}
      </span>

      <div className="reel-ui">
        <div className="reel-row">
          <div className="reel-left">
            <span className="reel-seller">
              <span className="avatar" aria-hidden="true">
                {item.seller.displayName.charAt(0)}
              </span>
              <b>{item.seller.displayName}</b>
            </span>
            <p className="reel-title">{item.title}</p>
            <p className="reel-price">
              {yen(item.price)}
              <small>送料込み</small>
            </p>
            <LiveDemandTag itemId={item.id} label={item.demandPeopleLabel} variant="reel" countUp />
            {sizeLine && <p className="reel-size">{sizeLine}</p>}
            {item.fitsMe && range ? (
              <span className="reel-fit ok">✓ あなたに合う {range}</span>
            ) : range ? (
              <span className="reel-fit">合う身長 {range}</span>
            ) : null}
          </div>
          <div className="reel-side">
            <button
              type="button"
              className="reel-act like"
              aria-pressed={r.liked}
              aria-label={`いいね（${r.likeCount}）`}
              onClick={() => void r.toggleLike()}
            >
              <span className="bub" aria-hidden="true">
                <HeartIcon filled={r.liked} />
              </span>
              <span aria-hidden="true">{r.likeCount}</span>
            </button>
            <button type="button" className="reel-act save" aria-pressed={r.saved} onClick={() => void r.toggleSave()}>
              <span className="bub" aria-hidden="true">
                <BookmarkIcon filled={r.saved} />
              </span>
              保存
            </button>
            <button
              type="button"
              className="reel-act ask"
              aria-haspopup="dialog"
              aria-label={`コメント（みんなに公開。${commentCount}件）`}
              onClick={() => setCommentsOpen(true)}
            >
              <span className="bub" aria-hidden="true">
                <ChatIcon />
              </span>
              {/* ボタンの幅が 56px なので、数は文字の下に出す（横に並べると折り返す） */}
              <span aria-hidden="true">コメント</span>
              <span aria-hidden="true">{commentCount}</span>
            </button>
          </div>
        </div>
        <div className="reel-btns">
          <Link to={`/items/${item.id}`} className="btn glass">
            詳しく見る
          </Link>
          <Link to={`/items/${item.id}/purchase`} className="btn primary">
            購入へ
          </Link>
        </div>
      </div>
      {commentsOpen && <CommentSheet itemId={item.id} onClose={closeComments} onCount={setCommentCount} />}
    </article>
  )
}

function Icon({ size = 26, children }: { size?: number; children: ReactNode }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.8}
      strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      {children}
    </svg>
  )
}

function HeartIcon({ filled }: { filled: boolean }) {
  return (
    <Icon>
      <path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" fill={filled ? 'currentColor' : 'none'} />
    </Icon>
  )
}

function BookmarkIcon({ filled }: { filled: boolean }) {
  return (
    <Icon>
      <path d="M6 3.5h12v17l-6-4.5-6 4.5z" fill={filled ? 'currentColor' : 'none'} />
    </Icon>
  )
}

function ChatIcon() {
  return (
    <Icon>
      <path d="M4 5h16v11H9l-5 4z" />
    </Icon>
  )
}

function MuteIcon({ size = 22 }: { size?: number }) {
  return (
    <Icon size={size}>
      <path d="M4 9h4l5-4v14l-5-4H4z" />
      <path d="m17 9 4 6M21 9l-4 6" />
    </Icon>
  )
}

function SoundIcon({ size = 22 }: { size?: number }) {
  return (
    <Icon size={size}>
      <path d="M4 9h4l5-4v14l-5-4H4z" />
      <path d="M16.5 8.5a5 5 0 0 1 0 7M19 6a8.5 8.5 0 0 1 0 12" />
    </Icon>
  )
}
