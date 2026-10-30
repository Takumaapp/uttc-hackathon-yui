// さがすの条件（キーワード・絞り込み・並び替え）と URL のクエリを行き来させる。
// 条件を URL に入れておくと、戻る・進む・リンクの共有でも同じ検索が出る。
import type { GenderTarget, SortKey } from './types'

export type Filters = {
  category: string | null
  colors: string[]
  materials: string[]
  gender: Exclude<GenderTarget, 'unisex'> | null
  height: number | null
  size: string | null
  conditionMin: number | null
  priceMin: number | null
  priceMax: number | null
}

export type SearchState = { q: string; sort: SortKey; filters: Filters }

export const emptyFilters: Filters = {
  category: null,
  colors: [],
  materials: [],
  gender: null,
  height: null,
  size: null,
  conditionMin: null,
  priceMin: null,
  priceMax: null,
}

/** 並び替え（試作 docs/wireframe と同じ 7 つ。さがすの最初はおすすめ順） */
export const sorts: { key: SortKey; label: string; note: string }[] = [
  { key: 'rec', label: 'おすすめ順', note: 'あなたの身長・よく着る服に合う物、探している人が多い物、新しい物を合わせて並べます' },
  { key: 'new', label: '新着順', note: '新しく出品された順です' },
  { key: 'price_asc', label: '安い順', note: '価格の安い順です' },
  { key: 'price_desc', label: '高い順', note: '価格の高い順です' },
  { key: 'likes', label: 'いいねが多い順', note: 'いいねの数が多い順です' },
  { key: 'views', label: '閲覧数が多い順', note: '同じ人の閲覧は1回と数えます' },
  { key: 'demand', label: '探している人が多い順', note: '同じ色・カテゴリを探している人の数です（ホットのランキングより）' },
]

export const DEFAULT_SORT: SortKey = 'rec'

/** 価格帯の選択肢（試作と同じ） */
export const priceBands: { label: string; min: number | null; max: number | null }[] = [
  { label: '〜3,000円', min: null, max: 3000 },
  { label: '3,000〜6,000円', min: 3000, max: 6000 },
  { label: '6,000〜10,000円', min: 6000, max: 10000 },
  { label: '10,000円〜', min: 10000, max: null },
]

export const sizeOptions = ['XS', 'S', 'M', 'L', 'XL', 'XXL', 'F']
export const heightOptions = [155, 160, 165, 170, 175, 180]

const int = (v: string | null): number | null => {
  if (v == null || v === '') return null
  const n = Number(v)
  return Number.isInteger(n) ? n : null
}
const list = (v: string | null): string[] => (v ? [...new Set(v.split(',').filter(Boolean))] : [])

export function parseSearch(sp: URLSearchParams): SearchState {
  const sort = sp.get('sort') as SortKey | null
  const gender = sp.get('gender')
  return {
    q: sp.get('q') ?? '',
    sort: sort && sorts.some((s) => s.key === sort) ? sort : DEFAULT_SORT,
    filters: {
      category: sp.get('category') || null,
      colors: list(sp.get('color')),
      materials: list(sp.get('material')),
      gender: gender === 'mens' || gender === 'womens' ? gender : null,
      height: int(sp.get('height')),
      size: sp.get('size') || null,
      conditionMin: int(sp.get('conditionMin')),
      priceMin: int(sp.get('priceMin')),
      priceMax: int(sp.get('priceMax')),
    },
  }
}

/** URL 用。初めの値（おすすめ順・空の条件）は入れない */
export function toQuery(s: SearchState): URLSearchParams {
  const q = new URLSearchParams()
  const f = s.filters
  if (s.q.trim()) q.set('q', s.q.trim())
  if (f.category) q.set('category', f.category)
  if (f.colors.length) q.set('color', f.colors.join(','))
  if (f.materials.length) q.set('material', f.materials.join(','))
  if (f.gender) q.set('gender', f.gender)
  if (f.height != null) q.set('height', String(f.height))
  if (f.size) q.set('size', f.size)
  if (f.conditionMin != null) q.set('conditionMin', String(f.conditionMin))
  if (f.priceMin != null) q.set('priceMin', String(f.priceMin))
  if (f.priceMax != null) q.set('priceMax', String(f.priceMax))
  if (s.sort !== DEFAULT_SORT) q.set('sort', s.sort)
  return q
}

/** API（GET /items）用。並び替えはいつも送る（API の既定は新着順のため） */
export function toApiQuery(s: SearchState, cursor: string | null, limit: number): URLSearchParams {
  const q = toQuery(s)
  q.set('sort', s.sort)
  q.set('limit', String(limit))
  if (cursor) q.set('cursor', cursor)
  return q
}

export function hasCondition(s: SearchState): boolean {
  return s.q.trim() !== '' || filterCount(s.filters) > 0
}

export function filterCount(f: Filters): number {
  return (
    (f.category ? 1 : 0) +
    f.colors.length +
    f.materials.length +
    (f.gender ? 1 : 0) +
    (f.height != null ? 1 : 0) +
    (f.size ? 1 : 0) +
    (f.conditionMin != null ? 1 : 0) +
    (f.priceMin != null || f.priceMax != null ? 1 : 0)
  )
}

export function priceLabel(min: number | null, max: number | null): string {
  const y = (n: number) => n.toLocaleString('ja-JP')
  if (min != null && max != null) return `${y(min)}〜${y(max)}円`
  if (min != null) return `${y(min)}円〜`
  if (max != null) return `〜${y(max)}円`
  return ''
}
