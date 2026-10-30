// 「公式の情報をAIで調べる」（出品フォームの中。POST /ai/official-info）。
// AI が Google 検索で調べた「その型の公式の情報」（素材・定価など）を、チェックボックスつきで見せる。
// 最初はどれもチェックしない。出品者がチェックしたものだけを、説明文の最後に【公式の情報】として足す。
// （DM の AI 自動回答はウェブを検索しない。説明文に足した情報なら、DM の質問にも使える）
import { useState } from 'react'
import { ApiError } from '../lib/api'
import { requestOfficialInfo } from '../lib/officialInfo'
import type { OfficialInfoResponse, SearchSuggestions } from '../lib/types'

/** 説明文の上限（出品の入力チェック・DB と同じ） */
const MAX_DESCRIPTION = 1000
const HEADING = '【公式の情報】'

type State =
  | { status: 'idle' }
  | { status: 'running' }
  | { status: 'error'; message: string }
  | { status: 'done'; result: OfficialInfoResponse }

type Props = {
  brand: string
  title: string
  categoryCode: string
  description: string
  /** 説明文を書きかえる（足したあとの全文を渡す） */
  onDescriptionChange: (next: string) => void
}

/** 文字数（サーバーと同じく、絵文字なども 1 文字と数える） */
const charCount = (s: string) => Array.from(s).length

export function OfficialInfoPanel({ brand, title, categoryCode, description, onDescriptionChange }: Props) {
  const [modelNumber, setModelNumber] = useState('')
  const [state, setState] = useState<State>({ status: 'idle' })
  const [checked, setChecked] = useState<Set<number>>(new Set())
  const [added, setAdded] = useState<Set<number>>(new Set())
  const [note, setNote] = useState<{ kind: 'ok' | 'warn'; text: string } | null>(null)

  const canRun = brand.trim() !== '' && state.status !== 'running'

  async function run() {
    if (!canRun) return
    setState({ status: 'running' })
    setChecked(new Set())
    setAdded(new Set())
    setNote(null)
    try {
      const result = await requestOfficialInfo({
        brand: brand.trim(),
        title: title.trim() || undefined,
        categoryCode: categoryCode || undefined,
        modelNumber: modelNumber.trim() || undefined,
      })
      setState({ status: 'done', result })
    } catch (err) {
      let message = '公式の情報を調べられませんでした。もう一度試すか、説明はそのまま手で書いてください。'
      if (err instanceof ApiError && err.status === 429) message = err.message // 回数の上限（1 人 1 時間・アプリ全体の 1 日）
      else if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') {
        message = err.fields.brand === 'required' ? 'ブランドを入れてください。' : 'ブランド・商品名・型番が長すぎます。短くしてください。'
      } else if (err instanceof ApiError && err.status === 0) message = err.message
      setState({ status: 'error', message })
    }
  }

  function toggle(i: number) {
    setChecked((s) => {
      const next = new Set(s)
      if (next.has(i)) next.delete(i)
      else next.add(i)
      return next
    })
    setNote(null)
  }

  function appendChecked() {
    if (state.status !== 'done') return
    const facts = state.result.facts
    const picked = [...checked].sort((a, b) => a - b).filter((i) => !added.has(i))
    // 同じ行がもう説明文にあれば、もう一度は足さない
    const lines = picked.map((i) => `・${facts[i].label}：${facts[i].value}`).filter((l) => !description.includes(l))
    if (lines.length === 0) {
      setNote({ kind: 'warn', text: 'チェックした情報は、もう説明文に入っています。' })
      return
    }
    const base = description.replace(/\s+$/, '')
    // 見出しがまだなければ付ける（2 回目からは、見出しの下に続けて足す）
    const block = base.includes(HEADING) ? lines.join('\n') : `${HEADING}\n${lines.join('\n')}`
    const next = base === '' ? block : `${base}\n${base.includes(HEADING) ? '' : '\n'}${block}`
    const over = charCount(next) - MAX_DESCRIPTION
    if (over > 0) {
      setNote({
        kind: 'warn',
        text: `説明文が${MAX_DESCRIPTION}文字を超えてしまうため、足せませんでした（${over}文字オーバー）。チェックを減らすか、説明文を短くしてください。`,
      })
      return
    }
    onDescriptionChange(next)
    setAdded((s) => new Set([...s, ...picked]))
    setChecked(new Set())
    setNote({ kind: 'ok', text: `${lines.length}件を説明文の最後に足しました。説明文で確かめてください。` })
  }

  return (
    <section className="official stack-s" aria-labelledby="official-h">
      <div className="field">
        <label htmlFor="model-number">
          型番・モデル名<span className="hint">任意。タグに書いてあれば、公式の情報を探しやすくなります</span>
        </label>
        <input id="model-number" type="text" maxLength={50} placeholder="例：NP62236" value={modelNumber}
          onChange={(e) => setModelNumber(e.target.value)} />
      </div>
      <button type="button" className="btn secondary block" onClick={() => void run()} disabled={!canRun}>
        {state.status === 'running' ? 'AIが調べています…' : state.status === 'done' ? '公式の情報をもう一度調べる' : '公式の情報をAIで調べる'}
      </button>
      {brand.trim() === '' && <p className="hint center-text">ブランドを入れると押せます</p>}
      {state.status === 'running' && (
        <p className="hint center-text" role="status">
          Google 検索でメーカーやお店のページを調べています（10秒ほどかかります）
        </p>
      )}
      {state.status === 'error' && (
        <div className="ai-banner warn" role="alert">
          <div>
            <b>{state.message}</b>
          </div>
        </div>
      )}
      {state.status === 'done' && (
        <>
          <div className="card official-card">
            <h3 id="official-h" className="official-h">
              AIが調べた公式の情報（確認してください）
            </h3>
            {state.result.facts.length === 0 ? (
              <p className="muted">
                公式の情報は見つかりませんでした。型番やモデル名（タグに書いてあることが多いです）を入れると、見つかりやすくなります。
              </p>
            ) : (
              <>
                <p className="hint">
                  中古品は、公式の情報と違うことがあります（縮み・色あせ・付属品がない など）。実物と見比べて、合っているものだけチェックしてください。
                </p>
                <ul className="official-list">
                  {state.result.facts.map((f, i) => (
                    <li key={`${f.label}-${i}`} className={added.has(i) ? 'added' : undefined}>
                      <label className="official-row">
                        <input type="checkbox" checked={checked.has(i) || added.has(i)} disabled={added.has(i)}
                          onChange={() => toggle(i)} />
                        <span className="official-text">
                          <b>{f.label}</b>
                          <span>{f.value}</span>
                        </span>
                      </label>
                      <a className="official-src" href={f.sourceUrl} target="_blank" rel="noopener noreferrer">
                        出典：{f.sourceTitle}（新しいタブで開く）
                      </a>
                      {added.has(i) && <span className="hint">説明文に足しました</span>}
                    </li>
                  ))}
                </ul>
                <button type="button" className="btn primary block" onClick={appendChecked}
                  disabled={[...checked].every((i) => added.has(i))}>
                  チェックしたものを説明文に足す
                </button>
              </>
            )}
            {note && (
              <p className={note.kind === 'warn' ? 'field-error' : 'hint'} role={note.kind === 'warn' ? 'alert' : 'status'}>
                {note.text}
              </p>
            )}
          </div>
          {state.result.searchSuggestions && <GoogleSearchSuggestions s={state.result.searchSuggestions} />}
        </>
      )}
    </section>
  )
}

/**
 * Google 検索の候補（Google の決まりで、検索に基づく答えを見せるときは必ず一緒に、中身を変えずに見せる）。
 *
 * Google が作った HTML（renderedContent）は、この画面の文書には入れず、sandbox つきの iframe（srcdoc）の中に出す。
 * - allow-scripts は付けない：中身は HTML と CSS だけで（スクリプトはない）、候補の横スクロールも CSS で動くため
 * - allow-popups と allow-popups-to-escape-sandbox：候補をタップしたら Google の検索結果を新しいタブで開く
 *   （<base target="_blank"> を外側に置いて、リンクを新しいタブで開かせる。renderedContent 自体は書きかえない）
 * - allow-same-origin も付けないので、中からこの画面（ログインの情報など）には触れない
 */
function GoogleSearchSuggestions({ s }: { s: SearchSuggestions }) {
  const srcDoc =
    '<!doctype html><html><head><meta charset="utf-8"><base target="_blank">' +
    '<style>html,body{margin:0;padding:0}</style></head><body>' +
    s.renderedContent +
    '</body></html>'
  return (
    <iframe
      className="search-suggest"
      title="Google 検索の候補"
      sandbox="allow-popups allow-popups-to-escape-sandbox"
      srcDoc={srcDoc}
      referrerPolicy="no-referrer"
    />
  )
}
