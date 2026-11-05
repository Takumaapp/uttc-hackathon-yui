// ログインの段階を見て、出す画面を決める。ログインと初期設定が済んだら、下のタブのある画面（ルーター）に進む。
import { useState } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from './auth/AuthContext'
import { AppLayout } from './components/AppLayout'
import type { Me } from './lib/types'
import { DmChatScreen } from './screens/DmChatScreen'
import { DmListScreen } from './screens/DmListScreen'
import { hasSeenIntro, markIntroSeen } from './lib/intro'
import { IntroScreen } from './screens/IntroScreen'
import { GenreScreen } from './screens/GenreScreen'
import { HomeScreen } from './screens/HomeScreen'
import { HotScreen } from './screens/HotScreen'
import { ItemDetailRoute } from './screens/ItemDetailScreen'
import { OffersScreen } from './screens/OffersScreen'
import { ItemEditScreen } from './screens/ItemEditScreen'
import { LoginScreen } from './screens/LoginScreen'
import { MyPageScreen } from './screens/MyPageScreen'
import { InsightItemScreen } from './screens/InsightItemScreen'
import { InsightsScreen } from './screens/InsightsScreen'
import { NotificationsScreen } from './screens/NotificationsScreen'
import { OnboardingScreen } from './screens/OnboardingScreen'
import { PurchaseDoneScreen } from './screens/PurchaseDoneScreen'
import { PurchaseScreen } from './screens/PurchaseScreen'
import { SearchScreen } from './screens/SearchScreen'
import { SellDoneScreen } from './screens/SellDoneScreen'
import { SellMenuScreen } from './screens/SellMenuScreen'
import { SellPhotoScreen, SellVideoScreen } from './screens/SellPhotoScreen'
import { TransactionScreen } from './screens/TransactionScreen'
import { RelistScreen } from './screens/RelistScreen'
import { WantedNewScreen } from './screens/WantedNewScreen'

export default function App() {
  const { state, reload, signOut } = useAuth()
  // 初めて開いた人には、ログインの前にご案内を出す（見たかどうかは localStorage。読めなければ毎回出す）
  const [introSeen, setIntroSeen] = useState(hasSeenIntro)

  switch (state.status) {
    case 'loading':
      return (
        <main className="screen center" aria-busy="true">
          <p className="muted">読み込み中…</p>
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
      return <OnboardingScreen />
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
