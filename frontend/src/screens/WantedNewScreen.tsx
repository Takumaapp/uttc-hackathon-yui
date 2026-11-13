// 「「探してます」を投稿」（POST /api/wanted-posts）。さがすの条件（URL のクエリ）から初めの値を入れる。
// 書いた人の名前は出ない。連絡先・URL は書けない（サーバーが決まったルールで止める）。30 日で閉じる。
// 投稿すると需要（探している人）に数えられ、このアプリで似た服を買った人にお知らせが届く。
import { useMemo, useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'
import { ApiError } from '../lib/api'
import { genderTargetLabels, swatch } from '../lib/labels'
import { useMasters } from '../lib/masters'
import { heightOptions, sizeOptions } from '../lib/search'
import type { GenderTarget } from '../lib/types'
import { postWanted, WANTED_NOTE_MAX, type WantedPost } from '../lib/wanted'
import { WantedCard } from '../components/WantedCard'

const genders: [GenderTarget | null, string][] = [
  ['mens', genderTargetLabels.mens],
  ['womens', genderTargetLabels.womens],
  [null, 'どちらでも'],
]

export function WantedNewScreen() {
  const [sp] = useSearchParams()
  const navigate = useNavigate()
  const { masters, error: mastersError } = useMasters()

  const init = useMemo(() => {
    const n = (k: string) => {
      const v = Number(sp.get(k))
      return sp.get(k) && Number.isInteger(v) ? v : null
    }
    const g = sp.get('gender')
    return {
      category: sp.get('category') ?? '',
      colors: (sp.get('color') ?? '').split(',').filter(Boolean),
      gender: g === 'mens' || g === 'womens' || g === 'unisex' ? (g as GenderTarget) : null,
      height: n('height'),
      size: sp.get('size') ?? '',
      budget: n('priceMax'),
    }
  }, [sp])

  const [category, setCategory] = useState(init.category)
  const [colors, setColors] = useState<string[]>(init.colors)
  const [gender, setGender] = useState<GenderTarget | null>(init.gender)
  const [height, setHeight] = useState<number | null>(init.height)
  const [size, setSize] = useState(init.size)
  const [budget, setBudget] = useState(init.budget != null ? String(init.budget) : '')
  const [note, setNote] = useState('')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<{ post: WantedPost; notifiedLabel: string | null } | null>(null)

  async function submit(e: FormEvent) {
    e.preventDefault()
    const errs: Record<string, string> = {}
    if (!category) errs.category = 'カテゴリを選んでください。'
    const b = budget.trim() === '' ? undefined : Number(budget)
    if (b !== undefined && (!Number.isInteger(b) || b < 300 || b > 9_999_999)) errs.budget = '予算は300〜9,999,999円の整数で入れてください。'
    if ([...note].length > WANTED_NOTE_MAX) errs.note = `ひとことは${WANTED_NOTE_MAX}文字までです。`
    setErrors(errs)
    setFormError(null)
    if (Object.keys(errs).length > 0) return
    setBusy(true)
    try {
      const res = await postWanted({
        categoryCode: category,
        colorCodes: colors,
        genderTarget: gender ?? undefined,
        heightCm: height ?? undefined,
        sizeLabel: size || undefined,
        budgetMax: b,
        note: note.trim(),
      })
      setDone(res)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'WANTED_POST_REJECTED') {
        setErrors({ note: err.message })
      } else {
        setFormError(err instanceof Error ? err.message : '投稿できませんでした。')
      }
    } finally {
      setBusy(false)
    }
  }

  if (done) {
    return (
      <main className="screen tabbed">
        <PageHeader title="「探してます」を投稿" back />
        <section className="wanted-done stack">
          <p className="eyebrow-hot">
            <FlameIcon size={14} />
            投稿しました
          </p>
          <p>
            「探している人」として出品者に届きます（名前は出ません）。
            {done.notifiedLabel && (
              <>
                {' '}
                このアプリで似た服を買った<b className="hot-n">{done.notifiedLabel === '少数' ? '少数の人' : done.notifiedLabel}</b>
                にお知らせしました。
              </>
            )}
            合う服が出品されたら、お知らせで教えます。
          </p>
          <WantedCard post={done.post} />
          <div className="btn-row">
            <Link to="/hot?view=wanted" className="btn primary grow">
              探してますの一覧へ
            </Link>
            <button type="button" className="btn secondary" onClick={() => navigate(-1)}>
              戻る
            </button>
          </div>
        </section>
      </main>
    )
  }

  const err = (k: string) =>
    errors[k] ? (
      <p className="field-error" role="alert">
        {errors[k]}
      </p>
    ) : null

  return (
    <main className="screen tabbed">
      <PageHeader title="「探してます」を投稿" back />
      <p className="note">
        探している服の条件と予算を書くと、名前を伏せて公開され、持っている人の出品のきっかけになります。30日で閉じます（いつでも閉じられます）。
      </p>
      {mastersError && <p className="error">{mastersError}</p>}
      {!masters && !mastersError && <p className="muted">読み込み中…</p>}
      {masters && (
        <form className="stack" onSubmit={(e) => void submit(e)} noValidate>
          <div className="field">
            <label htmlFor="w-category">カテゴリ（必須）</label>
            <select id="w-category" value={category} onChange={(e) => setCategory(e.target.value)} aria-invalid={!!errors.category}>
              <option value="">選んでください</option>
              {masters.categories.map((p) => (
                <optgroup key={p.code} label={p.nameJa}>
                  <option value={p.code}>{p.nameJa}（すべて）</option>
                  {p.children?.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.nameJa}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
            {err('category')}
          </div>

          <fieldset className="field">
            <legend>
              色<span className="hint">いくつでも。選ばなければ色は問いません</span>
            </legend>
            <div className="cpick">
              {masters.colors.map((c) => {
                const on = colors.includes(c.code)
                return (
                  <button key={c.code} type="button" className="cchip" aria-pressed={on}
                    onClick={() => setColors(on ? colors.filter((x) => x !== c.code) : [...colors, c.code])}>
                    <span className={`cdot${c.code === 'multi' ? ' multi' : ''}`} style={{ background: swatch(c.code, c.hex) }} />
                    {c.nameJa}
                  </button>
                )
              })}
            </div>
          </fieldset>

          <fieldset className="field">
            <legend>どちら向けの服</legend>
            <div className="chips">
              {genders.map(([v, label]) => (
                <button key={label} type="button" className="cchip txt" aria-pressed={gender === v} onClick={() => setGender(v)}>
                  {label}
                </button>
              ))}
            </div>
          </fieldset>

          <fieldset className="field">
            <legend>
              身長<span className="hint">着る人の身長の目安（省略できます）</span>
            </legend>
            <div className="chips">
              <button type="button" className="cchip txt" aria-pressed={height == null} onClick={() => setHeight(null)}>
                指定なし
              </button>
              {heightOptions.map((h) => (
                <button key={h} type="button" className="cchip txt" aria-pressed={height === h} onClick={() => setHeight(height === h ? null : h)}>
                  {h}cm前後
                </button>
              ))}
            </div>
          </fieldset>

          <fieldset className="field">
            <legend>
              サイズ<span className="hint">省略できます</span>
            </legend>
            <div className="chips">
              <button type="button" className="cchip txt" aria-pressed={size === ''} onClick={() => setSize('')}>
                指定なし
              </button>
              {sizeOptions.map((s) => (
                <button key={s} type="button" className="cchip txt" aria-pressed={size === s} onClick={() => setSize(size === s ? '' : s)}>
                  {s}
                </button>
              ))}
            </div>
          </fieldset>

          <div className="field">
            <label htmlFor="w-budget">
              予算の上限<span className="hint">省略できます・送料込み</span>
            </label>
            <div className="with-unit">
              <span className="unit">¥</span>
              <input id="w-budget" type="number" inputMode="numeric" min={300} placeholder="8000" value={budget}
                onChange={(e) => setBudget(e.target.value)} aria-invalid={!!errors.budget} />
            </div>
            {err('budget')}
          </div>

          <div className="field">
            <label htmlFor="w-note">
              ひとこと<span className="hint">{[...note].length}/{WANTED_NOTE_MAX}文字・連絡先やURLは書けません</span>
            </label>
            <textarea id="w-note" rows={3} value={note} maxLength={WANTED_NOTE_MAX * 2}
              placeholder="例：通学で着られる、あたたかいものを探しています" onChange={(e) => setNote(e.target.value)}
              aria-invalid={!!errors.note} />
            {err('note')}
          </div>

          {formError && (
            <p className="error" role="alert">
              {formError}
            </p>
          )}
          <button type="submit" className="btn primary block" disabled={busy}>
            {busy ? '投稿しています…' : '「探してます」を投稿する'}
          </button>
          <p className="note">名前やアカウントは公開されません。受付中の投稿は5件まで、1日10件まで書けます。</p>
        </form>
      )}
    </main>
  )
}
