// 写真で出品：写真を選んでアップロードし、AI の下書き（任意）を確かめて POST /api/items。
import { useNavigate } from 'react-router-dom'
import { ItemForm } from '../components/ItemForm'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import type { ItemResponse } from '../lib/types'

export function SellPhotoScreen() {
  const navigate = useNavigate()
  return (
    <main className="screen tabbed">
      <PageHeader title="写真で出品" back />
      <ItemForm
        submitLabel="出品する"
        enableAIDraft
        allowStandby
        onSubmit={async (input) => {
          const { item } = await api<ItemResponse>('POST', '/items', input)
          navigate(`/sell/done/${item.id}`, { replace: true, state: { status: item.status } })
        }}
      />
    </main>
  )
}
