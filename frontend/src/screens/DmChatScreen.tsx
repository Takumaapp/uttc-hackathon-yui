// DM のチャット画面（api-design.md 4.10）。2 つの入り方がある：
//   /dm/:threadId          … すでにあるスレッド
//   /items/:itemId/dm      … 商品詳細の「出品者にメッセージ」から。スレッドがまだなければ、最初のメッセージを送ったときに作る
//                            （空のスレッドを作らないため）。すでにあれば /dm/:threadId に置きかえる
// 開いている間は 5 秒ごとに新しいメッセージだけ（after）を読みに行く。
// ?text=… があれば入力欄に下書きとして入れる（商品詳細の「値下げをお願いする」から。送るのは本人）。
// TODO(WebSocket): 段階2 で WebSocket（api-design.md 5 章の dm.message）に置きかえ、定期的な読み込みをやめる。
import { useCallback, useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { ItemMini } from '../components/ItemMini'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { chatTime, threadsForItem } from '../lib/dm'
import type {
  DmMessage,
  DmMessageResponse,
  DmStartResponse,
  DmThread,
  DmThreadResponse,
  ItemResponse,
  Me,
  Page,
} from '../lib/types'

/** 新しく始めたスレッドを開くときに渡す（最初のメッセージに AI の回答を頼むため） */
type ChatState = { askAiFor?: string }

const POLL_MS = 5000
const MAX_LENGTH = 1000

/** 画面の上に出す商品と相手（スレッドがまだないときは商品詳細から作る） */
type Header = {
  item: { id: string; title: string; price: number | null; thumbnailUrl: string | null }
  partnerName: string
  myRole: 'buyer' | 'seller'
}

export function DmChatScreen({ me }: { me: Me }) {
  const { threadId, itemId } = useParams()
  // key で入れ替えると、別のスレッドに移ったときに中の状態がまっさらになる
  return threadId ? (
    <ThreadChat key={threadId} me={me} threadId={threadId} />
  ) : (
    <NewChat key={itemId} itemId={itemId ?? ''} />
  )
}

// ---------- まだスレッドがない（最初のメッセージでスレッドを作る） ----------

function NewChat({ itemId }: { itemId: string }) {
  const navigate = useNavigate()
  const prefill = new URLSearchParams(useLocation().search).get('text') ?? '' // 値下げのお願いなどの下書き
  const [header, setHeader] = useState<Header | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    ;(async () => {
      // すでに始めたスレッドがあれば、そちらを開く
      const threads = await threadsForItem(itemId)
      const mine = threads.find((t) => t.myRole === 'buyer')
      if (mine) {
        if (alive) navigate(`/dm/${mine.id}${window.location.search}`, { replace: true }) // 下書き（?text=）も引きつぐ
        return
      }
      const { item } = await api<ItemResponse>('GET', `/items/${itemId}`)
      if (!alive) return
      if (item.isMine) {
        setError('自分の商品にはメッセージを始められません。メッセージは購入を考えている人から届きます。')
        return
      }
      setHeader({
        item: { id: item.id, title: item.title, price: item.price, thumbnailUrl: item.media.find((m) => m.type === 'photo')?.url ?? null },
        partnerName: item.seller.displayName,
        myRole: 'buyer',
      })
    })().catch((err: unknown) => {
      if (!alive) return
      if (err instanceof ApiError && err.status === 404) setError('この商品は見つかりませんでした。')
      else setError(err instanceof Error ? err.message : '読み込めませんでした。')
    })
    return () => {
      alive = false
    }
  }, [itemId, navigate])

  async function send(body: string) {
    const r = await api<DmStartResponse>('POST', `/items/${itemId}/dm-threads`, { firstMessage: body })
    // 開いた先のスレッドで、最初のメッセージに AI の回答を頼む
    navigate(`/dm/${r.thread.id}`, { replace: true, state: { askAiFor: r.message.id } satisfies ChatState })
  }

  return (
    <ChatLayout header={header} error={error}>
      {header && (
        <>
          <div className="thread">
            <p className="sys">
              {header.partnerName}さんへの最初のメッセージを送りましょう。
              <br />
              メッセージは買い手（あなた）からだけ始められます。出品者から先に連絡が来ることはありません。
            </p>
          </div>
          <Composer onSend={send} initialText={prefill} />
        </>
      )}
    </ChatLayout>
  )
}

// ---------- すでにあるスレッド ----------

function ThreadChat({ me, threadId }: { me: Me; threadId: string }) {
  const [thread, setThread] = useState<DmThread | null>(null)
  const [messages, setMessages] = useState<DmMessage[]>([])
  const [olderCursor, setOlderCursor] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const lastIdRef = useRef<string | null>(null) // いちばん新しいメッセージ（ポーリングの after）
  const endRef = useRef<HTMLDivElement>(null)
  const scrollToEnd = useRef(true) // 次の描画で一番下までスクロールするか
  // 買い手が送ったメッセージへの AI の回答の状態。checking = 確かめている、none = 答えなかった（出品者の返事を待つ案内を出す）
  const [aiStatus, setAiStatus] = useState<{ after: string; state: 'checking' | 'none' } | null>(null)
  const location = useLocation()
  const askAiFor = (location.state as ChatState | null)?.askAiFor
  const prefill = new URLSearchParams(location.search).get('text') ?? '' // 値下げのお願いなどの下書き

  const markRead = useCallback(() => {
    api<void>('POST', `/dm-threads/${threadId}/read`).catch(() => {
      // 既読にできなくても画面はそのまま使える（次に開いたときにまた既読にする）
    })
  }, [threadId])

  // 新しいメッセージを後ろに足す（同じ ID は足さない：送信の直後とポーリングが重なることがあるため）
  const append = useCallback((added: DmMessage[]) => {
    if (added.length === 0) return
    lastIdRef.current = added[added.length - 1].id
    scrollToEnd.current = true
    setMessages((prev) => {
      const seen = new Set(prev.map((m) => m.id))
      return [...prev, ...added.filter((m) => !seen.has(m.id))]
    })
  }, [])

  // 最初の読み込み：スレッド・最新のメッセージ・既読
  useEffect(() => {
    let alive = true
    Promise.all([
      api<DmThreadResponse>('GET', `/dm-threads/${threadId}`),
      api<Page<DmMessage>>('GET', `/dm-threads/${threadId}/messages?limit=30`),
    ]).then(
      ([t, page]) => {
        if (!alive) return
        setThread(t.thread)
        setOlderCursor(page.nextCursor)
        append(page.items)
        markRead()
      },
      (err: unknown) => {
        if (!alive) return
        if (err instanceof ApiError && err.status === 404) setError('このメッセージは見つかりませんでした。')
        else setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [threadId, append, markRead])

  // 5 秒ごとに新しいメッセージだけを読む。相手から届いていたら既読にする
  useEffect(() => {
    if (!thread) return
    let alive = true
    let busy = false
    const timer = window.setInterval(async () => {
      if (busy || document.hidden) return // 画面が裏にあるときは読みに行かない
      busy = true
      try {
        let cursor = lastIdRef.current
        let gotFromPartner = false
        for (;;) {
          const q = cursor ? `after=${cursor}&limit=100` : 'limit=30'
          const page = await api<Page<DmMessage>>('GET', `/dm-threads/${threadId}/messages?${q}`)
          if (!alive) return
          append(page.items)
          gotFromPartner ||= page.items.some((m) => m.senderId !== me.id || m.senderKind === 'ai')
          if (!cursor || !page.nextCursor) break
          cursor = page.nextCursor
        }
        if (gotFromPartner) markRead()
      } catch {
        // 通信が切れていても、次の回にまた試す
      } finally {
        busy = false
      }
    }, POLL_MS)
    return () => {
      alive = false
      window.clearInterval(timer)
    }
  }, [thread, threadId, me.id, append, markRead])

  // メッセージが増えたら一番下へ
  useEffect(() => {
    if (scrollToEnd.current) {
      endRef.current?.scrollIntoView({ block: 'end' })
      scrollToEnd.current = false
    }
  }, [messages])

  async function loadOlder() {
    if (!olderCursor) return
    try {
      const page = await api<Page<DmMessage>>('GET', `/dm-threads/${threadId}/messages?before=${olderCursor}&limit=30`)
      setOlderCursor(page.nextCursor)
      setMessages((prev) => [...page.items, ...prev])
    } catch (err) {
      setError(err instanceof Error ? err.message : '読み込めませんでした。')
    }
  }

  // 買い手の質問に、AI が説明文から答えられるときだけ答えてもらう（送信とは別に頼む。答えられなければ 204）
  const askAi = useCallback(
    async (messageId: string) => {
      setAiStatus({ after: messageId, state: 'checking' })
      try {
        const r = await api<DmMessageResponse | undefined>('POST', `/dm-threads/${threadId}/messages/${messageId}/auto-answer`)
        if (r?.message) {
          append([r.message])
          setAiStatus(null)
          return
        }
      } catch {
        // AI が使えなくても DM は使える（出品者が答える）
      }
      setAiStatus({ after: messageId, state: 'none' })
    },
    [threadId, append],
  )

  // 新しく始めたスレッドなら、最初のメッセージに AI の回答を頼む（1 回だけ。戻る・再読み込みで繰り返さない）
  const navigate = useNavigate()
  useEffect(() => {
    if (!askAiFor || thread?.myRole !== 'buyer') return
    navigate('.', { replace: true, state: null })
    void askAi(askAiFor)
  }, [askAiFor, thread, askAi, navigate])

  async function send(body: string) {
    const r = await api<DmMessageResponse>('POST', `/dm-threads/${threadId}/messages`, { body })
    append([r.message])
    if (thread?.myRole === 'buyer') void askAi(r.message.id)
  }

  // 「出品者本人にも聞く」：出品者に通知し、このメッセージを「依頼済み」にする
  async function escalate(messageId: string) {
    try {
      const r = await api<DmMessageResponse>('POST', `/dm-threads/${threadId}/messages/${messageId}/escalate`)
      setMessages((prev) => prev.map((m) => (m.id === messageId ? r.message : m)))
    } catch (err) {
      setError(err instanceof Error ? err.message : '出品者に知らせられませんでした。')
    }
  }

  // 案内は、その質問がまだいちばん新しいメッセージのあいだだけ出す（出品者が返事をしたら消える）
  const aiNote =
    aiStatus !== null && messages.length > 0 && messages[messages.length - 1].id === aiStatus.after ? aiStatus.state : null

  const header: Header | null = thread && {
    item: thread.item,
    partnerName: thread.partner.displayName,
    myRole: thread.myRole,
  }
  return (
    <ChatLayout header={header} error={error}>
      {thread && (
        <>
          <div className="thread" aria-live="polite">
            {olderCursor && (
              <button type="button" className="btn ghost sm" onClick={() => void loadOlder()}>
                前のメッセージを読む
              </button>
            )}
            {thread.myRole === 'buyer' && !olderCursor && (
              <p className="sys">このメッセージはあなた（買い手）から始めました。出品者から先に連絡することはできません。</p>
            )}
            {messages.map((m, i) => {
              if (m.senderKind === 'ai') {
                // 出品者が、本人にも聞かれたあとにまだ返信していなければ目立たせる
                const waiting =
                  thread.myRole === 'seller' &&
                  m.escalatedAt !== null &&
                  !messages.slice(i + 1).some((x) => x.senderKind === 'user' && x.senderId === me.id)
                return (
                  <AiMessage
                    key={m.id}
                    message={m}
                    myRole={thread.myRole}
                    waiting={waiting}
                    onEscalate={() => escalate(m.id)}
                  />
                )
              }
              const mine = m.senderId === me.id
              return (
                <div key={m.id} className={`msg-row ${mine ? 'me' : 'them'}`}>
                  <p className={`msg ${mine ? 'me' : 'them'}`}>
                    <span className="visually-hidden">{mine ? 'あなた' : `${thread.partner.displayName}さん`}：</span>
                    {m.body}
                  </p>
                  <time className="msg-time" dateTime={m.createdAt}>
                    {chatTime(m.createdAt)}
                  </time>
                </div>
              )
            })}
            {aiNote === 'checking' && (
              <p className="ai-checking" role="status">
                <span className="ai-tag">AI</span> 説明文から答えられるか確認しています…
              </p>
            )}
            {aiNote === 'none' && (
              <p className="ai-checking" role="status">
                説明文からは答えられませんでした。{thread.partner.displayName}さんからの返事をお待ちください
              </p>
            )}
            <div ref={endRef} />
          </div>
          <Composer onSend={send} initialText={prefill} />
        </>
      )}
    </ChatLayout>
  )
}

// ---------- 共通の部品 ----------

function ChatLayout({ header, error, children }: { header: Header | null; error: string | null; children: ReactNode }) {
  const title = header ? `${header.partnerName}さんとのメッセージ` : 'メッセージ'
  return (
    <main className="screen tabbed chat">
      <PageHeader title={title} back />
      {header && (
        <Link to={`/items/${header.item.id}`} className="mini-link">
          <ItemMini title={header.item.title} price={header.item.price} thumbnailUrl={header.item.thumbnailUrl} />
        </Link>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!header && !error && <p className="muted">読み込み中…</p>}
      {children}
    </main>
  )
}

/** 入力欄。パソコンでは Enter で送信・Shift+Enter で改行。スマホでは Enter は改行で、送信はボタン */
/** initialText は入力欄に最初から入れておく下書き（商品詳細の「値下げをお願いする」から。送るのは本人） */
function Composer({ onSend, initialText = '' }: { onSend: (body: string) => Promise<void>; initialText?: string }) {
  const [text, setText] = useState(initialText)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const body = text.trim()
  const tooLong = body.length > MAX_LENGTH

  async function submit() {
    if (!body || tooLong || sending) return
    setSending(true)
    setError(null)
    try {
      await onSend(body)
      setText('')
    } catch (err) {
      setError(err instanceof Error ? err.message : '送れませんでした。')
    } finally {
      setSending(false)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    // 日本語の変換中の Enter（isComposing）では送らない。マウスのある端末（パソコン）だけ Enter で送る
    const desktop = window.matchMedia('(pointer: fine)').matches
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing && desktop) {
      e.preventDefault()
      void submit()
    }
  }

  return (
    <div className="composer">
      {error && (
        <p className="error small" role="alert">
          {error}
        </p>
      )}
      {tooLong && <p className="error small">メッセージは{MAX_LENGTH}文字までです（いま{body.length}文字）。</p>}
      <form
        className="dm-form"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder="メッセージを入力"
          aria-label="メッセージ"
          rows={1}
        />
        <button type="submit" className="send-btn" disabled={!body || tooLong || sending} aria-label="送信">
          ➤
        </button>
      </form>
    </div>
  )
}

/** AI の自動回答。左側に「AIの回答」の印つきで出す。買い手には「出品者本人にも聞く」ボタン */
function AiMessage({
  message,
  myRole,
  waiting,
  onEscalate,
}: {
  message: DmMessage
  myRole: 'buyer' | 'seller'
  waiting: boolean
  onEscalate: () => Promise<void>
}) {
  const [busy, setBusy] = useState(false)
  const escalated = message.escalatedAt !== null
  return (
    <div className="msg-row them ai">
      <div className="msg ai">
        <span className="ai-who">
          <span className="ai-tag">AIの回答</span>
          <span className="ai-msg-note">商品の説明・設定から回答しました</span>
        </span>
        <span className="visually-hidden">AIの回答：</span>
        {message.body}
        {myRole === 'buyer' &&
          (escalated ? (
            <span className="ai-msg-note done">✓ 出品者本人にも確認を依頼しました</span>
          ) : (
            <button
              type="button"
              className="btn secondary sm"
              disabled={busy}
              onClick={() => {
                setBusy(true)
                void onEscalate().finally(() => setBusy(false))
              }}
            >
              出品者本人にも聞く
            </button>
          ))}
      </div>
      {waiting && (
        <p className="ai-waiting" role="note">
          AIが回答しました。購入希望者が本人の回答を待っています
        </p>
      )}
      {myRole === 'seller' && !waiting && !escalated && (
        <span className="ai-msg-note">あなたの代わりに AI が答えました。必要なら補足してください</span>
      )}
      <time className="msg-time" dateTime={message.createdAt}>
        {chatTime(message.createdAt)}
      </time>
    </div>
  )
}
