// たたんでおける区切り（初めは閉じる）。見出しのボタンが aria-expanded で開閉を伝える。
// 閉じていても中身は消さず hidden にするだけ（中の部品は読み込んだまま。#リンクで開くこともできる）。
import { useId, useState, type ReactNode } from 'react'

type Props = {
  title: string
  /** 見出しの右に出す短い補足（件数など） */
  hint?: string
  children: ReactNode
  /** 親から開け閉めするとき（なければ自分で持つ） */
  open?: boolean
  onToggle?: (open: boolean) => void
  id?: string
  /** 最初から開いておく（open を渡さないときだけ効く） */
  defaultOpen?: boolean
}

export function Disclosure({ title, hint, children, open, onToggle, id, defaultOpen = false }: Props) {
  const [own, setOwn] = useState(defaultOpen)
  const isOpen = open ?? own
  const panelId = useId()
  return (
    <section className="disc" id={id}>
      <button
        type="button"
        className="disc-btn"
        aria-expanded={isOpen}
        aria-controls={panelId}
        onClick={() => {
          setOwn(!isOpen)
          onToggle?.(!isOpen)
        }}
      >
        <span className="disc-t">{title}</span>
        {hint && <span className="disc-hint">{hint}</span>}
        <span className="disc-chev" aria-hidden="true">
          ›
        </span>
      </button>
      <div id={panelId} className="disc-body" hidden={!isOpen}>
        {children}
      </div>
    </section>
  )
}
