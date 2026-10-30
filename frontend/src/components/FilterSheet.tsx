// さがすの「絞り込み」：下からせり上がるシート（試作 docs/wireframe の filterBody と同じ並び）。
// シートの中で選んだ条件は「この条件で検索」を押すまで検索に使わない（途中の選択で需要ログを書かないため）。
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { conditionLabels, swatch } from '../lib/labels'
import type { Masters } from '../lib/masters'
import { emptyFilters, heightOptions, priceBands, sizeOptions, type Filters } from '../lib/search'

type Props = {
  masters: Masters
  initial: Filters
  myHeight: number | null
  onApply: (f: Filters) => void
  onClose: () => void
}

const COLOR_FEW = 8
const MATERIAL_FEW = 6
const CATEGORY_FEW = 8

export function FilterSheet({ masters, initial, myHeight, onApply, onClose }: Props) {
  const [f, setF] = useState<Filters>(initial)
  const sheetRef = useRef<HTMLDivElement>(null)
  const set = (patch: Partial<Filters>) => setF((prev) => ({ ...prev, ...patch }))
  const toggleIn = (arr: string[], v: string) => (arr.includes(v) ? arr.filter((x) => x !== v) : [...arr, v])

  // 開いたらシートにフォーカス、Esc で閉じる、後ろの画面はスクロールさせない
  useEffect(() => {
    sheetRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', onKey)
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.body.style.overflow = prevOverflow
    }
  }, [onClose])

  const categories = masters.categories.flatMap((p) => p.children ?? [])
  const heights = [...new Set([...(myHeight ? [myHeight] : []), ...heightOptions])]

  return (
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="絞り込みを閉じる" onClick={onClose} />
      <div className="sheet" role="dialog" aria-modal="true" aria-labelledby="filter-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="filter-title">絞り込み</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>

        <div className="sheet-body">
          <Group title="カテゴリ">
            <Collapsible few={CATEGORY_FEW} moreLabel={`すべてのカテゴリを見る（${categories.length}種類）`}
              items={categories.map((c) => ({
                key: c.code,
                on: f.category === c.code,
                node: (on: boolean) => (
                  <button type="button" className="cchip txt" aria-pressed={on}
                    onClick={() => set({ category: on ? null : c.code })}>
                    {c.nameJa}
                  </button>
                ),
              }))}
              none={<NoneChip on={!f.category} onClick={() => set({ category: null })} />}
            />
          </Group>

          <Group title="色（複数選べます）">
            <Collapsible few={COLOR_FEW} moreLabel={`すべての色を見る（${masters.colors.length}色）`}
              items={masters.colors.map((c) => ({
                key: c.code,
                on: f.colors.includes(c.code),
                node: (on: boolean) => (
                  <button type="button" className="cchip" aria-pressed={on}
                    onClick={() => set({ colors: toggleIn(f.colors, c.code) })}>
                    <span className={`cdot${c.code === 'multi' ? ' multi' : ''}`} style={{ background: swatch(c.code, c.hex) }} />
                    {c.nameJa}
                  </button>
                ),
              }))}
              none={<NoneChip on={f.colors.length === 0} onClick={() => set({ colors: [] })} />}
            />
            <p className="note" aria-live="polite">
              {f.colors.length === 0
                ? '指定なし（すべての色）'
                : `${f.colors.map((c) => masters.colors.find((x) => x.code === c)?.nameJa ?? c).join('・')}のどれかに当てはまる商品を探します`}
            </p>
          </Group>

          <Group title="素材（複数選べます）">
            <Collapsible few={MATERIAL_FEW} moreLabel={`すべての素材を見る（${masters.materials.length}種類）`}
              items={masters.materials.map((m) => ({
                key: m.code,
                on: f.materials.includes(m.code),
                node: (on: boolean) => (
                  <button type="button" className="cchip txt" aria-pressed={on}
                    onClick={() => set({ materials: toggleIn(f.materials, m.code) })}>
                    {m.nameJa}
                  </button>
                ),
              }))}
              none={<NoneChip on={f.materials.length === 0} onClick={() => set({ materials: [] })} />}
            />
          </Group>

          <Group title="どちら向けの服" note="メンズ・レディースどちらにも、ユニセックスの服が含まれます">
            <div className="chips">
              {([['mens', 'メンズ'], ['womens', 'レディース'], [null, '指定なし']] as const).map(([v, label]) => (
                <button key={label} type="button" className="cchip txt" aria-pressed={f.gender === v} onClick={() => set({ gender: v })}>
                  {label}
                </button>
              ))}
            </div>
          </Group>

          <Group title="身長（合う身長の目安で照合）">
            <div className="chips">
              <NoneChip on={f.height == null} onClick={() => set({ height: null })} />
              {heights.map((h) => (
                <button key={h} type="button" className="cchip txt" aria-pressed={f.height === h}
                  onClick={() => set({ height: f.height === h ? null : h })}>
                  {h === myHeight ? `あなたの身長（${h}cm）` : `${h}cm`}
                </button>
              ))}
            </div>
          </Group>

          <Group title="サイズ">
            <div className="chips">
              <NoneChip on={!f.size} onClick={() => set({ size: null })} />
              {sizeOptions.map((s) => (
                <button key={s} type="button" className="cchip txt" aria-pressed={f.size === s}
                  onClick={() => set({ size: f.size === s ? null : s })}>
                  {s}
                </button>
              ))}
            </div>
          </Group>

          <Group title="状態">
            <div className="chips">
              <NoneChip on={f.conditionMin == null} onClick={() => set({ conditionMin: null })} />
              {[1, 2, 3, 4, 5].map((c) => (
                <button key={c} type="button" className="cchip txt" aria-pressed={f.conditionMin === c}
                  onClick={() => set({ conditionMin: f.conditionMin === c ? null : c })}>
                  {conditionLabels[c]}
                  {c > 1 ? ' 以上' : ''}
                </button>
              ))}
            </div>
          </Group>

          <Group title="価格帯">
            <div className="chips">
              <NoneChip on={f.priceMin == null && f.priceMax == null} onClick={() => set({ priceMin: null, priceMax: null })} />
              {priceBands.map((b) => {
                const on = f.priceMin === b.min && f.priceMax === b.max
                return (
                  <button key={b.label} type="button" className="cchip txt" aria-pressed={on}
                    onClick={() => set(on ? { priceMin: null, priceMax: null } : { priceMin: b.min, priceMax: b.max })}>
                    {b.label}
                  </button>
                )
              })}
            </div>
          </Group>
        </div>

        <div className="sheet-foot">
          <button type="button" className="btn secondary" onClick={() => setF(emptyFilters)}>
            クリア
          </button>
          <button type="button" className="btn primary grow" onClick={() => onApply(f)}>
            この条件で検索
          </button>
        </div>
      </div>
    </div>
  )
}

function Group({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return (
    <fieldset className="fgrp">
      <legend>{title}</legend>
      {children}
      {note && <p className="note">{note}</p>}
    </fieldset>
  )
}

function NoneChip({ on, onClick }: { on: boolean; onClick: () => void }) {
  return (
    <button type="button" className="cchip txt" aria-pressed={on} onClick={onClick}>
      指定なし
    </button>
  )
}

/** 最初の few 個（と、選んでいるもの）だけ見せ、「すべて見る」で残りを出す */
function Collapsible({
  items,
  few,
  moreLabel,
  none,
}: {
  items: { key: string; on: boolean; node: (on: boolean) => ReactNode }[]
  few: number
  moreLabel: string
  none: ReactNode
}) {
  const [open, setOpen] = useState(false)
  const shown = open ? items : items.filter((it, i) => i < few || it.on)
  return (
    <div className="cpick">
      {none}
      {shown.map((it) => (
        <span key={it.key} className="contents">
          {it.node(it.on)}
        </span>
      ))}
      {!open && shown.length < items.length && (
        <button type="button" className="cmore" onClick={() => setOpen(true)}>
          {moreLabel}
        </button>
      )}
    </div>
  )
}

