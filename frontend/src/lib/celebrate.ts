// 「やった！」の瞬間（購入・売れた・交渉の承認・出品）に、小さな紙吹雪と一言を出す。
// どの画面からでも celebrate(...) で出せる。表示は components/Celebration.tsx（toast と同じ形）。

type Listener = (message: string) => void

const listeners = new Set<Listener>()

export function celebrate(message: string) {
  for (const l of listeners) l(message)
}

export function onCelebrate(l: Listener): () => void {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

/** 同じ出来事で 2 回出さない（再読み込み・戻るで何度も祝わない）。覚えられないときは毎回出す */
export function celebrateOnce(key: string, message: string) {
  try {
    const k = `celebrated:${key}`
    if (sessionStorage.getItem(k)) return
    sessionStorage.setItem(k, '1')
  } catch {
    // 覚えられなくても祝う
  }
  celebrate(message)
}
