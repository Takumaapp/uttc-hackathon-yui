// 画面ごとに分けて読み込む（コード分割）ための道具。最初に見える画面（ご案内・ログイン・ホーム）以外は、
// 開いたときに初めて読み込む。下のタブの行き先は、ひまなときや指が触れたときに先に読んでおく（先読み）。
import { lazy, type LazyExoticComponent } from 'react'

// import() は同じ画面なら 2 回目以降は読み込み済みの結果を返すので、先読みしておけば lazy はすぐ表示できる
const loaders = {
  DemandCheckScreen: () => import('../screens/DemandCheckScreen').then((m) => ({ default: m.DemandCheckScreen })),
  DmChatScreen: () => import('../screens/DmChatScreen').then((m) => ({ default: m.DmChatScreen })),
  DmListScreen: () => import('../screens/DmListScreen').then((m) => ({ default: m.DmListScreen })),
  GenreScreen: () => import('../screens/GenreScreen').then((m) => ({ default: m.GenreScreen })),
  HotScreen: () => import('../screens/HotScreen').then((m) => ({ default: m.HotScreen })),
  ItemDetailRoute: () => import('../screens/ItemDetailScreen').then((m) => ({ default: m.ItemDetailRoute })),
  OffersScreen: () => import('../screens/OffersScreen').then((m) => ({ default: m.OffersScreen })),
  ItemEditScreen: () => import('../screens/ItemEditScreen').then((m) => ({ default: m.ItemEditScreen })),
  MyPageScreen: () => import('../screens/MyPageScreen').then((m) => ({ default: m.MyPageScreen })),
  InsightItemScreen: () => import('../screens/InsightItemScreen').then((m) => ({ default: m.InsightItemScreen })),
  InsightsScreen: () => import('../screens/InsightsScreen').then((m) => ({ default: m.InsightsScreen })),
  NotificationsScreen: () => import('../screens/NotificationsScreen').then((m) => ({ default: m.NotificationsScreen })),
  OnboardingScreen: () => import('../screens/OnboardingScreen').then((m) => ({ default: m.OnboardingScreen })),
  PurchaseDoneScreen: () => import('../screens/PurchaseDoneScreen').then((m) => ({ default: m.PurchaseDoneScreen })),
  PurchaseScreen: () => import('../screens/PurchaseScreen').then((m) => ({ default: m.PurchaseScreen })),
  SearchScreen: () => import('../screens/SearchScreen').then((m) => ({ default: m.SearchScreen })),
  SellDoneScreen: () => import('../screens/SellDoneScreen').then((m) => ({ default: m.SellDoneScreen })),
  SellMenuScreen: () => import('../screens/SellMenuScreen').then((m) => ({ default: m.SellMenuScreen })),
  SellPhotoScreen: () => import('../screens/SellPhotoScreen').then((m) => ({ default: m.SellPhotoScreen })),
  SellVideoScreen: () => import('../screens/SellPhotoScreen').then((m) => ({ default: m.SellVideoScreen })),
  TransactionScreen: () => import('../screens/TransactionScreen').then((m) => ({ default: m.TransactionScreen })),
  RelistScreen: () => import('../screens/RelistScreen').then((m) => ({ default: m.RelistScreen })),
  WantedNewScreen: () => import('../screens/WantedNewScreen').then((m) => ({ default: m.WantedNewScreen })),
}

type ScreenName = keyof typeof loaders

type Loaded<K extends ScreenName> = Awaited<ReturnType<(typeof loaders)[K]>>['default']

export function lazyScreen<K extends ScreenName>(name: K) {
  return lazy(loaders[name]) as LazyExoticComponent<Loaded<K>>
}

/** 画面の部品を先に読んでおく。失敗しても何も起きない（開いたときに、あらためて読み込む） */
export function prefetchScreen(name: ScreenName) {
  loaders[name]().catch(() => {})
}

// 下のタブ（URL）ごとの行き先
const tabScreens: Record<string, ScreenName> = {
  '/search': 'SearchScreen',
  '/sell': 'SellMenuScreen',
  '/hot': 'HotScreen',
  '/mypage': 'MyPageScreen',
}

/** 下のタブに指やマウスが触れたとき、その行き先を先に読む */
export function prefetchTab(to: string) {
  const name = tabScreens[to]
  if (name) prefetchScreen(name)
}

/** 通信量をおさえる設定（データセーバー）のときは、先読みしない */
function saveDataOn(): boolean {
  return (navigator as Navigator & { connection?: { saveData?: boolean } }).connection?.saveData === true
}

/** 最初の表示が落ち着いたあと（写真の読み込みとぶつからないよう少し待ってから）、ひまなときによく開く画面を先に読んでおく */
export function prefetchOnIdle() {
  if (saveDataOn()) return
  const run = () => (['SearchScreen', 'HotScreen', 'MyPageScreen', 'SellMenuScreen', 'ItemDetailRoute'] as const).forEach(prefetchScreen)
  const idle = () => {
    if ('requestIdleCallback' in window) window.requestIdleCallback(run, { timeout: 5000 })
    else run()
  }
  const timer = setTimeout(idle, 3000)
  return () => clearTimeout(timer)
}
