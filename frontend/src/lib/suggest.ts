// さがすの検索候補（GET /api/search/suggest）と、「最近の検索」（この端末の localStorage だけ。サーバーには送らない）。
import { api } from './api'
import { emptyFilters, type Filters } from './search'

export type SuggestKind = 'genre' | 'query' | 'brand' | 'category'

/** 候補を選んだときに当てる条件（サーバーが決める） */
export type SuggestApply = {
  q?: string
  category?: string
  colors?: string[]
  gender?: 'mens' | 'womens'
  height?: number
}

/** 候補の 1 件。people / peopleLabel は 3 人以上のときだけ入る（少数のときはキーごとない） */
export type SuggestItem = {
  text: string
  kind: SuggestKind
  peopleLabel?: string
  people?: number
  query: SuggestApply
}

export function fetchSuggest(q: string, signal: AbortSignal): Promise<SuggestItem[]> {
  const p = new URLSearchParams({ limit: '8' })
  if (q.trim()) p.set('q', q.trim())
  return api<{ items: SuggestItem[] }>('GET', `/search/suggest?${p}`, undefined, signal).then((r) => r.items)
}

/** 候補を選んだあとの検索条件。キーワードだけの候補は今の絞り込みを残し、条件つきの候補は絞り込みを置きかえる */
export function applySuggest(s: SuggestItem, current: Filters): { q: string; filters: Filters } {
  const a = s.query
  if (a.category || a.colors?.length || a.gender || a.height != null) {
    return {
      q: a.q ?? '',
      filters: {
        ...emptyFilters,
        category: a.category ?? null,
        colors: a.colors ?? [],
        gender: a.gender ?? null,
        height: a.height ?? null,
      },
    }
  }
  return { q: a.q ?? s.text, filters: current }
}

// ---- 最近の検索（端末の中だけ。読めない・書けない環境でも検索は動く） ----
const RECENT_KEY = 'search-recent'
const RECENT_MAX = 5

export function loadRecent(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string').slice(0, RECENT_MAX) : []
  } catch {
    return []
  }
}

function saveRecent(list: string[]): string[] {
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(list))
  } catch {
    /* 保存できなくても検索は続ける */
  }
  return list
}

/** 新しい順に先頭へ入れる（同じ言葉は 1 つにまとめる）。保存後の一覧を返す */
export function addRecent(text: string): string[] {
  const t = text.trim()
  if (!t) return loadRecent()
  return saveRecent([t, ...loadRecent().filter((x) => x !== t)].slice(0, RECENT_MAX))
}

export function removeRecent(text: string): string[] {
  return saveRecent(loadRecent().filter((x) => x !== text))
}

export function clearRecent(): string[] {
  return saveRecent([])
}

// ---- 一致した部分の強調 ----
// 全角・半角、大文字・小文字、カタカナ・ひらがなの違いを無視して比べる（サーバーと同じ考え方）。
// 文字の数が変わらないよう 1 文字ずつ直す。
function fold(ch: string): string {
  const c = ch.normalize('NFKC').toLowerCase()
  const f = c.length === 1 ? c : ch.toLowerCase()
  const code = f.charCodeAt(0)
  return code >= 0x30a1 && code <= 0x30f6 ? String.fromCharCode(code - 0x60) : f[0]
}
const foldAll = (s: string) => Array.from(s, fold).join('')

/** text を「一致していない部分／一致した部分」に分ける（q の空白で区切った言葉それぞれを探す） */
export function highlightParts(text: string, q: string): { s: string; hit: boolean }[] {
  const chars = Array.from(text)
  const hay = chars.map(fold).join('')
  const mark = new Array<boolean>(chars.length).fill(false)
  for (const tok of foldAll(q).split(/\s+/).filter(Boolean)) {
    const i = hay.indexOf(tok)
    if (i >= 0) for (let k = i; k < i + tok.length; k++) mark[k] = true
  }
  const out: { s: string; hit: boolean }[] = []
  chars.forEach((c, i) => {
    const last = out[out.length - 1]
    if (last && last.hit === mark[i]) last.s += c
    else out.push({ s: c, hit: mark[i] })
  })
  return out
}
