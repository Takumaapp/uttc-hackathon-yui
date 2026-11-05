// さがすの入力欄と、検索候補の一覧（コンボボックス）。
// 入力中：候補（人数つき）。空で選んだとき：最近の検索（この端末だけ）と、いま探されているもの。
// 候補を取るだけでは需要ログは書かれない（検索を実行したときだけ、これまでどおりサーバーが記録する）。
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { addRecent, clearRecent, fetchSuggest, highlightParts, loadRecent, removeRecent, type SuggestItem } from '../lib/suggest'
import { FlameIcon } from './Icons'

type RecentRow = { id: string; group: 'recent'; text: string }
type ItemRow = { id: string; group: 'trending' | 'suggest'; item: SuggestItem }
type Row = RecentRow | ItemRow

const DEBOUNCE_MS = 150

type Props = {
  value: string
  onChange: (v: string) => void
  /** 文字をそのまま検索する（最近の検索を選んだとき） */
  onSearchText: (text: string) => void
  /** 候補を選んだ */
  onPick: (item: SuggestItem) => void
  /** Enter（候補を選んでいないとき）で、フォームの送信を使う */
  children?: ReactNode
}

export function SearchSuggest({ value, onChange, onSearchText, onPick, children }: Props) {
  const uid = useId()
  const listId = `${uid}-list`
  const inputRef = useRef<HTMLInputElement>(null)
  const wrapRef = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const [recent, setRecent] = useState<string[]>([])
  const [trending, setTrending] = useState<SuggestItem[]>([])
  // 入力中の候補は「どの言葉の結果か」と一緒に持つ（古い結果を出さない）
  const [found, setFound] = useState<{ q: string; items: SuggestItem[] } | null>(null)

  const q = value.trim()

  // 候補を取る：入力が止まって 150ms 後。次の入力で古い通信は abort する。空のときは「いま探されている」。
  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    const t = window.setTimeout(
      () => {
        fetchSuggest(q, ctrl.signal).then(
          (items) => {
            if (q === '') setTrending(items)
            else setFound({ q, items })
          },
          () => {}, // 出せなくても検索はできるので、気にしない（abort も含む）
        )
      },
      q === '' ? 0 : DEBOUNCE_MS,
    )
    return () => {
      window.clearTimeout(t)
      ctrl.abort()
    }
  }, [q, open])

  const rows: Row[] = []
  if (q === '') {
    recent.forEach((text, i) => rows.push({ id: `${uid}-r${i}`, group: 'recent', text }))
    trending.forEach((item, i) => rows.push({ id: `${uid}-t${i}`, group: 'trending', item }))
  } else if (found?.q === q) {
    found.items.forEach((item, i) => rows.push({ id: `${uid}-s${i}`, group: 'suggest', item }))
  }
  const shown = open && rows.length > 0
  const activeRow = shown && active >= 0 && active < rows.length ? rows[active] : null

  function show() {
    setRecent(loadRecent())
    setOpen(true)
    setActive(-1)
  }
  function close() {
    setOpen(false)
    setActive(-1)
  }

  function choose(row: Row) {
    close()
    inputRef.current?.blur() // スマホのキーボードを閉じる
    if (row.group === 'recent') {
      onChange(row.text)
      addRecent(row.text)
      onSearchText(row.text)
      return
    }
    // 言葉で探す候補（検索ワード・ブランド）は「最近の検索」に残す。条件つきの候補（ジャンル・カテゴリ）は残さない
    if (row.item.kind === 'query' || row.item.kind === 'brand') addRecent(row.item.query.q ?? row.item.text)
    onPick(row.item)
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      if (!open) show()
      if (rows.length === 0) return
      e.preventDefault()
      const d = e.key === 'ArrowDown' ? 1 : -1
      setActive((a) => (a < 0 ? (d === 1 ? 0 : rows.length - 1) : (a + d + rows.length) % rows.length))
    } else if (e.key === 'Enter' && activeRow) {
      e.preventDefault() // 選んだ候補で検索する（フォームの送信は使わない）
      choose(activeRow)
    } else if (e.key === 'Escape' && open) {
      e.preventDefault()
      close()
    }
  }

  // スクロールで選んだ行が見えるように
  useEffect(() => {
    if (activeRow) document.getElementById(activeRow.id)?.scrollIntoView({ block: 'nearest' })
  }, [activeRow])

  const hasRecent = q === '' && recent.length > 0
  const recentRows = rows.filter((r): r is RecentRow => r.group === 'recent')
  const otherRows = rows.filter((r): r is ItemRow => r.group !== 'recent')

  return (
    <div
      className="sg"
      ref={wrapRef}
      onBlur={(e) => {
        if (!wrapRef.current?.contains(e.relatedTarget as Node | null)) close()
      }}
    >
      <div className="sbox">
        <span aria-hidden="true">⌕</span>
        <input
          ref={inputRef}
          type="search"
          role="combobox"
          aria-expanded={shown}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={activeRow?.id}
          value={value}
          onChange={(e) => {
            onChange(e.target.value)
            setOpen(true)
            setActive(-1)
          }}
          onFocus={show}
          onClick={() => !open && show()}
          onKeyDown={onKeyDown}
          placeholder="例：黒 ジャケット 170cm"
          aria-label="キーワード"
          enterKeyHint="search"
          autoComplete="off"
        />
      </div>
      {children}
      <p className="visually-hidden" role="status" aria-live="polite">
        {shown && q !== '' ? `検索候補が${rows.length}件あります` : ''}
      </p>
      {shown && (
        // 一覧の中をタップしても入力欄のフォーカスを外さない（キーボードが閉じて一覧が消えるのを防ぐ）
        <div className="sg-panel" id={listId} role="listbox" aria-label="検索候補" onMouseDown={(e) => e.preventDefault()}>
          {hasRecent && (
            <section className="sg-group" aria-labelledby={`${uid}-rh`} role="group">
              <div className="sg-head">
                <h2 id={`${uid}-rh`}>最近の検索</h2>
                <button type="button" className="sg-clear" onClick={() => { setRecent(clearRecent()); setActive(-1) }}>
                  すべて消す
                </button>
              </div>
              {recentRows.map((r) => (
                <div className="sg-line" key={r.id} role="presentation">
                  <div
                    id={r.id}
                    role="option"
                    aria-selected={activeRow?.id === r.id}
                    className={`sg-opt${activeRow?.id === r.id ? ' on' : ''}`}
                    onClick={() => choose(r)}
                  >
                    <span className="sg-ic" aria-hidden="true">
                      ↺
                    </span>
                    <span className="sg-text">{r.text}</span>
                  </div>
                  <button
                    type="button"
                    className="sg-del"
                    aria-label={`「${r.text}」を最近の検索から消す`}
                    onClick={() => {
                      setRecent(removeRecent(r.text))
                      setActive(-1)
                      inputRef.current?.focus()
                    }}
                  >
                    <span aria-hidden="true">✕</span>
                  </button>
                </div>
              ))}
            </section>
          )}
          {otherRows.length > 0 && (
            <section className="sg-group" aria-labelledby={q === '' ? `${uid}-th` : undefined} role="group" aria-label={q === '' ? undefined : '候補'}>
              {q === '' && (
                <div className="sg-head">
                  <h2 id={`${uid}-th`}>いま探されている</h2>
                </div>
              )}
              {otherRows.map((r) => (
                  <div className="sg-line" key={r.id} role="presentation">
                    <div
                      id={r.id}
                      role="option"
                      aria-selected={activeRow?.id === r.id}
                      className={`sg-opt${activeRow?.id === r.id ? ' on' : ''}`}
                      onClick={() => choose(r)}
                    >
                      <span className="sg-text">
                        {highlightParts(r.item.text, q).map((p, i) => (p.hit ? <mark key={i}>{p.s}</mark> : <span key={i}>{p.s}</span>))}
                      </span>
                      {r.item.peopleLabel && (
                        // 3 人以上のときだけ（サーバーは少数のとき peopleLabel を返さない）
                        <span className="dem-tag">
                          <FlameIcon size={13} />
                          <span>{r.item.peopleLabel}が探しています</span>
                        </span>
                      )}
                    </div>
                  </div>
              ))}
            </section>
          )}
        </div>
      )}
    </div>
  )
}
