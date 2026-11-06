// 初期設定画面（docs/wireframe の「はじめに、2つだけ教えてください」にそろえる）：身長・よく着る服・通知の頻度。
// ゲストも同じ画面で 2 つの質問に答える（通知の頻度はゲストには出さない）。
// 1. まだユーザーがなければ POST /api/auth/register（表示名だけ。ゲストは AuthProvider が登録済み）
// 2. PATCH /api/users/me で身長・性別（・通知の頻度）を保存（そろった時点でサーバーが「初期設定済み」にする）
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useAuth } from '../auth/AuthContext'
import { LockIcon, SparkleIcon } from '../components/Icons'
import { api, ApiError } from '../lib/api'
import type { Gender, NotificationFrequency, UserResponse } from '../lib/types'

// −/＋ で選べる身長の幅（サーバーは 100〜230 まで受け付ける）。スライダーはよく使う 140〜200 に絞る
const MIN_HEIGHT = 120
const MAX_HEIGHT = 220
const SLIDER_MIN = 140
const SLIDER_MAX = 200
const DEFAULT_HEIGHT = 170
const MAX_NAME_LENGTH = 30

// 画面の言葉 → API の値（docs/db-design.md「用語の対応」）
// 本人の性別ではなく「どちら向けの服をよく着るか」を聞く。おすすめと「持っていそうな物」の通知に使う。
// 「どちらも」は unspecified として保存し、メンズ・レディース・男女兼用のすべてを対象にする
const genderOptions: { value: Gender; label: string }[] = [
  { value: 'male', label: 'メンズ' },
  { value: 'female', label: 'レディース' },
  { value: 'unspecified', label: 'どちらも' },
]

const frequencyOptions: { value: NotificationFrequency; label: string; sub?: string }[] = [
  { value: 'weekly', label: '週1回', sub: 'おすすめ・初期設定' },
  { value: 'daily', label: '毎日' },
  { value: 'on_rank_in', label: '自分に合うジャンルがランキングに入るたび' },
  { value: 'off', label: 'オフ' },
]

/** 身長の集計グループ（サーバーの height_bucket と同じ 5cm 刻みの四捨五入） */
function heightBucket(h: number): number {
  return Math.round(h / 5) * 5
}

/** メールアドレスの @ より前（表示名の初期値に使う） */
function emailLocalPart(email: string | null | undefined): string {
  return email ? email.split('@')[0] : ''
}

type FieldErrors = Partial<Record<'displayName' | 'heightCm' | 'gender', string>>

export function OnboardingScreen() {
  const { state, setMe, signOut } = useAuth()
  const me = state.status === 'needsOnboarding' ? state.me : null
  const firebaseUser = 'firebaseUser' in state ? state.firebaseUser : null
  const isGuest = firebaseUser?.isAnonymous ?? false

  // 表示名：すでにユーザーがいればそれを使う。なければ Google の名前 → メールの @ より前を自動で入れる。
  // どれもなければ小さな入力欄を出す（ゲストは AuthProvider が「ゲストNNNN」で登録済み）
  const autoName = (
    me?.displayName ??
    (firebaseUser?.displayName?.trim() || emailLocalPart(firebaseUser?.email))
  )
    .trim()
    .slice(0, MAX_NAME_LENGTH)
  const [displayName, setDisplayName] = useState(autoName)
  const needsNameField = !me && autoName === ''

  const [height, setHeight] = useState(me?.heightCm ?? DEFAULT_HEIGHT)
  const [gender, setGender] = useState<Gender | null>(
    me && me.gender !== 'unspecified' ? me.gender : null,
  )
  const [frequency, setFrequency] = useState<NotificationFrequency>(
    me?.notificationFrequency ?? 'weekly',
  )
  const [errors, setErrors] = useState<FieldErrors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // 長押しで連続して動かす（最初に 1 回、0.4 秒押し続けたら 0.08 秒ごと）
  const holdTimer = useRef<number | undefined>(undefined)
  function stopHold() {
    window.clearTimeout(holdTimer.current)
    window.clearInterval(holdTimer.current)
  }
  function step(d: number) {
    setHeight((h) => Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, h + d)))
  }
  function startHold(d: number) {
    stopHold()
    step(d)
    holdTimer.current = window.setTimeout(() => {
      holdTimer.current = window.setInterval(() => step(d), 80)
    }, 400)
  }
  // 画面を離れるときに止める
  useEffect(() => {
    return () => {
      window.clearTimeout(holdTimer.current)
      window.clearInterval(holdTimer.current)
    }
  }, [])

  function validate(): FieldErrors {
    const errs: FieldErrors = {}
    const name = displayName.trim()
    if (name === '') errs.displayName = '表示名を入力してください。'
    else if ([...name].length > MAX_NAME_LENGTH) errs.displayName = `表示名は${MAX_NAME_LENGTH}文字までです。`

    if (!Number.isInteger(height) || height < MIN_HEIGHT || height > MAX_HEIGHT)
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
        // すでにユーザーがいるときは、いまの表示名を変えない（ゲストの「ゲストNNNN」もそのまま）
        ...(me ? {} : { displayName: name }),
        heightCm: height,
        gender,
        // ゲストには通知の頻度を聞かない（サーバーの初期値のまま）
        ...(isGuest ? {} : { notificationFrequency: frequency }),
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
    <main>
      <form className="screen onb" onSubmit={handleSubmit} noValidate>
        <div className="onb-body">
          <div className="onb-brand">
            <img src="/icon.svg" alt="" width={34} height={34} />
            <span>需要が見えるフリマ</span>
          </div>
          <h1 className="onb-title">はじめに、2つだけ教えてください</h1>
          <p className="onb-why">
            <SparkleIcon size={18} />
            <span>あなたが持っていそうな物の需要をお知らせします</span>
          </p>

          <section className="field-card" aria-labelledby="h-lbl">
            <div className="lbl" id="h-lbl">
              身長
            </div>
            <div className="hpick">
              <button
                type="button"
                className="round"
                aria-label="1cm低くする"
                disabled={height <= MIN_HEIGHT}
                onPointerDown={(e) => {
                  if (e.button === 0) startHold(-1)
                }}
                onPointerUp={stopHold}
                onPointerLeave={stopHold}
                onPointerCancel={stopHold}
                onContextMenu={(e) => e.preventDefault()}
                onClick={(e) => e.detail === 0 && step(-1)}
              >
                −
              </button>
              <output className="hnum" htmlFor="h-range" aria-live="polite">
                <b>{height}</b>
                <span>cm</span>
              </output>
              <button
                type="button"
                className="round"
                aria-label="1cm高くする"
                disabled={height >= MAX_HEIGHT}
                onPointerDown={(e) => {
                  if (e.button === 0) startHold(1)
                }}
                onPointerUp={stopHold}
                onPointerLeave={stopHold}
                onPointerCancel={stopHold}
                onContextMenu={(e) => e.preventDefault()}
                onClick={(e) => e.detail === 0 && step(1)}
              >
                ＋
              </button>
            </div>
            <input
              id="h-range"
              type="range"
              min={SLIDER_MIN}
              max={SLIDER_MAX}
              step={1}
              value={Math.min(SLIDER_MAX, Math.max(SLIDER_MIN, height))}
              onChange={(e) => setHeight(Number(e.target.value))}
              aria-labelledby="h-lbl"
              aria-valuetext={`${height}センチ`}
              aria-invalid={!!errors.heightCm}
              aria-describedby={errors.heightCm ? 'height-error' : 'h-note'}
            />
            <div className="ruler" aria-hidden="true">
              <span>140</span>
              <span>160</span>
              <span>180</span>
              <span>200</span>
            </div>
            <p className="onb-note" id="h-note">
              {heightBucket(height)}cm前後のグループとして集計します（5cm刻み）
            </p>
            {errors.heightCm && (
              <p className="field-error" id="height-error">
                {errors.heightCm}
              </p>
            )}
          </section>

          <fieldset className="field-card">
            <legend className="visually-hidden">よく着る服は？</legend>
            <div className="lbl" aria-hidden="true">
              よく着る服は？
            </div>
            <div className="seg">
              {genderOptions.map((opt) => (
                <label key={opt.value} className="seg-opt">
                  <input
                    type="radio"
                    name="gender"
                    value={opt.value}
                    checked={gender === opt.value}
                    onChange={() => setGender(opt.value)}
                    aria-invalid={!!errors.gender}
                    aria-describedby="gender-note"
                  />
                  <span>{opt.label}</span>
                </label>
              ))}
            </div>
            <p className="onb-note" id="gender-note">
              おすすめを選ぶために使います。ほかの人には見えません
            </p>
            {errors.gender && <p className="field-error">{errors.gender}</p>}
          </fieldset>

          {!isGuest && (
            <fieldset className="field-card">
              <legend className="visually-hidden">通知の頻度</legend>
              <div className="lbl" aria-hidden="true">
                通知の頻度
              </div>
              <div className="rlist">
                {frequencyOptions.map((opt) => (
                  <label key={opt.value} className="ropt">
                    <input
                      type="radio"
                      name="frequency"
                      value={opt.value}
                      checked={frequency === opt.value}
                      onChange={() => setFrequency(opt.value)}
                      aria-describedby="freq-note"
                    />
                    <span className="rt">
                      {opt.label}
                      {opt.sub && <span className="rs">{opt.sub}</span>}
                    </span>
                  </label>
                ))}
              </div>
              <p className="onb-note" id="freq-note">
                「あなたが持っていそうな物」の需要をお知らせする頻度です。あとでマイページから変えられます。
              </p>
            </fieldset>
          )}

          {needsNameField && (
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
          )}
          {!needsNameField && errors.displayName && <p className="field-error">{errors.displayName}</p>}

          <p className="onb-note">
            <LockIcon size={16} />
            <span>身長・よく着る服はほかの人には表示されません。需要は人数だけで数えます。</span>
          </p>

          {formError && (
            <p className="error" role="alert">
              {formError}
            </p>
          )}

          <button type="button" className="btn ghost block" onClick={() => void signOut()}>
            {isGuest ? 'ログイン画面に戻る' : '別のアカウントでログインする'}
          </button>
        </div>

        <div className="onb-cta">
          <button type="submit" className="btn primary block" disabled={busy}>
            {busy ? '保存中…' : 'はじめる'}
          </button>
        </div>
      </form>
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
