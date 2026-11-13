// マイページのクイックタイル：出品・購入と売れた物・いいね/保存・探してます・オファー・データ分析。
// 押すと、下にその中身（これまでのマイページにあった一覧）が開く。数字は読めたものだけ出す（読めなくてもタイルは使える）。
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../lib/api'
import { fetchReceivedOffers } from '../lib/offers'
import { fetchMyWanted } from '../lib/wanted'
import { useLoad, type Loaded } from '../lib/useLoad'
import type { Page } from '../lib/types'
import { BoxIcon, ChevronRightIcon, MailIcon, SearchIcon, SparkleIcon, StarIcon, TagIcon } from './Icons'
import { MyListings } from './MyListings'
import { MyPurchasedItems } from './MyPurchasedItems'
import { MyReactedItems } from './MyReactedItems'
import { MyTransactions } from './MyTransactions'
import { MyWantedPosts } from './MyWantedPosts'
import { ReceivedOffers } from './ReceivedOffers'

type Key = 'listings' | 'deals' | 'reacted' | 'wanted' | 'offers'

// 50 件までの件数を読む。50 件より多ければ nextCursor が残るので「50+」にする
async function countOf(path: string): Promise<{ n: number; more: boolean }> {
  const page = await api<Page<unknown>>('GET', `${path}${path.includes('?') ? '&' : '?'}limit=50`)
  return { n: page.items.length, more: page.nextCursor != null }
}

function text(l: Loaded<{ n: number; more: boolean }>): string | null {
  return l.status === 'ok' ? `${l.data.n}${l.data.more ? '+' : ''}` : null
}

export function MyTiles({ dealsCount }: { dealsCount: string | null }) {
  const [open, setOpen] = useState<Key | null>(null)
  const listed = useLoad(() => countOf('/users/me/items?status=listed'))
  const likes = useLoad(() => countOf('/users/me/likes'))
  const saved = useLoad(() => countOf('/users/me/saved-items'))
  const wanted = useLoad(async () => {
    const p = await fetchMyWanted(null)
    return { n: p.items.length, more: p.nextCursor != null }
  })
  const offers = useLoad(async () => ({ n: (await fetchReceivedOffers()).length, more: false }))

  const reacted =
    likes.status === 'ok' && saved.status === 'ok'
      ? `${likes.data.n + saved.data.n}${likes.data.more || saved.data.more ? '+' : ''}`
      : null

  const tiles: { key: Key | 'insights'; label: string; icon: ReactNode; count: string | null }[] = [
    { key: 'listings', label: '出品', icon: <BoxIcon size={22} />, count: text(listed) },
    { key: 'deals', label: '購入・売れた物', icon: <TagIcon size={22} />, count: dealsCount },
    { key: 'reacted', label: 'いいね・保存', icon: <StarIcon size={22} />, count: reacted },
    { key: 'wanted', label: '探してます', icon: <SearchIcon size={22} />, count: text(wanted) },
    { key: 'offers', label: 'オファー', icon: <MailIcon size={22} />, count: text(offers) },
    { key: 'insights', label: 'データ分析', icon: <SparkleIcon size={22} />, count: null },
  ]

  return (
    <section className="stack" aria-label="いろいろ見る">
      <div className="tiles">
        {tiles.map((t) =>
          t.key === 'insights' ? (
            <Link key={t.key} to="/mypage/insights" className="tile">
              <span className="tile-ic">{t.icon}</span>
              <span className="tile-l">{t.label}</span>
              <span className="tile-n tile-arrow" aria-hidden="true">
                <ChevronRightIcon size={20} />
              </span>
            </Link>
          ) : (
            <button
              key={t.key}
              type="button"
              className="tile"
              aria-pressed={open === t.key}
              onClick={() => setOpen(open === t.key ? null : (t.key as Key))}
            >
              <span className="tile-ic">{t.icon}</span>
              <span className="tile-l">{t.label}</span>
              <span className="tile-n">{t.count ?? '–'}</span>
            </button>
          ),
        )}
      </div>
      {open === 'listings' && <MyListings />}
      {open === 'deals' && (
        <div className="stack">
          <MyTransactions />
          <MyPurchasedItems />
        </div>
      )}
      {open === 'reacted' && <MyReactedItems />}
      {open === 'wanted' && <MyWantedPosts />}
      {open === 'offers' && <ReceivedOffers heading="届いた交渉・オファー" moreTo="/offers" />}
    </section>
  )
}
