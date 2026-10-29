// 「メッセージ」画面：自分の DM のスレッドの一覧。?itemId=… があればその商品のスレッドだけ（商品詳細の「メッセージ（N）」から）。
import { useSearchParams } from 'react-router-dom'
import { DmThreadList } from '../components/DmThreadList'
import { PageHeader } from '../components/PageHeader'

export function DmListScreen() {
  const [params] = useSearchParams()
  const itemId = params.get('itemId') ?? undefined
  return (
    <main className="screen tabbed">
      <PageHeader title={itemId ? 'この商品へのメッセージ' : 'メッセージ'} back />
      <p className="muted small">メッセージは買い手からだけ始められます。</p>
      <DmThreadList key={itemId ?? 'all'} itemId={itemId} />
    </main>
  )
}
