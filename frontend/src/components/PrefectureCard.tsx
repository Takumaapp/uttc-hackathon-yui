// プロフィールの「都道府県」（任意）。荷物が届く日の目安を出すのにだけ使う。住所は聞かない。
// PATCH /api/users/me の prefecture（空文字で未設定に戻す）。取引の相手には都道府県は見えず、日付の目安だけが見える。
import { useState, type FormEvent } from 'react'
import { useAuth } from '../auth/AuthContext'
import { api } from '../lib/api'
import { prefectures } from '../lib/shipping'
import type { Me, UserResponse } from '../lib/types'

export function PrefectureCard({ me }: { me: Me }) {
  const { setMe } = useAuth()
  const [value, setValue] = useState(me.prefecture ?? '')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)
  const changed = value !== (me.prefecture ?? '')

  async function save(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setMessage(null)
    try {
      const { user } = await api<UserResponse>('PATCH', '/users/me', { prefecture: value })
      setMe(user)
      setMessage({ ok: true, text: '保存しました。' })
    } catch (err) {
      setMessage({ ok: false, text: err instanceof Error ? err.message : '保存できませんでした。' })
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="card stack-s" onSubmit={(e) => void save(e)}>
      <div className="field">
        <label htmlFor="prefecture">
          都道府県<span className="hint">任意</span>
        </label>
        <select id="prefecture" value={value} onChange={(e) => setValue(e.target.value)}>
          <option value="">設定しない</option>
          {prefectures.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>
      </div>
      <p className="note">荷物が届く日の目安を出すのに使います。住所は聞きません。相手には日付の目安だけが見え、都道府県は見えません。</p>
      {message && (
        <p className={message.ok ? 'note' : 'field-error'} role={message.ok ? 'status' : 'alert'}>
          {message.text}
        </p>
      )}
      <button type="submit" className="btn secondary block" disabled={busy || !changed}>
        {busy ? '保存中…' : '都道府県を保存'}
      </button>
    </form>
  )
}
