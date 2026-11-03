// 「届いた交渉」（出品者）：自分の商品への値下げ交渉を、承認かお断りで返事する（GET /api/users/me/offers/received）。
import { PageHeader } from '../components/PageHeader'
import { ReceivedOffers } from '../components/ReceivedOffers'

export function OffersScreen() {
  return (
    <main className="screen tabbed">
      <PageHeader title="届いた交渉" back />
      <p className="muted">買い手からの「この金額なら買いたい」です。承認すると、その人だけが48時間その金額で買えます。</p>
      <ReceivedOffers />
    </main>
  )
}
