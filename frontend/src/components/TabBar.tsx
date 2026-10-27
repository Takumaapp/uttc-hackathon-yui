// 下のタブ（試作 docs/wireframe と同じ並び）：ホーム / さがす / ＋出品 / ホット / マイページ
import { NavLink } from 'react-router-dom'

const tabs = [
  { to: '/', label: 'ホーム', icon: '⌂', end: true },
  { to: '/search', label: 'さがす', icon: '⌕', end: false },
  { to: '/sell', label: '出品', icon: '＋', end: false, plus: true },
  { to: '/hot', label: 'ホット', icon: '♨', end: false },
  { to: '/mypage', label: 'マイページ', icon: '☺', end: false },
]

export function TabBar() {
  return (
    <nav className="tabbar" aria-label="メインメニュー">
      {tabs.map((t) => (
        <NavLink key={t.to} to={t.to} end={t.end} className="tab">
          <span className={t.plus ? 'tab-plus' : 'tab-ic'} aria-hidden="true">
            {t.icon}
          </span>
          {t.label}
        </NavLink>
      ))}
    </nav>
  )
}
