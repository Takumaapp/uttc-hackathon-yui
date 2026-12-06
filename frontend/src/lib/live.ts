// 需要のリアルタイム表示（WebSocket。docs/api-design.md 5 章）。接続はアプリ全体で 1 本。
//
// - 画面が「見たい商品」を watchItem で、出品者の分析が watchSeller で伝えたときだけつなぐ（誰も見ていなければ切る）
// - タブが隠れたら切り、見えたらつなぎ直す。切れたら少しずつ間を空けてつなぎ直す（指数バックオフ）
// - つながらなくても何も起きない（エラーを出さない）。画面はこれまでどおり REST の値のまま
// - サーバーが送るのは「3 人未満は少数」の言葉だけ（peopleLabel）。誰が探しているかは届かない
import { useEffect, useRef, useSyncExternalStore } from 'react'
import { auth } from './firebase'

const baseUrl = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '')

/** サーバーが 1 つの接続で見せる商品の上限（backend の MaxItemsPerClient と同じ） */
const MAX_ITEMS = 100
const CHUNK = 50
const PING_MS = 60_000
/** この時間、画面の操作がなければ ping を送らない（サーバーが 10 分で切る。使っていない画面で費用をかけない） */
const ACTIVE_MS = 5 * 60_000
const CLOSE_UNAUTHENTICATED = 4401
const CLOSE_IDLE = 4408

export type SellerSeekers = { count: number | null; label: string | null }
export type SellerLive = { seekers: SellerSeekers; items: Record<string, SellerSeekers> }

type ServerMessage =
  | { type: 'ready'; authenticated: boolean }
  | { type: 'demand'; itemId: string; peopleLabel: string | null }
  | { type: 'seller'; seekers: SellerSeekers; items: { itemId: string; count: number | null; label: string | null }[] }
  | { type: 'error'; code: string; topic?: string }
  | { type: 'pong' | 'subscribed' | 'unsubscribed' }

// ---- 状態（画面は useSyncExternalStore で読む） ----
const listeners = new Set<() => void>()
const labels = new Map<string, string | null>() // 商品 ID → 最新の言葉（null は 0 人）
let seller: SellerLive | null = null
let connected = false

function emit() {
  listeners.forEach((l) => l())
}
function subscribe(l: () => void) {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

// ---- 見たいもの（数えておいて、なくなったら購読をやめる） ----
const wanted = new Map<string, number>()
let sellerRefs = 0

let socket: WebSocket | null = null
let opening = false
let subscribedItems = new Set<string>()
let subscribedSeller = false
let retry = 0
let retryTimer: ReturnType<typeof setTimeout> | undefined
let syncTimer: ReturnType<typeof setTimeout> | undefined
let pingTimer: ReturnType<typeof setInterval> | undefined
let readyAt = 0
let pausedForIdle = false // サーバーが「何も送ってこない」と閉じた。次の操作があるまでつなぎ直さない
let lastActive = Date.now()
let hooked = false

const needed = () => wanted.size > 0 || sellerRefs > 0
const visible = () => typeof document === 'undefined' || document.visibilityState === 'visible'

function wsUrl(): string {
  const base = baseUrl || window.location.origin
  return `${base.replace(/^http/, 'ws')}/api/ws`
}

function hook() {
  if (hooked || typeof document === 'undefined') return
  hooked = true
  document.addEventListener('visibilitychange', onVisibility)
  for (const ev of ['pointerdown', 'keydown', 'touchstart', 'scroll']) {
    window.addEventListener(ev, onActivity, { passive: true })
  }
}

function unhook() {
  if (!hooked) return
  hooked = false
  document.removeEventListener('visibilitychange', onVisibility)
  for (const ev of ['pointerdown', 'keydown', 'touchstart', 'scroll']) {
    window.removeEventListener(ev, onActivity)
  }
}

function onVisibility() {
  if (visible()) {
    retry = 0
    ensure()
  } else {
    teardown() // 隠れているタブは切る（費用と電池）
  }
}

function onActivity() {
  lastActive = Date.now()
  if (pausedForIdle) {
    pausedForIdle = false
    ensure()
  }
}

/** 必要ならつなぐ。いらなければ切る */
function ensure() {
  if (!needed()) {
    teardown()
    unhook()
    return
  }
  hook()
  if (socket || opening || !visible() || pausedForIdle || typeof WebSocket === 'undefined') return
  void open()
}

async function open() {
  opening = true
  let token: string | undefined
  try {
    token = await auth.currentUser?.getIdToken()
  } catch {
    token = undefined // トークンが取れなければゲストとして（item の購読だけできる）
  }
  opening = false
  if (!needed() || !visible() || socket) return

  let ws: WebSocket
  try {
    ws = new WebSocket(wsUrl())
  } catch {
    scheduleRetry()
    return
  }
  socket = ws
  ws.onopen = () => ws.send(JSON.stringify(token ? { type: 'auth', token } : { type: 'auth' }))
  ws.onmessage = (e) => {
    try {
      onMessage(JSON.parse(String(e.data)) as ServerMessage)
    } catch {
      // 読めない知らせは捨てる
    }
  }
  ws.onerror = () => {} // 失敗は黙って onclose に任せる
  ws.onclose = (e) => {
    if (socket !== ws) return
    socket = null
    const wasUp = connected
    markDown()
    if (e.code === CLOSE_IDLE) {
      pausedForIdle = true
      return
    }
    if (e.code === CLOSE_UNAUTHENTICATED) {
      retry = Math.max(retry, 5) // トークンがだめだった。あわてずに（30 秒ほど空けて）取り直す
    } else if (wasUp && Date.now() - readyAt > 10_000) {
      retry = 0 // しばらくつながっていたのでやり直し（最長時間で切れたときなど）
    }
    scheduleRetry()
  }
}

function onMessage(m: ServerMessage) {
  switch (m.type) {
    case 'ready':
      connected = true
      readyAt = Date.now()
      subscribedItems = new Set()
      subscribedSeller = false
      startPing()
      sync()
      emit()
      break
    case 'demand':
      labels.set(m.itemId, m.peopleLabel)
      emit()
      break
    case 'seller': {
      const items: Record<string, SellerSeekers> = {}
      for (const it of m.items) items[it.itemId] = { count: it.count, label: it.label }
      seller = { seekers: m.seekers, items }
      emit()
      break
    }
    default:
      break // pong・subscribed・error は画面に出さない
  }
}

function markDown() {
  if (pingTimer) clearInterval(pingTimer)
  pingTimer = undefined
  if (connected) {
    connected = false
    emit()
  }
}

function scheduleRetry() {
  if (retryTimer || !needed() || !visible()) return
  const delay = Math.min(30_000, 1000 * 2 ** retry) * (0.75 + Math.random() * 0.5)
  retry = Math.min(retry + 1, 10)
  retryTimer = setTimeout(() => {
    retryTimer = undefined
    ensure()
  }, delay)
}

function teardown() {
  if (retryTimer) clearTimeout(retryTimer)
  retryTimer = undefined
  if (syncTimer) clearTimeout(syncTimer)
  syncTimer = undefined
  const ws = socket
  socket = null
  markDown()
  if (ws) {
    ws.onclose = null
    try {
      ws.close(1000)
    } catch {
      // すでに閉じている
    }
  }
  subscribedItems = new Set()
  subscribedSeller = false
}

function startPing() {
  if (pingTimer) clearInterval(pingTimer)
  pingTimer = setInterval(() => {
    // 操作が続いている間だけ ping（サーバーのアイドル切断の見張りに合わせる）
    if (socket?.readyState === WebSocket.OPEN && Date.now() - lastActive < ACTIVE_MS) {
      socket.send('{"type":"ping"}')
    }
  }, PING_MS)
}

function send(msg: object) {
  if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify(msg))
}

/** 見たいものとの差を、まとめて（150ms 待って）サーバーに伝える */
function scheduleSync() {
  if (syncTimer) return
  syncTimer = setTimeout(() => {
    syncTimer = undefined
    sync()
  }, 150)
}

function sync() {
  if (!connected) return
  const want = [...wanted.keys()].slice(0, MAX_ITEMS)
  const add = want.filter((id) => !subscribedItems.has(id))
  const drop = [...subscribedItems].filter((id) => !wanted.has(id))
  for (let i = 0; i < add.length; i += CHUNK) {
    send({ type: 'subscribe', topic: `items:${add.slice(i, i + CHUNK).join(',')}` })
  }
  for (let i = 0; i < drop.length; i += CHUNK) {
    send({ type: 'unsubscribe', topic: `items:${drop.slice(i, i + CHUNK).join(',')}` })
  }
  add.forEach((id) => subscribedItems.add(id))
  drop.forEach((id) => subscribedItems.delete(id))
  if (sellerRefs > 0 && !subscribedSeller) {
    send({ type: 'subscribe', topic: 'seller:me' })
    subscribedSeller = true
  } else if (sellerRefs === 0 && subscribedSeller) {
    send({ type: 'unsubscribe', topic: 'seller:me' })
    subscribedSeller = false
  }
}

/** この商品の人数をライブで見たい。返す関数を呼ぶとやめる */
function watchItem(id: string): () => void {
  wanted.set(id, (wanted.get(id) ?? 0) + 1)
  ensure()
  scheduleSync()
  return () => {
    const n = (wanted.get(id) ?? 1) - 1
    if (n > 0) {
      wanted.set(id, n)
      return
    }
    wanted.delete(id)
    labels.delete(id) // 古い値を残さない（次に見るときは、つなぎ直したあとの最新が届く）
    ensure()
    scheduleSync()
  }
}

/** 自分の出品中の商品の人数をライブで見たい */
function watchSeller(): () => void {
  sellerRefs++
  ensure()
  scheduleSync()
  return () => {
    sellerRefs--
    if (sellerRefs === 0) seller = null
    ensure()
    scheduleSync()
  }
}

// ---- 画面から使う部品 ----

/** 「19人」→ 19。「少数」・null などは null */
function peopleOf(label: string | null | undefined): number | null {
  const m = label ? /^(\d+)人$/.exec(label) : null
  return m ? Number(m[1]) : null
}

/**
 * 商品の「探している人」の言葉。
 * REST の値（initial）は「見ている人の行動を外した」人数だが、WebSocket が送るのは見ている人を外さない人数。
 * そのまま差しかえると、自分で探したことのある人には 19人 → 20人 と食い違って見える（2026-11-14 本番で確認）。
 * そこで、最初に届いたライブの値を基準にして、そこからの増減だけを REST の値に足す（増えたときに光って数え上げるのは今までどおり）。
 * 数字どうしで比べられないとき（「少数」など）は、ライブの値をそのまま使う。enabled=false なら何もしない（つながない）。
 */
export function useLiveLabel(itemId: string, initial: string | null | undefined, enabled = true): string | null | undefined {
  useEffect(() => (enabled ? watchItem(itemId) : undefined), [itemId, enabled])
  const live = useSyncExternalStore(subscribe, () => (enabled ? labels.get(itemId) : undefined))
  const base = useRef<{ itemId: string; n: number | null } | null>(null)
  if (live === undefined) return initial
  if (base.current === null || base.current.itemId !== itemId) base.current = { itemId, n: peopleOf(live) }
  const start = peopleOf(initial)
  const now = peopleOf(live)
  if (start === null || now === null || base.current.n === null) return live
  const n = start + (now - base.current.n)
  return n >= 3 ? `${n}人` : live // 3 人未満になるときはサーバーの言葉（「少数」など）に任せる
}

/** WebSocket がつながっているか（「● ライブ」の点を出すかどうか） */
export function useLiveConnected(): boolean {
  return useSyncExternalStore(subscribe, () => connected)
}

/** 出品者の分析：自分の出品中の商品の合計と商品ごとの人数。まだ届いていなければ data は null */
export function useLiveSeller(enabled = true): { data: SellerLive | null; live: boolean } {
  useEffect(() => (enabled ? watchSeller() : undefined), [enabled])
  const data = useSyncExternalStore(subscribe, () => seller)
  const live = useSyncExternalStore(subscribe, () => connected)
  return { data: enabled ? data : null, live: enabled && live }
}
