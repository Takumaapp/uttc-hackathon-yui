// 下のタブ（試作 docs/wireframe と同じ並び）：ホーム / さがす / ＋出品 / ホット / マイページ
// アイコンはどれも同じ線の太さで描いたもの（components/Icons.tsx）
import { NavLink } from 'react-router-dom'
import { prefetchTab } from '../lib/lazyScreen'
import { FlameIcon, HomeIcon, PersonIcon, PlusIcon, SearchIcon } from './Icons'

const tabs = [
  { to: '/', label: 'ホーム', icon: <HomeIcon />, end: true },
  { to: '/search', label: 'さがす', icon: <SearchIcon />, end: false },
  { to: '/sell', label: '出品', icon: <PlusIcon size={20} />, end: false, plus: true },
  { to: '/hot', label: 'ホット', icon: <FlameIcon />, end: false },
  { to: '/mypage', label: 'マイページ', icon: <PersonIcon />, end: false },
]

export function TabBar() {
  return (
    <nav className="tabbar" aria-label="メインメニュー">
      {tabs.map((t) => (
        <NavLink
          key={t.to}
          to={t.to}
          end={t.end}
          className="tab"
          onPointerEnter={() => prefetchTab(t.to)}
          onTouchStart={() => prefetchTab(t.to)}
        >
          <span className={t.plus ? 'tab-plus' : 'tab-ic'} aria-hidden="true">
            {t.icon}
          </span>
          {t.label}
        </NavLink>
      ))}
    </nav>
  )
}
