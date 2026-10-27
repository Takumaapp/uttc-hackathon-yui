// ログイン後の画面の枠：上に中身、下にタブ。
import { Outlet } from 'react-router-dom'
import { TabBar } from './TabBar'

export function AppLayout() {
  return (
    <div className="app">
      <div className="app-body">
        <Outlet />
      </div>
      <TabBar />
    </div>
  )
}
