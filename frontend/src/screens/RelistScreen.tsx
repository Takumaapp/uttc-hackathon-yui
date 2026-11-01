// ワンタップ再出品（/relist/:itemId。itemId は買った服＝元の商品）。
// 開くと POST /api/items/{itemId}/relist で下書き（自分の非公開の商品。写真・説明などを写したもの）を作り、
// 価格には「価格の目安」の「バランス」を入れ、商品の状態は選び直してもらってから、PATCH で出品する（standby → listed）。
// 2 回開いても下書きは増えない（前の下書きが返る）。
import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { ItemForm } from '../components/ItemForm'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { yen } from '../lib/labels'
import { balancedPrice, relist } from '../lib/relist'
import type { ItemDetail, ItemResponse } from '../lib/types'

type State =
  | { status: 'loading' }
  | { status: 'ready'; draft: ItemDetail; previousCondition: number; suggested: number | null }
  | { status: 'error'; message: string; listed?: boolean }

export function RelistScreen() {
  const { itemId } = useParams()
  const navigate = useNavigate()
  const [state, setState] = useState<State>({ status: 'loading' })

  useEffect(() => {
    let alive = true
    ;(async () => {
      try {
        const { item } = await relist(itemId!)
        const suggested = item.price ?? (await balancedPrice(item))
        if (alive) setState({ status: 'ready', draft: { ...item, price: suggested }, previousCondition: item.condition, suggested })
      } catch (err) {
        if (!alive) return
        if (err instanceof ApiError && err.code === 'RELIST_ALREADY_LISTED') {
          setState({ status: 'error', message: err.message, listed: true })
        } else if (err instanceof ApiError && err.status === 404) {
          setState({ status: 'error', message: 'このアプリで買って、取引が完了した服だけを出品できます。' })
        } else {
          setState({ status: 'error', message: err instanceof Error ? err.message : '下書きを作れませんでした。' })
        }
      }
    })()
    return () => {
      alive = false
    }
  }, [itemId])

  return (
    <main className="screen tabbed">
      <PageHeader title="買った服を出品する" back />
      {state.status === 'loading' && <p className="muted">写真と説明を写しています…</p>}
      {state.status === 'error' && (
        <section className="stack">
          <p className={state.listed ? 'note' : 'error'} role="alert">
            {state.message}
          </p>
          <Link to="/mypage" className="btn secondary block">
            マイページへ
          </Link>
        </section>
      )}
      {state.status === 'ready' && (
        <>
          <p className="ai-note relist-note">
            <FlameIcon size={16} />
            <span>
              前に買ったときの写真・説明・サイズを写しました。
              {state.suggested != null
                ? `価格には、探している人の予算から出した「バランス」の ${yen(state.suggested)} を入れています。`
                : '価格を入れてください。'}
              商品の状態だけ選び直してください。
            </span>
          </p>
          <ItemForm
            initial={state.draft}
            relist={{ previousCondition: state.previousCondition }}
            submitLabel="出品する"
            onSubmit={async (input) => {
              const r = await api<ItemResponse>('PATCH', `/items/${state.draft.id}`, { ...input, status: 'listed' })
              navigate(`/sell/done/${r.item.id}`, { replace: true })
            }}
          />
        </>
      )}
    </main>
  )
}
