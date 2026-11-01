// お知らせのベル（ホームの見出しの右）。未読があれば数字のバッジを出し、押すと /notifications へ。
// 未読の数は「画面を移ったとき」「アプリに戻ってきたとき」「お知らせ画面で既読にしたとき」に読み直す。
// 開いたままでも 60 秒ごとに読み直す（30 秒より短くはしない）。
import { useEffect, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { fetchUnreadCount, onUnreadCount } from '../lib/notifications'
import { BellIcon } from './Icons'

const REFRESH_MS = 60_000

export function NotificationBell({ variant = 'plain' }: { variant?: 'plain' | 'video' }) {
  const [count, setCount] = useState(0)
  const { pathname } = useLocation()

  useEffect(() => {
    let alive = true
    const load = () => {
      if (document.visibilityState === 'hidden') return
      // 読めなくてもベルはそのまま使えるので、失敗は気にしない
      fetchUnreadCount().then(
        (n) => {
          if (alive) setCount(n)
        },
        () => {},
      )
    }
    load()
    const timer = window.setInterval(load, REFRESH_MS)
    window.addEventListener('focus', load)
    document.addEventListener('visibilitychange', load)
    const off = onUnreadCount((n) => setCount(n))
    return () => {
      alive = false
      window.clearInterval(timer)
      window.removeEventListener('focus', load)
      document.removeEventListener('visibilitychange', load)
      off()
    }
  }, [pathname])

  const label = count > 0 ? `お知らせ（未読${count}件）` : 'お知らせ'
  return (
    <Link to="/notifications" className={variant === 'video' ? 'r-ic-btn bell' : 'bell-btn'} aria-label={label}>
      <BellIcon />
      {count > 0 && (
        <span className="dot-badge" aria-hidden="true">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </Link>
  )
}
