// 写真で出品・動画でしゃべって出品：ファイルを選んでアップロードし、AI の下書き（任意）を確かめて POST /api/items。
// ホットの「この条件で出品する」から来たときは、URL のクエリ（category・color・gender・height）を先に入れておく。
import { useNavigate, useSearchParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { ItemForm } from '../components/ItemForm'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import { prefillFrom } from '../lib/sellPrefill'
import type { ItemResponse } from '../lib/types'

export function SellPhotoScreen() {
  return <SellScreen mode="photo" />
}

export function SellVideoScreen() {
  return <SellScreen mode="video" />
}

function SellScreen({ mode }: { mode: 'photo' | 'video' }) {
  const navigate = useNavigate()
  const [sp] = useSearchParams()
  const prefill = prefillFrom(sp)
  const from = sp.get('from')
  return (
    <main className="screen tabbed">
      <PageHeader title={mode === 'video' ? '動画でしゃべって出品' : '写真で出品'} back />
      {prefill && (
        <p className="ai-note">
          <FlameIcon size={16} />
          <span>
            {from ? `「${from}」` : 'ホットのジャンル'}の条件（カテゴリ・色・対象・身長）を入れておきました。違うところは直してください。
          </span>
        </p>
      )}
      <ItemForm
        mode={mode}
        submitLabel="出品する"
        enableAIDraft
        allowStandby
        prefill={prefill}
        onSubmit={async (input) => {
          const { item } = await api<ItemResponse>('POST', '/items', input)
          navigate(`/sell/done/${item.id}`, { replace: true, state: { status: item.status } })
        }}
      />
    </main>
  )
}
