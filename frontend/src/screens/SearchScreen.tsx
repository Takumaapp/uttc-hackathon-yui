// さがす：キーワード・絞り込み・並び替えで商品を探す（GET /api/items）。
// 条件はすべて URL のクエリに入れる（戻る・進む・共有で同じ検索が出る）。最初の並び替えは「おすすめ順」。
// 0 件のときも、条件は需要として売り手に届く（サーバーが search_events に記録する）。
import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { CondText } from '../components/CondText'
import { FilterSheet } from '../components/FilterSheet'
import { ItemCard } from '../components/ItemCard'
import { PageHeader } from '../components/PageHeader'
import { RelaxedSimilar } from '../components/RelaxedSimilar'
import { SearchDemand } from '../components/SearchDemand'
import { SearchSuggest } from '../components/SearchSuggest'
import { VoiceSearch } from '../components/VoiceSearch'
import { api } from '../lib/api'
import { conditionLabels, genderTargetLabels, swatch } from '../lib/labels'
import { useMasters, type Masters } from '../lib/masters'
import {
  emptyFilters,
  filterCount,
  hasCondition,
  parseSearch,
  priceLabel,
  sorts,
  toApiQuery,
  toQuery,
  type Filters,
  type SearchState,
} from '../lib/search'
import { addRecent, applySuggest, type SuggestItem } from '../lib/suggest'
import { voiceToSearch, type VoiceResult } from '../lib/voice'
import { wantedNewPath } from '../lib/wanted'
import type { DemandGenre, ItemSummary, Me, Normalized, RankingsResponse, SearchResponse, SortKey } from '../lib/types'

const PAGE_SIZE = 20

type Results = { key: string; items: ItemSummary[]; cursor: string | null; normalized: Normalized | null; total: number; recorded: boolean }

export function SearchScreen({ me }: { me: Me }) {
  const [sp, setSp] = useSearchParams()
  const spKey = sp.toString()
  const state = useMemo(() => parseSearch(new URLSearchParams(spKey)), [spKey])
  const { masters } = useMasters()

  const [qInput, setQInput] = useState(state.q)
  const [sheetOpen, setSheetOpen] = useState(false)
  // 結果は「どの条件の結果か（key）」と一緒に持つ。条件が変わったら、新しい結果が届くまで読み込み中にする
  const [results, setResults] = useState<Results | null>(null)
  const [loadError, setLoadError] = useState<{ key: string; message: string } | null>(null)
  const [moreLoading, setMoreLoading] = useState(false)
  const [moreError, setMoreError] = useState<{ key: string; message: string } | null>(null)

  // URL が変わったら（戻る・進むも）入力欄をそろえる
  const [syncedQ, setSyncedQ] = useState(state.q)
  if (syncedQ !== state.q) {
    setSyncedQ(state.q)
    setQInput(state.q)
  }

  const apiKey = toApiQuery(state, null, PAGE_SIZE).toString()
  useEffect(() => {
    let alive = true
    api<SearchResponse>('GET', `/items?${apiKey}`).then(
      (r) => {
        if (alive)
          setResults({ key: apiKey, items: r.items, cursor: r.nextCursor, normalized: r.normalized, total: r.totalApprox, recorded: r.demandRecorded })
      },
      (err: unknown) => {
        if (alive) setLoadError({ key: apiKey, message: err instanceof Error ? err.message : '読み込めませんでした。' })
      },
    )
    return () => {
      alive = false
    }
  }, [apiKey])

  const current = results?.key === apiKey ? results : null
  const error = loadError?.key === apiKey ? loadError.message : moreError?.key === apiKey ? moreError.message : null
  const loading = moreLoading || (current == null && loadError?.key !== apiKey)

  const go = useCallback((next: SearchState) => setSp(toQuery(next)), [setSp])
  const setFilters = (patch: Partial<Filters>) => go({ ...state, filters: { ...state.filters, ...patch } })

  function submit(e: FormEvent) {
    e.preventDefault()
    ;(document.activeElement as HTMLElement | null)?.blur() // スマホのキーボードを閉じる
    addRecent(qInput)
    go({ ...state, q: qInput })
  }

  // 声で探す：聞き取った条件で検索し直す（URL が変わると、ふつうの検索と同じ道で GET /api/items が呼ばれ、需要も 1 回だけ記録される）
  function applyVoice(r: VoiceResult) {
    const next = voiceToSearch(r, state.sort)
    setQInput(next.q)
    go(next)
  }

  // 検索候補（人数つき）を選んだ：条件つきの候補は絞り込みごと、言葉の候補は今の絞り込みを残して検索する
  function pickSuggest(item: SuggestItem) {
    const next = applySuggest(item, state.filters)
    setQInput(next.q)
    go({ ...state, ...next })
  }

  async function more() {
    if (!current?.cursor) return
    setMoreLoading(true)
    setMoreError(null)
    try {
      const r = await api<SearchResponse>('GET', `/items?${toApiQuery(state, current.cursor, PAGE_SIZE)}`)
      setResults((prev) => prev && prev.key === apiKey ? { ...prev, items: [...prev.items, ...r.items], cursor: r.nextCursor } : prev)
    } catch (err) {
      setMoreError({ key: apiKey, message: err instanceof Error ? err.message : '読み込めませんでした。' })
    } finally {
      setMoreLoading(false)
    }
  }

  const closeSheet = useCallback(() => setSheetOpen(false), [])
  const searching = hasCondition(state)
  const count = filterCount(state.filters)
  const sortInfo = sorts.find((s) => s.key === state.sort)!
  const items = current?.items ?? []
  const zero = !loading && !error && current != null && items.length === 0

  return (
    <main className="screen tabbed">
      <PageHeader title="さがす" />

      <form className="sform" role="search" onSubmit={submit}>
        <SearchSuggest
          value={qInput}
          onChange={setQInput}
          onSearchText={(text) => go({ ...state, q: text })}
          onPick={pickSuggest}
        >
          <VoiceSearch onResult={applyVoice} />
          <button type="submit" className="btn primary sm">
            検索
          </button>
        </SearchSuggest>
      </form>

      {/* 「届きます」の説明は、まだ検索していないときだけ（検索したあとは、結果の上の帯が同じことを伝える。結果を上に寄せるため。2026-11-16） */}
      {!searching && (
        <p className="note seek-note">
          {me.demandOptOut
            ? '「需要に含めない」設定なので、あなたの検索は出品者に届きません。'
            : 'あなたの検索は、名前を伏せて『探している人 1人』として出品者に届きます。'}
        </p>
      )}
      {!zero && !searching && (
        <Link to={wantedNewPath(toQuery(state))} className="seek-wanted">
          見つからないときは「探してます」を投稿 ›
        </Link>
      )}

      <div className="chips">
        <button type="button" className="chip" aria-haspopup="dialog" onClick={() => setSheetOpen(true)} disabled={!masters}>
          絞り込み{count > 0 && <span className="cnt">{count}</span>}
        </button>
        {masters && <FilterChips masters={masters} filters={state.filters} onChange={setFilters} />}
      </div>

      {current?.normalized && masters && <AINote normalized={current.normalized} masters={masters} q={state.q} />}

      {!searching && <PopularConditions onPick={(f) => go({ ...state, filters: f })} />}

      {zero && searching ? (
        <>
          <ZeroResult state={state} masters={masters} normalized={current?.normalized ?? null} recorded={current?.recorded ?? false} optOut={me.demandOptOut} onClear={() => go({ q: '', sort: state.sort, filters: emptyFilters })} />
          {/* 0 件のときは、条件を少しゆるめた似た商品を下に出す（見つからなければ何も出ない） */}
          <RelaxedSimilar state={state} masters={masters} normalized={current?.normalized ?? null} />
        </>
      ) : (
        <section className="stack">
          <div className="sec-row">
            <h2 className="sec-h">
              {searching ? '検索結果' : 'すべての商品'}
              {current && <span className="muted"> {current.total}件</span>}
            </h2>
            <label className="sort">
              <span className="visually-hidden">並び替え</span>
              <select value={state.sort} aria-describedby="sort-note" onChange={(e) => go({ ...state, sort: e.target.value as SortKey })}>
                {sorts.map((s) => (
                  <option key={s.key} value={s.key}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {/* この条件を探している人（需要が見える）。検索したときだけ。3 人未満は「少数」 */}
          {searching && current && (
            <SearchDemand kind="strip" state={state} masters={masters} normalized={current.normalized} mine={current.recorded && !me.demandOptOut} />
          )}
          <p className="visually-hidden" id="sort-note">
            {sortInfo.note}
          </p>
          {zero && <p className="muted">まだ商品がありません。</p>}
          <div className="grid">
            {items.map((it) => (
              <ItemCard
                key={it.id}
                id={it.id}
                title={it.title}
                price={it.price}
                thumbnailUrl={it.thumbnailUrl}
                hasVideo={it.hasVideo}
                status={it.status}
                demandLabel={it.demandPeopleLabel}
                discountPercent={it.referenceDiscountPercent}
                reactions={{ source: 'search', likeCount: it.likeCount, likedByMe: it.likedByMe, savedByMe: it.savedByMe }}
              />
            ))}
          </div>
          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          {loading && <p className="muted center-text">読み込み中…</p>}
          {!loading && current?.cursor && (
            <button type="button" className="btn secondary block" onClick={() => void more()}>
              もっと見る
            </button>
          )}
          {/* 検索したときは、結果を見終わったところで「探してます」に誘う（上に置くと結果が下に押されていた） */}
          {searching && !loading && !current?.cursor && (
            <Link to={wantedNewPath(toQuery(state))} className="seek-wanted end">
              見つからないときは「探してます」を投稿 ›
            </Link>
          )}
        </section>
      )}

      {sheetOpen && masters && (
        <FilterSheet
          masters={masters}
          initial={state.filters}
          myHeight={me.heightCm}
          onClose={closeSheet}
          onApply={(f) => {
            setSheetOpen(false)
            go({ ...state, filters: f })
          }}
        />
      )}
    </main>
  )
}

/** 選んでいる条件を、× で外せるチップにする */
function FilterChips({ masters, filters: f, onChange }: { masters: Masters; filters: Filters; onChange: (p: Partial<Filters>) => void }) {
  const chip = (key: string, label: string, onRemove: () => void, sw?: string) => (
    <button key={key} type="button" className="chip on" aria-label={`${label}の条件を外す`} onClick={onRemove}>
      {sw && <span className="sw" style={{ background: sw }} />}
      {label} <span aria-hidden="true">×</span>
    </button>
  )
  const n = names(masters)
  return (
    <>
      {f.category && chip('cat', n.category(f.category), () => onChange({ category: null }))}
      {f.colors.map((c) => {
        const col = masters.colors.find((x) => x.code === c)
        return chip(`c-${c}`, col?.nameJa ?? c, () => onChange({ colors: f.colors.filter((x) => x !== c) }), col ? swatch(col.code, col.hex) : undefined)
      })}
      {f.materials.map((m) => chip(`m-${m}`, `素材 ${n.material(m)}`, () => onChange({ materials: f.materials.filter((x) => x !== m) })))}
      {f.gender && chip('g', genderTargetLabels[f.gender], () => onChange({ gender: null }))}
      {f.height != null && chip('h', `${f.height}cm前後`, () => onChange({ height: null }))}
      {f.size && chip('s', `サイズ ${f.size}`, () => onChange({ size: null }))}
      {f.conditionMin != null &&
        chip('cond', `${conditionLabels[f.conditionMin]}${f.conditionMin > 1 ? ' 以上' : ''}`, () => onChange({ conditionMin: null }))}
      {(f.priceMin != null || f.priceMax != null) && chip('p', priceLabel(f.priceMin, f.priceMax), () => onChange({ priceMin: null, priceMax: null }))}
    </>
  )
}

function names(masters: Masters) {
  return {
    category: (code: string) =>
      masters.categories.flatMap((p) => [p, ...(p.children ?? [])]).find((c) => c.code === code)?.nameJa ?? code,
    color: (code: string) => masters.colors.find((c) => c.code === code)?.nameJa ?? code,
    material: (code: string) => masters.materials.find((m) => m.code === code)?.nameJa ?? code,
  }
}

/** キーワードから読み取って足した条件の名前（「ブラック」「ジャケット」「170cm」など） */
function appliedNames(nz: Normalized, masters: Masters): string[] {
  const n = names(masters)
  const out: string[] = []
  for (const a of nz.applied) {
    if (a === 'color') out.push(...nz.colorCodes.map(n.color))
    if (a === 'category' && nz.categoryCode) out.push(n.category(nz.categoryCode))
    if (a === 'material') out.push(...nz.materialCodes.map(n.material))
    if (a === 'height' && nz.heightCm != null) out.push(`${nz.heightCm}cm`)
    if (a === 'gender' && nz.genderTarget) out.push(genderTargetLabels[nz.genderTarget])
  }
  return out
}

/** 「AIが表記をそろえて検索しました：「黒 ジャケット 170cm」→「ブラック／ジャケット／170cm」」 */
function AINote({ normalized: nz, masters, q }: { normalized: Normalized; masters: Masters; q: string }) {
  if (nz.from === 'none' || nz.applied.length === 0) return null
  const used = appliedNames(nz, masters)
  if (used.join('／') === q.trim()) return null // 表記が変わっていないときは出さない（「ジャケット」→「ジャケット」）
  return (
    <p className="ai-note">
      <span aria-hidden="true">✦</span>
      <span>
        AIが表記をそろえて検索しました：「{q}」→「{used.join('／')}」
        {nz.remainingKeyword && <><br />「{nz.remainingKeyword}」はタイトル・ブランドから探しました</>}
      </span>
    </p>
  )
}

/** 0 件：条件は需要として売り手に届いたことを伝える */
function ZeroResult({
  state,
  masters,
  normalized,
  recorded,
  optOut,
  onClear,
}: {
  state: SearchState
  masters: Masters | null
  normalized: Normalized | null
  /** サーバーが「探している需要」として記録したか（読み取れない言葉・未ログインは false） */
  recorded: boolean
  /** 「需要に含めない」設定（あなたの検索は数えない） */
  optOut: boolean
  onClear: () => void
}) {
  const tags: string[] = []
  if (masters) {
    const n = names(masters)
    const f = state.filters
    if (normalized) tags.push(...appliedNames(normalized, masters))
    if (normalized?.remainingKeyword) tags.push(normalized.remainingKeyword)
    if (!normalized && state.q) tags.push(state.q)
    if (f.category) tags.push(n.category(f.category))
    tags.push(...f.colors.map(n.color), ...f.materials.map(n.material))
    if (f.gender) tags.push(genderTargetLabels[f.gender])
    if (f.height != null) tags.push(`${f.height}cm`)
    if (f.size) tags.push(`サイズ ${f.size}`)
    if (f.conditionMin != null) tags.push(conditionLabels[f.conditionMin])
    if (f.priceMin != null || f.priceMax != null) tags.push(priceLabel(f.priceMin, f.priceMax))
  }
  return (
    <section className="zero" aria-live="polite">
      <span className="zero-ic" aria-hidden="true">
        ⌕
      </span>
      <p className="zero-main">
        見つかりませんでした。
        <br />
        {recorded ? 'この条件を探している需要として、売り手に届けました。' : '言葉や条件を変えて、もう一度探してみてください。'}
      </p>
      {/* この条件を探している人の数（3 人未満は「少数」）。自分の検索が記録されたときだけ「あなたを含む」と言う */}
      <SearchDemand kind="zero" state={state} masters={masters} normalized={normalized} mine={recorded && !optOut} />
      {recorded && tags.length > 0 && (
        <div className="sent">
          <span className="sent-h">売り手に届く内容</span>
          <div className="chips">
            {[...new Set(tags)].map((t) => (
              <span key={t} className="tag">
                {t}
              </span>
            ))}
          </div>
          <p className="note">名前やアカウントは届きません。「探している人 1人」として数えるだけです。</p>
        </div>
      )}
      <div className="wanted-cta">
        <p className="note">「探してます」を投稿すると、条件と予算が公開され、持っている人に届きます（名前は出ません）。</p>
        <Link to={wantedNewPath(toQuery(state))} className="btn primary block">
          「探してます」を投稿
        </Link>
        <button type="button" className="btn secondary block" onClick={onClear}>
          条件を変える
        </button>
      </div>
    </section>
  )
}

/** 何も入れていないとき：よく探されている条件（ホットの上位）をワンタップで試せるようにする */
function PopularConditions({ onPick }: { onPick: (f: Filters) => void }) {
  const [genres, setGenres] = useState<DemandGenre[]>([])
  // 読み込み中は同じ高さのスケルトンを出しておく（届いてから「すべての商品」が下に押されない。CLS 対策）
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    let alive = true
    api<RankingsResponse>('GET', '/demand/rankings?limit=4').then(
      (r) => {
        if (!alive) return
        setGenres(r.items)
        setLoading(false)
      },
      () => alive && setLoading(false), // 出せなくても検索はできるので、気にしない
    )
    return () => {
      alive = false
    }
  }, [])
  if (!loading && genres.length === 0) return null
  return (
    <section className="stack-s search-pop">
      <h2 className="sec-h">よく探されている条件</h2>
      <div className="chips">
        {loading && [0, 1, 2, 3].map((i) => <span key={i} className="skel chip-skel" aria-hidden="true" />)}
        {genres.map((g) => (
          <button
            key={g.label}
            type="button"
            className="chip wrap"
            onClick={() =>
              onPick({
                ...emptyFilters,
                category: g.category.code,
                colors: g.color ? [g.color.code] : [],
                height: g.heightBucket,
                gender: g.genderTarget === 'mens' || g.genderTarget === 'womens' ? g.genderTarget : null,
              })
            }
          >
            <CondText text={g.label} />
          </button>
        ))}
      </div>
    </section>
  )
}
