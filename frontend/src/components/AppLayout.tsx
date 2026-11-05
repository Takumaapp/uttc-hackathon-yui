// ログイン後の画面の枠：上に中身、下にタブ。短いお知らせ（Toast）もここに置く。
import { Outlet } from 'react-router-dom'
import { Celebration } from './Celebration'
import { TabBar } from './TabBar'
import { Toast } from './Toast'

export function AppLayout() {
  return (
    <div className="app">
      <div className="app-body">
        <Outlet />
      </div>
      <Toast />
      <Celebration />
      <TabBar />
    </div>
  )
}
