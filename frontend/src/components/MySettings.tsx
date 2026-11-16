// マイページの下の「設定とアカウント」：プロフィール編集（表示名・身長・よく着る服）・通知の頻度・需要に含めない・都道府県・ログアウト。
// 保存は PATCH /api/users/me（プロフィール）と PATCH /api/users/me/settings（通知・需要）。
import { useState, type FormEvent } from 'react'
import { useAuth } from '../auth/AuthContext'
import { api } from '../lib/api'
import type { Gender, Me, NotificationFrequency, UserResponse } from '../lib/types'
import { PrefectureRow } from './PrefectureRow'

const genderOptions: { value: Gender; label: string }[] = [
  { value: 'male', label: 'メンズ' },
  { value: 'female', label: 'レディース' },
  { value: 'unspecified', label: 'どちらも' },
]

const frequencyOptions: { value: NotificationFrequency; label: string }[] = [
  { value: 'weekly', label: '週1回' },
  { value: 'daily', label: '毎日' },
  { value: 'on_rank_in', label: '自分に合うジャンルがランキングに入るたび' },
  { value: 'off', label: 'オフ' },
]

/** プロフィールの編集（表示名・身長・よく着る服）。マイページの「プロフィール編集」と設定の「身長・よく着る服」から開く */
export function ProfileEditor({ me, onClose }: { me: Me; onClose: () => void }) {
  const { setMe } = useAuth()
  const [name, setName] = useState(me.displayName)
  const [height, setHeight] = useState(me.heightCm ? String(me.heightCm) : '')
  const [gender, setGender] = useState<Gender>(me.gender)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function save(e: FormEvent) {
    e.preventDefault()
    const n = name.trim()
    const h = height.trim() === '' ? null : Number(height)
    if (n === '' || [...n].length > 30) return setError('表示名は1〜30文字で入力してください。')
    if (h != null && (!Number.isInteger(h) || h < 100 || h > 230)) return setError('身長は100〜230cmの整数で入力してください。')
    setBusy(true)
    setError(null)
    try {
      const { user } = await api<UserResponse>('PATCH', '/users/me', { displayName: n, gender, ...(h != null ? { heightCm: h } : {}) })
      setMe(user)
      onClose()
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存できませんでした。')
      setBusy(false)
    }
  }

  return (
    <form className="card stack-s" onSubmit={(e) => void save(e)} aria-label="プロフィール編集">
      <div className="field">
        <label htmlFor="pe-name">表示名</label>
        <input id="pe-name" value={name} maxLength={30} onChange={(e) => setName(e.target.value)} />
      </div>
      <div className="field">
        <label htmlFor="pe-height">
          身長（cm）<span className="hint">ほかの人には見えません</span>
        </label>
        <input id="pe-height" inputMode="numeric" value={height} onChange={(e) => setHeight(e.target.value)} placeholder="例：170" />
      </div>
      <div className="field">
        <span className="lbl" id="pe-gender">
          よく着る服
        </span>
        <div className="rate" role="group" aria-labelledby="pe-gender">
          {genderOptions.map((g) => (
            <button key={g.value} type="button" aria-pressed={gender === g.value} onClick={() => setGender(g.value)}>
              {g.label}
            </button>
          ))}
        </div>
      </div>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <div className="stack-s">
        <button type="submit" className="btn primary block" disabled={busy}>
          {busy ? '保存中…' : '保存する'}
        </button>
        <button type="button" className="btn ghost block" onClick={onClose}>
          閉じる
        </button>
      </div>
    </form>
  )
}

type Props = { me: Me; isGuest: boolean; onEditProfile: () => void }

export function MySettings({ me, isGuest, onEditProfile }: Props) {
  const { setMe, signOut } = useAuth()
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)

  async function patchSettings(body: { notificationFrequency?: NotificationFrequency; demandOptOut?: boolean }) {
    setMessage(null)
    try {
      const { settings } = await api<{ settings: { notificationFrequency: NotificationFrequency; demandOptOut: boolean } }>('PATCH', '/users/me/settings', body)
      setMe({ ...me, ...settings })
      setMessage({ ok: true, text: '保存しました。' })
    } catch (err) {
      setMessage({ ok: false, text: err instanceof Error ? err.message : '保存できませんでした。' })
    }
  }

  return (
    <section className="stack-s" aria-label="設定とアカウント">
      <h2 className="sec-h">設定とアカウント</h2>
      <ul className="set-list">
        <li>
          <button type="button" className="set-row" onClick={onEditProfile}>
            <span className="set-t">身長・よく着る服</span>
            <span className="set-v">
              {me.heightCm ? `${me.heightCm}cm` : '未設定'}・{genderOptions.find((g) => g.value === me.gender)?.label}
            </span>
            <span className="set-chev" aria-hidden="true">
              ›
            </span>
          </button>
        </li>
        {!isGuest && (
          <li className="set-row static">
            <label className="set-t" htmlFor="set-freq">
              通知の頻度
            </label>
            <select id="set-freq" className="set-sel" value={me.notificationFrequency} onChange={(e) => void patchSettings({ notificationFrequency: e.target.value as NotificationFrequency })}>
              {frequencyOptions.map((o) => (
                <option key={o.value} value={o.value}>
                  {o.label}
                </option>
              ))}
            </select>
          </li>
        )}
        <li className="set-row static">
          <label className="set-t" htmlFor="set-optout">
            需要に含めない
            <span className="set-sub">オンにすると、あなたの検索・いいね・閲覧は「探している人」の数に入りません</span>
          </label>
          <input id="set-optout" type="checkbox" className="set-switch" role="switch" checked={me.demandOptOut} onChange={(e) => void patchSettings({ demandOptOut: e.target.checked })} />
        </li>
        <PrefectureRow me={me} onResult={setMessage} />
      </ul>
      {message && (
        <p className={message.ok ? 'note' : 'field-error'} role={message.ok ? 'status' : 'alert'}>
          {message.text}
        </p>
      )}
      <button type="button" className="btn secondary block" onClick={() => void signOut()}>
        ログアウト
      </button>
    </section>
  )
}
