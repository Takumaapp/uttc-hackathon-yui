// 商品の編集（PATCH /api/items/{itemId}）。出品フォームを使い回す。
import { useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ItemForm } from '../components/ItemForm'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import type { ItemDetail, ItemResponse } from '../lib/types'

export function ItemEditScreen() {
  const { itemId } = useParams()
  const navigate = useNavigate()
  const [item, setItem] = useState<ItemDetail | null>(null)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    api<ItemResponse>('GET', `/items/${itemId}`).then(
      (r) => {
        if (!alive) return
        if (r.item.isMine) setItem(r.item)
        else setError('自分の商品だけ編集できます。')
      },
      (err: unknown) => {
        if (alive) setError(err instanceof Error ? err.message : '読み込めませんでした。')
      },
    )
    return () => {
      alive = false
    }
  }, [itemId])

  return (
    <main className="screen tabbed">
      <PageHeader title="商品の編集" back />
      {error && <p className="error">{error}</p>}
      {!item && !error && <p className="muted">読み込み中…</p>}
      {item && (
        <ItemForm
          initial={item}
          submitLabel="変更を保存する"
          onSubmit={async (input) => {
            await api<ItemResponse>('PATCH', `/items/${item.id}`, input)
            navigate(`/items/${item.id}`, { replace: true })
          }}
        />
      )}
    </main>
  )
}
