// 出品フォーム（写真 ＋ 商品の情報）。「写真で出品」と「編集」で同じものを使う。
// 写真は選んだらすぐにアップロードを始め、1 枚ずつ進み具合を出す。
// TODO(Gemini): 写真がそろったら POST /ai/listing-drafts/photos で下書きを作り、各項目に入れる（AI 下書きの PR で）。
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../lib/api'
import { conditionLabels, fieldErrorMessage, genderTargetLabels, shippingLabels } from '../lib/labels'
import { useMasters } from '../lib/masters'
import type { GenderTarget, ItemDetail, ItemInput, ShippingMethod } from '../lib/types'
import { completeUpload, downscalePhoto, putFile, requestPhotoUploads } from '../lib/upload'

const MAX_PHOTOS = 10

type Photo = {
  key: string
  previewUrl: string
  mediaId: string | null
  state: 'processing' | 'uploading' | 'done' | 'error'
  progress: number // 0〜1
  revoke: boolean // 画面で作ったプレビュー URL（あとで片付ける）
}

type Errors = Record<string, string>

type Props = {
  /** 編集のときの今の中身。新しく出品するときは undefined */
  initial?: ItemDetail
  submitLabel: string
  /** 「スタンバイに登録」のボタンも出すか（新しく出品するときだけ） */
  allowStandby?: boolean
  onSubmit: (input: ItemInput) => Promise<void>
}

let keySeq = 0
const newKey = () => `p${++keySeq}`

export function ItemForm({ initial, submitLabel, allowStandby, onSubmit }: Props) {
  const { masters, error: mastersError } = useMasters()

  const [photos, setPhotos] = useState<Photo[]>(
    () =>
      initial?.media
        .filter((m) => m.type === 'photo')
        .map((m) => ({ key: newKey(), previewUrl: m.url, mediaId: m.id, state: 'done', progress: 1, revoke: false })) ??
      [],
  )
  // 動画は今回の画面では選べないが、編集のときに元の動画を消さないように覚えておく
  const keptVideoIds = initial?.media.filter((m) => m.type === 'video').map((m) => m.id) ?? []

  const [title, setTitle] = useState(initial?.title ?? '')
  const [description, setDescription] = useState(initial?.description ?? '')
  const [categoryCode, setCategoryCode] = useState(initial?.category.code ?? '')
  const [colorCode, setColorCode] = useState(initial?.color?.code ?? '')
  const [materialCode, setMaterialCode] = useState(initial?.material?.code ?? '')
  const [brand, setBrand] = useState(initial?.brand ?? '')
  const [sizeLabel, setSizeLabel] = useState(initial?.sizeLabel ?? '')
  const [condition, setCondition] = useState<number | null>(initial?.condition ?? null)
  const [price, setPrice] = useState(initial?.price != null ? String(initial.price) : '')
  const [shipping, setShipping] = useState<ShippingMethod>(initial?.shippingMethod ?? 'anonymous_small')
  const [gender, setGender] = useState<GenderTarget>(initial?.genderTarget ?? 'unisex')
  const [fitMin, setFitMin] = useState(initial?.fitHeight ? String(initial.fitHeight.min) : '')
  const [fitMax, setFitMax] = useState(initial?.fitHeight ? String(initial.fitHeight.max) : '')

  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  // 画面を離れるときに、作ったプレビュー URL を片付ける
  const photosRef = useRef(photos)
  useEffect(() => {
    photosRef.current = photos
  }, [photos])
  useEffect(
    () => () => {
      for (const p of photosRef.current) if (p.revoke) URL.revokeObjectURL(p.previewUrl)
    },
    [],
  )

  function patchPhoto(key: string, patch: Partial<Photo>) {
    setPhotos((ps) => ps.map((p) => (p.key === key ? { ...p, ...patch } : p)))
  }

  async function addFiles(files: FileList | null) {
    if (!files || files.length === 0) return
    const room = MAX_PHOTOS - photos.length
    const picked = Array.from(files).slice(0, room)
    if (files.length > room) setFormError(`写真は${MAX_PHOTOS}枚までです。`)
    if (picked.length === 0) return

    const added: Photo[] = picked.map((f) => ({
      key: newKey(),
      previewUrl: URL.createObjectURL(f),
      mediaId: null,
      state: 'processing',
      progress: 0,
      revoke: true,
    }))
    setPhotos((ps) => [...ps, ...added])

    try {
      const blobs = await Promise.all(picked.map(downscalePhoto))
      const targets = await requestPhotoUploads(blobs)
      await Promise.all(
        targets.map(async (t, i) => {
          const key = added[i].key
          try {
            patchPhoto(key, { state: 'uploading' })
            await putFile(t, blobs[i], (r) => patchPhoto(key, { progress: r }))
            await completeUpload(t.mediaId)
            patchPhoto(key, { state: 'done', progress: 1, mediaId: t.mediaId })
          } catch {
            patchPhoto(key, { state: 'error' })
          }
        }),
      )
    } catch (err) {
      for (const p of added) patchPhoto(p.key, { state: 'error' })
      setFormError(
        err instanceof ApiError && err.code === 'VALIDATION_ERROR'
          ? 'この写真は使えません（JPEG・PNG・WebP で 10MB まで）。'
          : err instanceof Error
            ? err.message
            : '写真を送れませんでした。',
      )
    }
  }

  function removePhoto(key: string) {
    setPhotos((ps) => {
      const p = ps.find((x) => x.key === key)
      if (p?.revoke) URL.revokeObjectURL(p.previewUrl)
      return ps.filter((x) => x.key !== key)
    })
  }

  function movePhoto(index: number, delta: number) {
    setPhotos((ps) => {
      const to = index + delta
      if (to < 0 || to >= ps.length) return ps
      const next = [...ps]
      ;[next[index], next[to]] = [next[to], next[index]]
      return next
    })
  }

  function buildInput(status: 'listed' | 'standby'): { input: ItemInput; errs: Errors } {
    const errs: Errors = {}
    if (title.trim() === '') errs.title = 'タイトルを入れてください。'
    if (categoryCode === '') errs.categoryCode = 'カテゴリを選んでください。'
    if (condition == null) errs.condition = '商品の状態を選んでください。'
    const priceNum = price.trim() === '' ? undefined : Number(price)
    if (priceNum !== undefined && (!Number.isInteger(priceNum) || priceNum < 300 || priceNum > 9_999_999))
      errs.price = '価格は300〜9,999,999円の整数で入れてください。'
    if (status === 'listed' && priceNum === undefined) errs.price = '出品するには価格を入れてください。'
    const done = photos.filter((p) => p.state === 'done' && p.mediaId)
    if (photos.some((p) => p.state === 'processing' || p.state === 'uploading'))
      errs.photos = '写真のアップロードが終わるまでお待ちください。'
    else if (status === 'listed' && done.length === 0) errs.photos = '写真を1枚以上入れてください。'

    let fitHeight: ItemInput['fitHeight']
    if (fitMin !== '' || fitMax !== '') {
      const a = Number(fitMin)
      const b = Number(fitMax)
      if (fitMin === '' || fitMax === '') errs.fitHeight = '下限と上限の両方を入れてください。'
      else if (!Number.isInteger(a) || !Number.isInteger(b) || a < 100 || b > 230)
        errs.fitHeight = '身長は100〜230cmの整数で入れてください。'
      else if (a > b) errs.fitHeight = '下限は上限以下にしてください。'
      // 出品者が入れた値なので source は seller（AI の推定を使う画面ができたら ai を送る）
      else fitHeight = { min: a, max: b, source: 'seller' }
    }

    const input: ItemInput = {
      status,
      title: title.trim(),
      description: description.trim(),
      categoryCode,
      brand: brand.trim(),
      sizeLabel: sizeLabel.trim(),
      condition: condition ?? undefined,
      price: priceNum,
      shippingMethod: shipping,
      genderTarget: gender,
      fitHeight,
      mediaIds: [...done.map((p) => p.mediaId!), ...keptVideoIds],
    }
    if (colorCode) input.colorCode = colorCode
    if (materialCode) input.materialCode = materialCode
    return { input, errs }
  }

  async function submit(status: 'listed' | 'standby') {
    const { input, errs } = buildInput(status)
    setErrors(errs)
    setFormError(null)
    if (Object.keys(errs).length > 0) {
      setFormError('入力内容を確認してください。')
      return
    }
    setBusy(true)
    try {
      await onSubmit(input)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') {
        const next: Errors = {}
        for (const [field, reason] of Object.entries(err.fields)) {
          next[field === 'mediaIds' ? 'photos' : field] = fieldErrorMessage(field, reason)
        }
        setErrors(next)
        setFormError('入力内容を確認してください。')
      } else {
        setFormError(err instanceof Error ? err.message : '保存できませんでした。')
      }
      setBusy(false)
    }
  }

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    void submit(initial?.status === 'standby' ? 'standby' : 'listed')
  }

  if (mastersError) return <p className="error">{mastersError}</p>
  if (!masters) return <p className="muted">読み込み中…</p>

  const err = (name: string) =>
    errors[name] ? (
      <p className="field-error" id={`${name}-error`}>
        {errors[name]}
      </p>
    ) : null

  return (
    <form className="stack" onSubmit={handleSubmit} noValidate>
      <section className="field">
        <span className="flabel">
          写真<span className="hint">最大{MAX_PHOTOS}枚。1枚目が一覧の表紙になります</span>
        </span>
        <div className="pgrid">
          {photos.map((p, i) => (
            <div key={p.key} className={`pslot${p.state === 'error' ? ' failed' : ''}`}>
              <img src={p.previewUrl} alt={`写真 ${i + 1}`} />
              {i === 0 && <span className="pslot-l">表紙</span>}
              {(p.state === 'processing' || p.state === 'uploading') && (
                <span className="pprog" aria-label={`アップロード中 ${Math.round(p.progress * 100)}%`}>
                  <span style={{ width: `${Math.round(p.progress * 100)}%` }} />
                </span>
              )}
              {p.state === 'error' && <span className="pslot-err">失敗しました</span>}
              <div className="pslot-act">
                <button type="button" onClick={() => movePhoto(i, -1)} disabled={i === 0} aria-label="前へ">
                  ←
                </button>
                <button type="button" onClick={() => removePhoto(p.key)} aria-label="この写真を外す">
                  ×
                </button>
                <button type="button" onClick={() => movePhoto(i, 1)} disabled={i === photos.length - 1} aria-label="後ろへ">
                  →
                </button>
              </div>
            </div>
          ))}
          {photos.length < MAX_PHOTOS && (
            <button type="button" className="pslot add" onClick={() => fileInput.current?.click()}>
              <span aria-hidden="true">＋</span>
              <span>写真を追加</span>
            </button>
          )}
        </div>
        <input
          ref={fileInput}
          type="file"
          accept="image/jpeg,image/png,image/webp,image/*"
          multiple
          hidden
          onChange={(e) => {
            void addFiles(e.target.files)
            e.target.value = '' // 同じ写真をもう一度選べるように
          }}
        />
        {err('photos')}
      </section>

      <div className="field">
        <label htmlFor="title">タイトル</label>
        <input id="title" type="text" maxLength={50} value={title} onChange={(e) => setTitle(e.target.value)}
          aria-invalid={!!errors.title} aria-describedby={errors.title ? 'title-error' : undefined} />
        {err('title')}
      </div>

      <div className="field">
        <label htmlFor="description">
          商品の説明<span className="hint">1000文字まで</span>
        </label>
        <textarea id="description" rows={5} value={description} onChange={(e) => setDescription(e.target.value)}
          aria-invalid={!!errors.description} />
        {err('description')}
      </div>

      <div className="field">
        <label htmlFor="category">カテゴリ</label>
        <select id="category" value={categoryCode} onChange={(e) => setCategoryCode(e.target.value)}
          aria-invalid={!!errors.categoryCode}>
          <option value="">選んでください</option>
          {masters.categories.map((parent) => (
            <optgroup key={parent.code} label={parent.nameJa}>
              {parent.children?.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.nameJa}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
        {err('categoryCode')}
      </div>

      <fieldset className="field">
        <legend>色</legend>
        <div className="cpick">
          {masters.colors.map((c) => (
            <button key={c.code} type="button" className="cchip" aria-pressed={colorCode === c.code}
              onClick={() => setColorCode(colorCode === c.code ? '' : c.code)}>
              <span className={`cdot${c.code === 'multi' ? ' multi' : ''}`} style={{ background: swatch(c.code, c.hex) }} />
              {c.nameJa}
            </button>
          ))}
        </div>
        {err('colorCode')}
      </fieldset>

      <div className="field">
        <label htmlFor="material">素材</label>
        <select id="material" value={materialCode} onChange={(e) => setMaterialCode(e.target.value)}>
          <option value="">指定しない</option>
          {masters.materials.map((m) => (
            <option key={m.code} value={m.code}>
              {m.nameJa}
            </option>
          ))}
        </select>
        {err('materialCode')}
      </div>

      <div className="row2">
        <div className="field">
          <label htmlFor="brand">ブランド</label>
          <input id="brand" type="text" maxLength={60} value={brand} onChange={(e) => setBrand(e.target.value)} />
          {err('brand')}
        </div>
        <div className="field">
          <label htmlFor="size">サイズ表記</label>
          <input id="size" type="text" maxLength={30} placeholder="M、26.5cm など" value={sizeLabel}
            onChange={(e) => setSizeLabel(e.target.value)} />
          {err('sizeLabel')}
        </div>
      </div>

      <fieldset className="field">
        <legend>商品の状態</legend>
        <div className="rlist">
          {Object.entries(conditionLabels).map(([v, label]) => (
            <label key={v} className="ropt">
              <input type="radio" name="condition" checked={condition === Number(v)} onChange={() => setCondition(Number(v))} />
              <span>{label}</span>
            </label>
          ))}
        </div>
        {err('condition')}
      </fieldset>

      <fieldset className="field">
        <legend>どちら向けの服？</legend>
        <div className="seg">
          {(Object.keys(genderTargetLabels) as GenderTarget[]).map((g) => (
            <label key={g} className="seg-opt">
              <input type="radio" name="gender" checked={gender === g} onChange={() => setGender(g)} />
              <span>{genderTargetLabels[g]}</span>
            </label>
          ))}
        </div>
        {err('genderTarget')}
      </fieldset>

      <fieldset className="field">
        <legend>
          合う身長の目安<span className="hint">任意。身長で探す人に届きやすくなります</span>
        </legend>
        <div className="with-unit">
          <input type="number" inputMode="numeric" placeholder="165" aria-label="下限（cm）" value={fitMin}
            onChange={(e) => setFitMin(e.target.value)} aria-invalid={!!errors.fitHeight} />
          <span className="unit">〜</span>
          <input type="number" inputMode="numeric" placeholder="175" aria-label="上限（cm）" value={fitMax}
            onChange={(e) => setFitMax(e.target.value)} aria-invalid={!!errors.fitHeight} />
          <span className="unit">cm</span>
        </div>
        {err('fitHeight')}
      </fieldset>

      <div className="field">
        <label htmlFor="shipping">配送方法</label>
        <select id="shipping" value={shipping} onChange={(e) => setShipping(e.target.value as ShippingMethod)}>
          {(Object.keys(shippingLabels) as ShippingMethod[]).map((s) => (
            <option key={s} value={s}>
              {shippingLabels[s]}
            </option>
          ))}
        </select>
        {err('shippingMethod')}
      </div>

      <div className="field">
        <label htmlFor="price">
          価格<span className="hint">300〜9,999,999円・送料込み</span>
        </label>
        <div className="with-unit">
          <span className="unit">¥</span>
          <input id="price" type="number" inputMode="numeric" min={300} placeholder="4800" value={price}
            onChange={(e) => setPrice(e.target.value)} aria-invalid={!!errors.price} />
        </div>
        {err('price')}
      </div>

      {formError && (
        <p className="error" role="alert">
          {formError}
        </p>
      )}

      <div className="cta-bar col">
        <button type="submit" className="btn primary block" disabled={busy}>
          {busy ? '保存中…' : submitLabel}
        </button>
        {allowStandby && (
          <button type="button" className="btn ghost block" disabled={busy} onClick={() => void submit('standby')}>
            出品せずスタンバイに登録
          </button>
        )}
      </div>
    </form>
  )
}

// マルチカラーは 1 色で塗れないので、虹色の円にする
function swatch(code: string, hex: string): string {
  return code === 'multi' ? 'conic-gradient(#d0312d, #f2c94c, #2e8b57, #2f6fd6, #7e57c2, #d0312d)' : hex
}
