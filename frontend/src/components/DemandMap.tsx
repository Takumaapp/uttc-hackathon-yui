// 出品者向けの需要マップ（ホットの「需要マップ」。GET /api/demand/map）。
// 「いま何を出品すれば売れそうか」を 1 画面で：行 ＝ カテゴリ、列 ＝ 色か身長、マス ＝ 探している人（緑が濃いほど多い）。
// 「品薄」は探している人に比べて出品が少ないマス（きまりは docs/requirements.md「需要マップ」）。
// 人数の言葉（3 人未満は「少数」）・品薄・濃さはサーバーが決める。マスを押すと小さなシートで中身と「この条件で出品する」。
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { sellPathFor } from '../lib/demand'
import { yen } from '../lib/labels'
import type { DemandMapCell, DemandMapColumn, DemandMapDim, DemandMapResponse, DemandMapRow } from '../lib/types'
import { CountUp } from './CountUp'
import { FlameIcon } from './Icons'
import { SkeletonRows } from './Skeleton'

export type MapGender = 'mens' | 'womens' | 'all'

type Props = {
  dim: DemandMapDim
  gender: MapGender
  onChange: (patch: { dim?: DemandMapDim; gender?: MapGender }) => void
}

const GENDER_LABEL: Record<MapGender, string> = { mens: 'メンズ', womens: 'レディース', all: 'すべて' }

type Picked = { row: DemandMapRow; col: DemandMapColumn; cell: DemandMapCell }

export function DemandMap({ dim, gender, onChange }: Props) {
  const key = `${dim}|${gender}`
  const [res, setRes] = useState<{ key: string; data?: DemandMapResponse; error?: string } | null>(null)
  const data = res?.key === key ? (res.data ?? null) : null
  const error = res?.key === key ? (res.error ?? null) : null
  const [picked, setPicked] = useState<Picked | null>(null)
  // 右にまだ続きがあるか（あれば右の端にうすい影を出して、横にスクロールできると伝える）
  const scrollRef = useRef<HTMLDivElement>(null)
  const [more, setMore] = useState(false)
  const checkMore = () => {
    const el = scrollRef.current
    if (el) setMore(el.scrollLeft + el.clientWidth < el.scrollWidth - 4)
  }
  useEffect(() => {
    checkMore()
    window.addEventListener('resize', checkMore)
    return () => window.removeEventListener('resize', checkMore)
  }, [data])

  useEffect(() => {
    let alive = true
    const q = new URLSearchParams({ dim })
    if (gender !== 'all') q.set('gender', gender)
    const k = `${dim}|${gender}`
    api<DemandMapResponse>('GET', `/demand/map?${q}`).then(
      (r) => alive && setRes({ key: k, data: r }),
      (err: unknown) => alive && setRes({ key: k, error: err instanceof Error ? err.message : '読み込めませんでした。' }),
    )
    return () => {
      alive = false
    }
  }, [dim, gender])

  return (
    <section className="stack">
      <div>
        <h2 className="sec-h">需要マップ</h2>
        <p className="sec-sub">緑が濃いほど、探している人が多い条件です。「品薄」は探している人に比べて出品が少ない条件。</p>
      </div>
      <div className="dmap-controls">
        <div className="hseg" role="group" aria-label="列の分け方">
          <button type="button" aria-pressed={dim === 'color'} onClick={() => onChange({ dim: 'color' })}>
            色
          </button>
          <button type="button" aria-pressed={dim === 'height'} onClick={() => onChange({ dim: 'height' })}>
            身長
          </button>
        </div>
        <div className="hseg" role="group" aria-label="どちら向けの服">
          {(['mens', 'womens', 'all'] as const).map((g) => (
            <button key={g} type="button" aria-pressed={gender === g} onClick={() => onChange({ gender: g })}>
              {GENDER_LABEL[g]}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!data && !error && <SkeletonRows count={4} />}
      {data && data.rows.length === 0 && (
        <div className="empty-state">
          <span className="empty-ic" aria-hidden="true">
            <FlameIcon size={28} />
          </span>
          <p className="empty-t">まだ需要がありません。</p>
        </div>
      )}
      {data && data.rows.length > 0 && (
        <>
          <div className={`dmap-wrap${more ? ' more' : ''}`}>
          <div className="dmap-scroll" ref={scrollRef} onScroll={checkMore} tabIndex={0} aria-label="需要マップ（横にスクロールできます）" role="region">
            <table className="dmap">
              <thead>
                <tr>
                  <th scope="col" className="dmap-corner">
                    カテゴリ
                  </th>
                  {data.columns.map((c) => (
                    <th key={c.code} scope="col" className="dmap-col">
                      {c.hex && <span className="dmap-swatch" style={{ background: c.hex }} aria-hidden="true" />}
                      <span>{c.label}</span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row) => (
                  <tr key={row.category.code}>
                    <th scope="row" className="dmap-row">
                      <span className="dmap-row-name">{row.category.nameJa}</span>
                      <span className="dmap-row-n">{row.peopleLabel}</span>
                    </th>
                    {row.cells.map((cell, i) => (
                      <td key={cell.column} className="dmap-td">
                        <MapCellView
                          cell={cell}
                          aria={`${row.category.nameJa}・${data.columns[i].label}`}
                          onPick={() => setPicked({ row, col: data.columns[i], cell })}
                        />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          </div>
          <div className="dmap-legend" aria-hidden="true">
            <span>少ない</span>
            {[1, 2, 3, 4].map((l) => (
              <span key={l} className={`dmap-key lv${l}`} />
            ))}
            <span>多い</span>
            <span className="dmap-short">品薄</span>
          </div>
          <p className="note">
            数字は過去30日にこの条件を探している人の数です（同じ人は1人。見ただけの人は数えません）。3人未満は「少数」と表示します。
            「品薄」は、探している人が3人以上で、出品中の数＋1の2倍以上いる条件です。
          </p>
        </>
      )}

      {picked && data && <CellSheet picked={picked} dim={data.dim} gender={gender} onClose={() => setPicked(null)} />}
    </section>
  )
}

function MapCellView({ cell, aria, onPick }: { cell: DemandMapCell; aria: string; onPick: () => void }) {
  if (cell.level === 0) {
    return <span className="dmap-cell lv0" aria-label={`${aria}：探している人はいません`} role="img" />
  }
  const text = cell.peopleCount != null ? String(cell.peopleCount) : '少数'
  const label = `${aria}：探している人 ${cell.peopleLabel}、出品中 ${cell.listedCount}件${cell.short ? '、品薄' : ''}`
  return (
    <button type="button" className={`dmap-cell lv${cell.level}`} aria-label={label} onClick={onPick}>
      <span className={cell.peopleCount != null ? 'dmap-n' : 'dmap-few'}>{text}</span>
      {cell.short && <span className="dmap-badge">品薄</span>}
    </button>
  )
}

/** マスの条件を、文の中で読む言い方にする（「ネイビーのジャケット・メンズ」「ジャケット 170cm前後」） */
function cellTitle(row: DemandMapRow, col: DemandMapColumn, dim: DemandMapDim, gender: MapGender): string {
  let s = row.category.nameJa
  if (dim === 'color') s = `${col.label}の${s}`
  else if (col.code === '155') s += ' 155cm以下'
  else if (col.code === '180') s += ' 180cm以上'
  else s += ` ${col.code}cm前後`
  if (gender !== 'all') s += `・${GENDER_LABEL[gender]}`
  return s
}

function CellSheet({ picked, dim, gender, onClose }: { picked: Picked; dim: DemandMapDim; gender: MapGender; onClose: () => void }) {
  const { row, col, cell } = picked
  const sheetRef = useRef<HTMLDivElement>(null)
  // 開いたらシートにフォーカス、Esc で閉じる、後ろの画面はスクロールさせない（絞り込みのシートと同じ）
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

  const title = cellTitle(row, col, dim, gender)
  const cond = new URLSearchParams({ category: row.category.code })
  if (dim === 'color') cond.set('color', col.code)
  else cond.set('height', col.code)
  if (gender !== 'all') cond.set('gender', gender)

  return (
    <div className="sheet-wrap">
      <button type="button" className="sheet-backdrop" aria-label="閉じる" onClick={onClose} />
      <div className="sheet dmap-sheet" role="dialog" aria-modal="true" aria-labelledby="dmap-sheet-title" tabIndex={-1} ref={sheetRef}>
        <div className="sheet-head">
          <h2 id="dmap-sheet-title">{title}</h2>
          <button type="button" className="icon-btn" aria-label="閉じる" onClick={onClose}>
            ×
          </button>
        </div>
        <div className="sheet-body">
          {cell.short && (
            <p className="eyebrow-hot">
              <FlameIcon size={14} /> 品薄：探している人に比べて、出品が少ない条件です
            </p>
          )}
          <div className="mine-stats three">
            <div>
              <span className="demand-n">
                <CountUp value={cell.peopleLabel ?? '0人'} />
              </span>
              <span className="lbl-s">探している人</span>
            </div>
            <div>
              <span className="stat-n">{cell.listedCount}件</span>
              <span className="lbl-s">出品中</span>
            </div>
            {cell.budgetCenter != null && (
              <div>
                <span className="stat-n">{yen(cell.budgetCenter)}</span>
                <span className="lbl-s">予算の中心</span>
              </div>
            )}
          </div>
          <p className="note">過去30日にこの条件を探している人の数です（名前は出ません。3人未満は「少数」）。</p>
        </div>
        <div className="sheet-foot">
          <Link to={sellPathFor(cond, title)} className="btn primary grow">
            この条件で出品する
          </Link>
        </div>
      </div>
    </div>
  )
}
