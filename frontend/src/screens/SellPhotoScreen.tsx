// 写真で出品：写真を選んでアップロードし、AI の下書き（任意）を確かめて POST /api/items。
// ホットの「この条件で出品する」から来たときは、URL のクエリ（category・color・gender・height）を先に入れておく。
import { useNavigate, useSearchParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { ItemForm, type ItemPrefill } from '../components/ItemForm'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import type { GenderTarget, ItemResponse } from '../lib/types'

function prefillFrom(sp: URLSearchParams): ItemPrefill | undefined {
  const p: ItemPrefill = {}
  const category = sp.get('category')
  const color = sp.get('color')
  const gender = sp.get('gender')
  const height = Number(sp.get('height'))
  if (category) p.categoryCode = category
  if (color) p.colorCode = color
  if (gender === 'mens' || gender === 'womens' || gender === 'unisex') p.genderTarget = gender as GenderTarget
  // 身長は「170cm前後」（5cm 刻みのまとまり）なので、合う身長の幅は前後 5cm にしておく（あとで直せる）
  if (Number.isInteger(height) && height >= 105 && height <= 225) p.fitHeight = { min: height - 5, max: height + 5 }
  return Object.keys(p).length > 0 ? p : undefined
}

export function SellPhotoScreen() {
  const navigate = useNavigate()
  const [sp] = useSearchParams()
  const prefill = prefillFrom(sp)
  const from = sp.get('from')
  return (
    <main className="screen tabbed">
      <PageHeader title="写真で出品" back />
      {prefill && (
        <p className="ai-note">
          <FlameIcon size={16} />
          <span>
            {from ? `「${from}」` : 'ホットのジャンル'}の条件（カテゴリ・色・対象・身長）を入れておきました。違うところは直してください。
          </span>
        </p>
      )}
      <ItemForm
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
