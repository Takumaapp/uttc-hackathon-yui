// ログインの段階を見て、出す画面を決める。ログインと初期設定が済んだら、下のタブのある画面（ルーター）に進む。
import { Suspense, useState } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from './auth/AuthContext'
import { AppLayout } from './components/AppLayout'
import { LazyFallback } from './components/LazyFallback'
import { SkeletonScreen } from './components/Skeleton'
import { lazyScreen } from './lib/lazyScreen'
import type { Me } from './lib/types'
import { hasSeenIntro, markIntroSeen } from './lib/intro'
import { IntroScreen } from './screens/IntroScreen'
import { HomeScreen } from './screens/HomeScreen'
import { LoginScreen } from './screens/LoginScreen'

// 最初に見える画面（ご案内・ログイン・ホーム）以外は、開いたときに読み込む（最初の表示を速くするため）。
// 読み込み方は lib/lazyScreen.ts に集めてある（下のタブの行き先の先読みもそこ）。
const DemandCheckScreen = lazyScreen('DemandCheckScreen')
const DmChatScreen = lazyScreen('DmChatScreen')
const DmListScreen = lazyScreen('DmListScreen')
const GenreScreen = lazyScreen('GenreScreen')
const HotScreen = lazyScreen('HotScreen')
const ItemDetailRoute = lazyScreen('ItemDetailRoute')
const OffersScreen = lazyScreen('OffersScreen')
const ItemEditScreen = lazyScreen('ItemEditScreen')
const MyPageScreen = lazyScreen('MyPageScreen')
const InsightItemScreen = lazyScreen('InsightItemScreen')
const InsightsScreen = lazyScreen('InsightsScreen')
const NotificationsScreen = lazyScreen('NotificationsScreen')
const OnboardingScreen = lazyScreen('OnboardingScreen')
const PurchaseDoneScreen = lazyScreen('PurchaseDoneScreen')
const PurchaseScreen = lazyScreen('PurchaseScreen')
const SearchScreen = lazyScreen('SearchScreen')
const SellDoneScreen = lazyScreen('SellDoneScreen')
const SellMenuScreen = lazyScreen('SellMenuScreen')
const SellPhotoScreen = lazyScreen('SellPhotoScreen')
const SellVideoScreen = lazyScreen('SellVideoScreen')
const TransactionScreen = lazyScreen('TransactionScreen')
const RelistScreen = lazyScreen('RelistScreen')
const WantedNewScreen = lazyScreen('WantedNewScreen')

export default function App() {
  const { state, reload, signOut } = useAuth()
  // 初めて開いた人には、ログインの前にご案内を出す（見たかどうかは localStorage。読めなければ毎回出す）
  const [introSeen, setIntroSeen] = useState(hasSeenIntro)

  switch (state.status) {
    case 'loading':
      // 文字だけの「読み込み中…」ではなく、index.html の枠と同じ形のスケルトンを出す
      return (
        <main className="screen">
          <SkeletonScreen />
        </main>
      )
    case 'signedOut':
      if (!introSeen) {
        return (
          <IntroScreen
            onDone={() => {
              markIntroSeen()
              setIntroSeen(true)
            }}
          />
        )
      }
      return <LoginScreen />
    case 'needsRegistration':
    case 'needsOnboarding':
      return (
        <Suspense fallback={<LazyFallback />}>
          <OnboardingScreen />
        </Suspense>
      )
    case 'ready':
      return <AppRoutes me={state.me} />
    case 'error':
      return (
        <main className="screen center">
          <section className="card stack">
            <p className="error" role="alert">
              {state.message}
            </p>
            <button type="button" className="btn primary block" onClick={reload}>
              もう一度試す
            </button>
            <button type="button" className="btn ghost block" onClick={() => void signOut()}>
              ログアウト
            </button>
          </section>
        </main>
      )
  }
}

// 画面の一覧（URL → 画面）。下のタブは AppLayout が出す。
function AppRoutes({ me }: { me: Me }) {
  return (
    <Routes>
      <Route element={<AppLayout />}>
        <Route index element={<HomeScreen />} />
        <Route path="search" element={<SearchScreen me={me} />} />
        <Route path="sell" element={<SellMenuScreen />} />
        <Route path="check" element={<DemandCheckScreen />} />
        <Route path="check/watch/:id" element={<DemandCheckScreen />} />
        <Route path="sell/photo" element={<SellPhotoScreen />} />
        <Route path="sell/video" element={<SellVideoScreen />} />
        <Route path="sell/done/:itemId" element={<SellDoneScreen />} />
        <Route path="hot" element={<HotScreen />} />
        <Route path="hot/genre" element={<GenreScreen />} />
        <Route path="wanted/new" element={<WantedNewScreen />} />
        <Route path="relist/:itemId" element={<RelistScreen />} />
        <Route path="mypage" element={<MyPageScreen me={me} />} />
        <Route path="mypage/insights" element={<InsightsScreen />} />
        <Route path="mypage/insights/:itemId" element={<InsightItemScreen />} />
        <Route path="offers" element={<OffersScreen />} />
        <Route path="notifications" element={<NotificationsScreen />} />
        <Route path="items/:itemId" element={<ItemDetailRoute />} />
        <Route path="items/:itemId/edit" element={<ItemEditScreen />} />
        <Route path="items/:itemId/purchase" element={<PurchaseScreen me={me} />} />
        <Route path="transactions/:txId" element={<TransactionScreen />} />
        <Route path="transactions/:txId/done" element={<PurchaseDoneScreen />} />
        <Route path="messages" element={<DmListScreen />} />
        <Route path="dm/:threadId" element={<DmChatScreen me={me} />} />
        <Route path="items/:itemId/dm" element={<DmChatScreen me={me} />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  )
}
