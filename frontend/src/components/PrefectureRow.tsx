// 設定の 1 行「都道府県」（任意）。荷物が届く日の目安を出すのにだけ使う。住所は聞かない。
// 選んだらすぐ保存する（通知の頻度と同じ）。PATCH /api/users/me の prefecture（空文字で未設定に戻す）。
// 取引の相手には都道府県は見えず、日付の目安だけが見える。
import { useState } from 'react'
import { useAuth } from '../auth/AuthContext'
import { api } from '../lib/api'
import { prefectures } from '../lib/shipping'
import type { Me, UserResponse } from '../lib/types'

type Props = { me: Me; onResult: (r: { ok: boolean; text: string } | null) => void }

export function PrefectureRow({ me, onResult }: Props) {
  const { setMe } = useAuth()
  const [busy, setBusy] = useState(false)

  async function save(value: string) {
    setBusy(true)
    onResult(null)
    try {
      const { user } = await api<UserResponse>('PATCH', '/users/me', { prefecture: value })
      setMe(user)
      onResult({ ok: true, text: '保存しました。' })
    } catch (err) {
      onResult({ ok: false, text: err instanceof Error ? err.message : '保存できませんでした。' })
    } finally {
      setBusy(false)
    }
  }

  return (
    <li className="set-row static">
      <label className="set-t" htmlFor="prefecture">
        都道府県
        <span className="set-sub">届く日の目安に使います（相手には見えません）</span>
      </label>
      <select id="prefecture" className="set-sel" value={me.prefecture ?? ''} disabled={busy} onChange={(e) => void save(e.target.value)}>
        <option value="">設定しない</option>
        {prefectures.map((p) => (
          <option key={p} value={p}>
            {p}
          </option>
        ))}
      </select>
    </li>
  )
}
