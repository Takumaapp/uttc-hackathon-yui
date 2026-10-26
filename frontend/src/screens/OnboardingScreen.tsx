// 初期設定画面：表示名・身長・性別を入れて、アプリのユーザーを作る。
// 1. まだユーザーがなければ POST /api/auth/register（表示名だけ）
// 2. PATCH /api/users/me で身長・性別を保存（そろった時点でサーバーが「初期設定済み」にする）
import { useState, type FormEvent } from 'react'
import { useAuth } from '../auth/AuthContext'
import { api, ApiError } from '../lib/api'
import type { Gender, UserResponse } from '../lib/types'

// 画面で選べる身長の幅（サーバーは 100〜230 まで受け付ける。画面は現実的な幅に絞る）
const MIN_HEIGHT = 120
const MAX_HEIGHT = 220
const MAX_NAME_LENGTH = 30

// 画面の言葉 → API の値（docs/db-design.md「用語の対応」）
// 本人の性別ではなく「どちら向けの服をよく着るか」を聞く。おすすめと「持っていそうな物」の通知に使う。
// 「どちらも」は unspecified として保存し、メンズ・レディース・男女兼用のすべてを対象にする
const genderOptions: { value: Gender; label: string }[] = [
  { value: 'male', label: 'メンズ' },
  { value: 'female', label: 'レディース' },
  { value: 'unspecified', label: 'どちらも' },
]

type FieldErrors = Partial<Record<'displayName' | 'heightCm' | 'gender', string>>

export function OnboardingScreen() {
  const { state, setMe, signOut } = useAuth()
  const me = state.status === 'needsOnboarding' ? state.me : null
  const firebaseUser = 'firebaseUser' in state ? state.firebaseUser : null

  // Google でログインした人は、Google の名前を最初から入れておく
  const [displayName, setDisplayName] = useState(me?.displayName ?? firebaseUser?.displayName ?? '')
  const [height, setHeight] = useState(me?.heightCm ? String(me.heightCm) : '')
  const [gender, setGender] = useState<Gender | null>(
    me && me.gender !== 'unspecified' ? me.gender : null,
  )
  const [errors, setErrors] = useState<FieldErrors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  function validate(): FieldErrors {
    const errs: FieldErrors = {}
    const name = displayName.trim()
    if (name === '') errs.displayName = '表示名を入力してください。'
    else if ([...name].length > MAX_NAME_LENGTH) errs.displayName = `表示名は${MAX_NAME_LENGTH}文字までです。`

    const h = Number(height)
    if (height.trim() === '') errs.heightCm = '身長を入力してください。'
    else if (!Number.isInteger(h) || h < MIN_HEIGHT || h > MAX_HEIGHT)
      errs.heightCm = `身長は${MIN_HEIGHT}〜${MAX_HEIGHT}cmの整数で入力してください。`

    if (!gender) errs.gender = 'どれか1つを選んでください。'
    return errs
  }

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const errs = validate()
    setErrors(errs)
    setFormError(null)
    if (Object.keys(errs).length > 0) return

    setBusy(true)
    const name = displayName.trim()
    try {
      if (state.status === 'needsRegistration') {
        // 何度呼んでも安全（2 回目以降は 200 で同じユーザーが返る）
        await api<UserResponse>('POST', '/auth/register', { displayName: name })
      }
      const { user } = await api<UserResponse>('PATCH', '/users/me', {
        displayName: name,
        heightCm: Number(height),
        gender,
      })
      setMe(user) // onboarded が true になっていればホームへ進む
    } catch (err) {
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') {
        setErrors(serverFieldErrors(err.fields))
        setFormError('入力内容を確認してください。')
      } else {
        setFormError(err instanceof Error ? err.message : '保存できませんでした。')
      }
      setBusy(false)
    }
  }

  return (
    <main className="screen">
      <header className="page-head">
        <h1>はじめに教えてください</h1>
        <p className="muted">あなたの体に合う服の「探している人」を知らせるのに使います。</p>
      </header>

      <form className="card stack" onSubmit={handleSubmit} noValidate>
        <div className="field">
          <label htmlFor="displayName">表示名</label>
          <input
            id="displayName"
            type="text"
            autoComplete="nickname"
            maxLength={MAX_NAME_LENGTH + 10}
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
            aria-invalid={!!errors.displayName}
            aria-describedby={errors.displayName ? 'displayName-error' : undefined}
          />
          {errors.displayName && (
            <p className="field-error" id="displayName-error">
              {errors.displayName}
            </p>
          )}
        </div>

        <div className="field">
          <label htmlFor="height">
            身長<span className="hint">他の人には見えません</span>
          </label>
          <div className="with-unit">
            <input
              id="height"
              type="number"
              inputMode="numeric"
              min={MIN_HEIGHT}
              max={MAX_HEIGHT}
              step={1}
              placeholder="170"
              value={height}
              onChange={(e) => setHeight(e.target.value)}
              aria-invalid={!!errors.heightCm}
              aria-describedby={errors.heightCm ? 'height-error' : undefined}
            />
            <span className="unit">cm</span>
          </div>
          {errors.heightCm && (
            <p className="field-error" id="height-error">
              {errors.heightCm}
            </p>
          )}
        </div>

        <fieldset className="field">
          <legend>
            よく着る服は？<span className="hint">おすすめを選ぶために使います。ほかの人には見えません</span>
          </legend>
          <div className="seg">
            {genderOptions.map((opt) => (
              <label key={opt.value} className="seg-opt">
                <input
                  type="radio"
                  name="gender"
                  value={opt.value}
                  checked={gender === opt.value}
                  onChange={() => setGender(opt.value)}
                />
                <span>{opt.label}</span>
              </label>
            ))}
          </div>
          {errors.gender && <p className="field-error">{errors.gender}</p>}
        </fieldset>

        {formError && (
          <p className="error" role="alert">
            {formError}
          </p>
        )}

        <button type="submit" className="btn primary block" disabled={busy}>
          {busy ? '保存中…' : 'はじめる'}
        </button>
      </form>

      <button type="button" className="btn ghost block" onClick={() => void signOut()}>
        別のアカウントでログインする
      </button>
    </main>
  )
}

// サーバーが返した fields（項目名 → 理由のコード）を、画面に出す日本語にする
function serverFieldErrors(fields: Record<string, string>): FieldErrors {
  const errs: FieldErrors = {}
  if (fields.displayName) errs.displayName = `表示名は1〜${MAX_NAME_LENGTH}文字で入力してください。`
  if (fields.heightCm) errs.heightCm = '身長の値が正しくありません。'
  if (fields.gender) errs.gender = '選び方が正しくありません。'
  return errs
}
