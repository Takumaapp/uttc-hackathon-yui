// ログイン後の画面の枠：上に中身、下にタブ。短いお知らせ（Toast）もここに置く。
import { useEffect, Suspense } from 'react'
import { Outlet } from 'react-router-dom'
import { Celebration } from './Celebration'
import { prefetchOnIdle } from '../lib/lazyScreen'
import { LazyFallback } from './LazyFallback'
import { TabBar } from './TabBar'
import { Toast } from './Toast'

export function AppLayout() {
  // 最初の表示が済んだら、ひまなときによく開く画面を先に読んでおく
  useEffect(prefetchOnIdle, [])
  return (
    <div className="app">
      <div className="app-body">
        {/* 画面の部品はあとから読み込む。読み込み中も下のタブは使える */}
        <Suspense fallback={<LazyFallback />}>
          <Outlet />
        </Suspense>
      </div>
      <Toast />
      <Celebration />
      <TabBar />
    </div>
  )
}
