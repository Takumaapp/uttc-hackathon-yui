// 画面の下に少しのあいだ出す短いお知らせ（例：「自分の商品にはいいねできません」）。
// どの画面からでも showToast(...) で出せる。表示は components/Toast.tsx。

type Listener = (message: string) => void

const listeners = new Set<Listener>()

export function showToast(message: string) {
  for (const l of listeners) l(message)
}

export function onToast(l: Listener): () => void {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}
