// 出品フォーム（写真・動画 ＋ 商品の情報）。「写真で出品」「動画でしゃべって出品」と「編集」で同じものを使う。
// 写真は選んだらすぐにアップロードを始め、1 枚ずつ進み具合を出す。
// 「写真で出品」では、写真がそろったら AI（POST /ai/listing-drafts/photos）に下書きを作ってもらい、各項目に入れる。
// 「動画でしゃべって出品」（mode="video"）では、動画を選ぶと 1 コマを表紙の写真にして動画と一緒に送り、
// 送り終わったら AI（POST /ai/listing-drafts/video）が映像と話した内容から下書きを作る（数十秒。その間は「解析中」）。
// ブランドを入れると「公式の情報をAIで調べる」（OfficialInfoPanel）が使え、チェックした情報だけを説明文に足せる（編集でも使える）。
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { useAuth } from '../auth/AuthContext'
import { ApiError } from '../lib/api'
import { profileHint, requestPhotoDraft, requestVideoDraft, type DraftHint } from '../lib/aiDraft'
import { conditionLabels, fieldErrorMessage, genderTargetLabels, shippingLabels, swatch } from '../lib/labels'
import { useMasters } from '../lib/masters'
import { OfficialInfoPanel } from './OfficialInfoPanel'
import { PriceInsightPanel } from './PriceInsightPanel'
import { ReferencePricePanel } from './ReferencePricePanel'
import { SeekersLine } from './SeekersLine'
import SafetyNotice from './SafetyNotice'
import type { AIDraft, GenderTarget, ItemDetail, ItemInput, PriceNegotiation, ShippingMethod } from '../lib/types'
import {
  completeUpload,
  downscalePhoto,
  MAX_VIDEO_BYTES,
  MAX_VIDEO_SECONDS,
  putFile,
  readVideoInfo,
  requestPhotoUploads,
  requestVideoUploads,
  videoContentType,
} from '../lib/upload'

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

/** 入力チェックの対象の項目。画面に並ぶ順（上から）。エラーのとき、いちばん上の項目まで動かす */
const FIELD_ORDER: { name: string; label: string }[] = [
  { name: 'video', label: '動画' },
  { name: 'photos', label: '写真' },
  { name: 'title', label: 'タイトル' },
  { name: 'description', label: '商品の説明' },
  { name: 'categoryCode', label: 'カテゴリ' },
  { name: 'colorCode', label: '色' },
  { name: 'materialCode', label: '素材' },
  { name: 'brand', label: 'ブランド' },
  { name: 'sizeLabel', label: 'サイズ' },
  { name: 'condition', label: '商品の状態' },
  { name: 'genderTarget', label: '対象' },
  { name: 'fitHeight', label: '合う身長' },
  { name: 'shippingMethod', label: '配送方法' },
  { name: 'price', label: '価格' },
  { name: 'priceNegotiationMin', label: '値下げの下限' },
]

/** AI が埋められる項目（API の下書きの項目名と同じ。価格だけは suggestedPrice → price） */
type AIField =
  | 'title'
  | 'description'
  | 'categoryCode'
  | 'colorCode'
  | 'materialCode'
  | 'brand'
  | 'sizeLabel'
  | 'condition'
  | 'genderTarget'
  | 'fitHeight'
  | 'price'

type AIState = { status: 'idle' } | { status: 'running' } | { status: 'error'; message: string } | { status: 'done' }

// 「AIが解析中」の画面で順に見せる手順（docs/wireframe/index.html の試作と同じ）
const AI_STEPS = {
  photo: ['写真から色・形・カテゴリを読み取り', 'タグの文字（サイズ・素材）を読み取り', '状態・合う身長の目安を推定'],
  video: ['映像から色・形・カテゴリを読み取り', '話した内容を聞き取り', '状態・サイズ・合う身長の目安を推定'],
}

/** 動画（しゃべるだけ出品）の状態 */
type VideoState =
  | { status: 'none' }
  | { status: 'processing'; previewUrl: string }
  | { status: 'uploading'; previewUrl: string; progress: number; durationSec: number }
  | { status: 'done'; previewUrl: string; mediaId: string; durationSec: number }
  | { status: 'error'; previewUrl: string | null; message: string }

type Props = {
  /** photo（写真で出品・編集）か video（動画でしゃべって出品）。video では動画を選ぶ欄が上に出て、AI は動画から下書きする */
  mode?: 'photo' | 'video'
  /** 編集のときの今の中身。新しく出品するときは undefined */
  initial?: ItemDetail
  submitLabel: string
  /** AI の下書きを使うか（「写真で出品」「動画でしゃべって出品」だけ。編集では使わない） */
  enableAIDraft?: boolean
  onSubmit: (input: ItemInput) => Promise<void>
  /** 新しく出品するときに先に入れておく値（ホットの「この条件で出品する」から）。AI の下書きはこれを上書きしない */
  prefill?: ItemPrefill
  /**
   * ワンタップ再出品の下書き（このアプリで買った服から作った非公開の商品）を出品するとき（2026-11-01）：
   * 送る状態をいつも listed にし、商品の状態は前の持ち主のときのまま使わず、選び直してもらう
   */
  relist?: { previousCondition: number }
}

export type ItemPrefill = {
  categoryCode?: string
  colorCode?: string
  genderTarget?: GenderTarget
  fitHeight?: { min: number; max: number }
  /** 「撮るだけ需要チェック」から来たとき：アップロード済みの写真（もう一度送らない）。このフォームが持ち主になり、プレビュー URL は離れるときに片付ける */
  photo?: { mediaId: string; previewUrl: string }
  /** 同じく、チェックのときに作った AI の下書き（もう一度 AI を呼ばずに各項目に入れる） */
  draft?: { draft: AIDraft; jobId: string; /** 画面で確認した条件が下書きと食い違うとき：下書きの文章は使わず、この条件で書き直してもらう */ rewriteWith?: DraftHint }
}

/** 先に入れてある条件（ホット・需要チェックから）があれば、AI の文章をそれに合わせるために渡す */
function prefillHint(p?: ItemPrefill): DraftHint | undefined {
  if (!p || (!p.genderTarget && !p.fitHeight)) return undefined
  return { genderTarget: p.genderTarget, fitHeightMin: p.fitHeight?.min, fitHeightMax: p.fitHeight?.max }
}

let keySeq = 0
const newKey = () => `p${++keySeq}`

export function ItemForm({ mode = 'photo', initial, submitLabel, enableAIDraft, onSubmit, prefill, relist }: Props) {
  const { masters, error: mastersError } = useMasters()
  const { state: auth } = useAuth()
  const me = 'me' in auth ? auth.me : null

  const [photos, setPhotos] = useState<Photo[]>(
    () =>
      initial?.media
        .filter((m) => m.type === 'photo')
        .map((m) => ({ key: newKey(), previewUrl: m.url, mediaId: m.id, state: 'done', progress: 1, revoke: false })) ??
      (prefill?.photo
        ? [{ key: newKey(), previewUrl: prefill.photo.previewUrl, mediaId: prefill.photo.mediaId, state: 'done', progress: 1, revoke: true }]
        : []),
  )
  // 編集のときは元の動画を消さないように覚えておく（動画の入れかえは編集ではできない）
  const keptVideoIds = initial?.media.filter((m) => m.type === 'video').map((m) => m.id) ?? []
  // 動画でしゃべって出品：選んだ動画の状態
  const [video, setVideo] = useState<VideoState>({ status: 'none' })
  const [transcript, setTranscript] = useState<string | null>(null) // AI が聞き取った話の内容
  const videoInput = useRef<HTMLInputElement>(null)

  const [title, setTitle] = useState(initial?.title ?? '')
  const [description, setDescription] = useState(initial?.description ?? '')
  const [categoryCode, setCategoryCode] = useState(initial?.category.code ?? prefill?.categoryCode ?? '')
  const [colorCode, setColorCode] = useState(initial?.color?.code ?? prefill?.colorCode ?? '')
  const [materialCode, setMaterialCode] = useState(initial?.material?.code ?? '')
  const [brand, setBrand] = useState(initial?.brand ?? '')
  const [sizeLabel, setSizeLabel] = useState(initial?.sizeLabel ?? '')
  const [condition, setCondition] = useState<number | null>(relist ? null : (initial?.condition ?? null))
  const [price, setPrice] = useState(initial?.price != null ? String(initial.price) : '')
  // この条件を探している人の予算の中心（わかったときだけ。価格欄の入力の目安に出す）
  const [budgetHint, setBudgetHint] = useState<number | null>(null)
  // AI の下書きの価格（中古相場の目安）。価格の目安（PriceInsightPanel）でデータが足りないときに出す
  const [aiPrice, setAIPrice] = useState<number | null>(null)
  // 配送方法：自分で選ぶまでは、カテゴリから決める（アウター・ブーツは大きめ）。null＝まだ選んでいない（2026-11-16）
  const [shippingChoice, setShipping] = useState<ShippingMethod | null>(initial?.shippingMethod ?? null)
  const shipping: ShippingMethod = shippingChoice ?? autoShipping(categoryCode)
  // 値下げ交渉（受け付ける / 受け付けない）と「〇円まで」の下限（空欄なら下限なし）
  const [negotiation, setNegotiation] = useState<PriceNegotiation>(initial?.priceNegotiation ?? 'ok')
  const [negotiationMin, setNegotiationMin] = useState(initial?.priceNegotiationMin != null ? String(initial.priceNegotiationMin) : '')
  const [gender, setGender] = useState<GenderTarget>(initial?.genderTarget ?? prefill?.genderTarget ?? 'unisex')
  const [fitMin, setFitMin] = useState(initial?.fitHeight ? String(initial.fitHeight.min) : prefill?.fitHeight ? String(prefill.fitHeight.min) : '')
  const [fitMax, setFitMax] = useState(initial?.fitHeight ? String(initial.fitHeight.max) : prefill?.fitHeight ? String(prefill.fitHeight.max) : '')
  // 身長の幅を決めたのが AI か出品者か（AI の値をそのまま使ったときだけ ai を送る）
  const [fitSource, setFitSource] = useState<'ai' | 'seller'>(initial?.fitHeight?.source ?? 'seller')

  // AI の下書き
  const [ai, setAI] = useState<AIState>({ status: 'idle' })
  const [aiJobId, setAIJobId] = useState<string | null>(null)
  // 新品の参考価格を調べたジョブ ID（価格が見つかったときだけ。出品と一緒に送る。編集では使わない）
  const [refJobId, setRefJobId] = useState<string | null>(null)
  const [aiFilled, setAIFilled] = useState<Set<AIField>>(new Set()) // 「AI」の印を付ける項目（出品者が直したら外す）
  const [aiCheck, setAICheck] = useState<Set<AIField>>(new Set()) // 自信が低い・確かめてほしい項目
  const [aiDraft, setAIDraft] = useState<AIDraft | null>(null)
  const autoRan = useRef(false)
  // 需要チェックの下書きの説明文を、確認した条件に合わせて書き直している間（フォームは使える。タイトルと説明の欄にだけ小さく出す）
  const [rewriting, setRewriting] = useState(false)

  const [errors, setErrors] = useState<Errors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  // 画面を離れるときに、作ったプレビュー URL を片付ける
  const photosRef = useRef(photos)
  const videoRef = useRef(video)
  useEffect(() => {
    photosRef.current = photos
    videoRef.current = video
  }, [photos, video])
  useEffect(
    () => () => {
      for (const p of photosRef.current) if (p.revoke) URL.revokeObjectURL(p.previewUrl)
      const v = videoRef.current
      if (v.status !== 'none' && v.previewUrl) URL.revokeObjectURL(v.previewUrl)
    },
    [],
  )

  // 書き直しが終わったときに「いまの入力」を見るための ref（出品者が直していたら上書きしない）
  const textRef = useRef({ title, description })
  useEffect(() => {
    textRef.current = { title, description }
  }, [title, description])

  const videoBusy = video.status === 'processing' || video.status === 'uploading'
  const uploading = photos.some((p) => p.state === 'processing' || p.state === 'uploading') || videoBusy
  const donePhotoIds = photos.filter((p) => p.state === 'done' && p.mediaId).map((p) => p.mediaId!)
  const videoMediaId = video.status === 'done' ? video.mediaId : null

  // 何も入力していない（AI が上書きしても困らない）か。ホットから先に入れておいた値は、入力していないものとみなす
  const formEmpty =
    title === '' &&
    description === '' &&
    categoryCode === (prefill?.categoryCode ?? '') &&
    colorCode === (prefill?.colorCode ?? '') &&
    materialCode === '' &&
    brand === '' &&
    sizeLabel === '' &&
    condition == null &&
    price === '' &&
    fitMin === (prefill?.fitHeight ? String(prefill.fitHeight.min) : '') &&
    fitMax === (prefill?.fitHeight ? String(prefill.fitHeight.max) : '')

  // 写真（動画のときは動画）が上がり、フォームがまだ空なら、1 回だけ自動で AI に下書きを頼む。
  // ボタンを押す手間を省くため。入力を始めたあと・2 回目以降は、ボタンを押したときだけ動く（勝手に書きかえない）。
  // 需要チェックから来たときは、作ってある下書きを 1 回だけ入れる（写真は送り済み・AI も呼び済み）
  useEffect(() => {
    const d = prefill?.draft
    if (!enableAIDraft || !d || autoRan.current) return
    autoRan.current = true
    fillFromCheckedDraft(d.draft, d.jobId, d.rewriteWith)
  })

  const aiReady = mode === 'video' ? videoMediaId != null && !uploading : donePhotoIds.length > 0 && !uploading
  useEffect(() => {
    if (!enableAIDraft || autoRan.current || !aiReady || !formEmpty) return
    autoRan.current = true
    void runAIDraft()
  })

  /** 需要チェックで作ってあった下書きを入れる（AI は呼ばない） */
  function fillFromCheckedDraft(d: AIDraft, jobId: string, rewriteWith?: DraftHint) {
    if (!rewriteWith) {
      applyDraft(d)
      setAIJobId(jobId)
      setAIDraft(d)
      setAI({ status: 'done' })
      return
    }
    // 画面で直した対象・身長が下書きと食い違う：フォームは下書きのままですぐ使えるようにして、
    // 確認した条件を渡したタイトルと説明文の書き直しは裏で進める（できたら入れ替える）
    applyDraft(d)
    setAIJobId(jobId)
    setAIDraft(d)
    setAI({ status: 'done' })
    void rewriteText(d, rewriteWith)
  }

  async function rewriteText(d: AIDraft, hint: DraftHint) {
    setRewriting(true)
    try {
      const res = await requestPhotoDraft(prefill?.photo ? [prefill.photo.mediaId] : donePhotoIds, hint)
      // 待っている間に出品者が直していたら、そちらを優先（下書きのままの欄だけ入れ替える）
      const cur = textRef.current
      const swapTitle = cur.title === d.title && res.draft.title !== ''
      const swapDesc = cur.description === d.description && res.draft.description !== ''
      if (swapTitle) setTitle(res.draft.title)
      if (swapDesc) setDescription(res.draft.description)
      setAIFilled((s) => {
        const next = new Set(s)
        if (swapTitle) next.add('title')
        if (swapDesc) next.add('description')
        return next
      })
      setAIJobId(res.jobId)
      setAIDraft({ ...d, title: swapTitle ? res.draft.title : d.title, description: swapDesc ? res.draft.description : d.description })
    } catch {
      // 書き直せなくても、下書きの文章はそのまま使える（確認してから出品してもらう）
    } finally {
      setRewriting(false)
    }
  }

  async function runAIDraft() {
    if (!aiReady || ai.status === 'running') return
    autoRan.current = true
    setAI({ status: 'running' })
    try {
      let draft: AIDraft
      let jobId: string
      if (mode === 'video' && videoMediaId) {
        // 動画の解析は数十秒かかることがある（サーバーは終わるまで待ってから返す）
        const res = await requestVideoDraft(videoMediaId, profileHint(me))
        draft = res.draft
        jobId = res.jobId
        setTranscript(res.transcript || null)
      } else {
        // 先に入れてある条件（ホット・需要チェックから）があればそれ。なければプロフィールの性別・身長（AI が確かと言い切らないときだけ使う）
        const res = await requestPhotoDraft(donePhotoIds, prefillHint(prefill) ?? profileHint(me))
        draft = res.draft
        jobId = res.jobId
      }
      applyDraft(draft)
      setAIJobId(jobId)
      setAIDraft(draft)
      setAI({ status: 'done' })
    } catch (err) {
      const message =
        err instanceof ApiError && err.status === 429
          ? err.message
          : err instanceof ApiError && err.status === 502
            ? 'AIの下書きを作れませんでした。もう一度ためすか、そのまま入力してください。'
            : err instanceof Error
              ? err.message
              : 'AIの下書きを作れませんでした。'
      setAI({ status: 'error', message })
    }
  }

  /**
   * 動画を選んだら：長さ・大きさを確かめ、1 コマを表紙の写真にして、表紙と動画を一緒にアップロードする。
   * 表紙は写真の 1 枚目に入る（一覧のカードの写真になる。出品には写真が 1 枚以上いるため）。
   */
  async function pickVideo(file: File | undefined) {
    if (!file) return
    setFormError(null)
    const prev = video
    if (prev.status !== 'none' && prev.previewUrl) URL.revokeObjectURL(prev.previewUrl)
    const contentType = videoContentType(file)
    if (!contentType) {
      setVideo({ status: 'error', previewUrl: null, message: 'この形式の動画は使えません（MP4・MOV・WebM）。' })
      return
    }
    if (file.size > MAX_VIDEO_BYTES) {
      setVideo({ status: 'error', previewUrl: null, message: '動画は100MBまでです。短く撮り直すか、画質を下げてください。' })
      return
    }
    const previewUrl = URL.createObjectURL(file)
    setVideo({ status: 'processing', previewUrl })
    try {
      const info = await readVideoInfo(file)
      if (info.durationSec > MAX_VIDEO_SECONDS) {
        setVideo({ status: 'error', previewUrl, message: `動画は${MAX_VIDEO_SECONDS / 60}分までです（この動画は約${info.durationSec}秒）。` })
        return
      }
      const targets = await requestVideoUploads(file, info.durationSec, info.cover)
      const videoTarget = targets[targets.length - 1]
      const coverTarget = info.cover ? targets[0] : null
      setVideo({ status: 'uploading', previewUrl, progress: 0, durationSec: info.durationSec })

      // 表紙の写真（小さい）を先に送って、写真の 1 枚目に入れる
      let coverKey: string | null = null
      if (coverTarget && info.cover) {
        const cover = info.cover
        coverKey = newKey()
        const coverUrl = URL.createObjectURL(cover)
        setPhotos((ps) => [{ key: coverKey!, previewUrl: coverUrl, mediaId: null, state: 'uploading', progress: 0, revoke: true }, ...ps])
        try {
          await putFile(coverTarget, cover, () => {})
          await completeUpload(coverTarget.mediaId)
          patchPhoto(coverKey, { state: 'done', progress: 1, mediaId: coverTarget.mediaId })
        } catch {
          patchPhoto(coverKey, { state: 'error' })
        }
      }

      await putFile(videoTarget, file, (r) =>
        setVideo((v) => (v.status === 'uploading' ? { ...v, progress: r } : v)),
      )
      await completeUpload(videoTarget.mediaId)
      setVideo({ status: 'done', previewUrl, mediaId: videoTarget.mediaId, durationSec: info.durationSec })
      if (!info.cover) {
        setFormError('動画から表紙の写真を作れませんでした。写真を1枚追加してください（一覧の表紙になります）。')
      }
    } catch (err) {
      setVideo({
        status: 'error',
        previewUrl,
        message:
          err instanceof ApiError && err.code === 'VALIDATION_ERROR'
            ? 'この動画は使えません（MP4・MOV・WebM、100MB・3分まで）。'
            : err instanceof Error
              ? err.message
              : '動画を送れませんでした。',
      })
    }
  }

  function removeVideo() {
    if (video.status !== 'none' && video.previewUrl) URL.revokeObjectURL(video.previewUrl)
    setVideo({ status: 'none' })
    setTranscript(null)
  }

  /**
   * 下書きを各項目に入れる。出品者が自分で入れた値は上書きしない
   * （空の項目と、前回 AI が入れたまま直していない項目だけを書きかえる）。
   */
  function applyDraft(d: AIDraft) {
    const filled = new Set<AIField>()
    const canWrite = (field: AIField, empty: boolean) => empty || aiFilled.has(field)
    const put = <T,>(field: AIField, empty: boolean, value: T | null | undefined, set: (v: T) => void) => {
      if (value == null || value === '' || !canWrite(field, empty)) return
      set(value)
      filled.add(field)
    }

    put('title', title === '', d.title, setTitle)
    put('description', description === '', d.description, setDescription)
    put('categoryCode', categoryCode === '', d.categoryCode, setCategoryCode)
    put('colorCode', colorCode === '', d.colorCode, setColorCode)
    put('materialCode', materialCode === '', d.materialCode, setMaterialCode)
    put('brand', brand === '', d.brand, setBrand)
    put('sizeLabel', sizeLabel === '', d.sizeLabel, setSizeLabel)
    // 商品の状態（傷・汚れ）は AI に決めさせず、出品者に選んでもらう。
    // 写真だけでは分からず、説明とちがう品が届いたときのトラブルのもとになるため。
    // 対象は「ユニセックス」が初めの値なので、まだ AI 以外が触っていなければ書きかえる
    put('genderTarget', gender === 'unisex', d.genderTarget, setGender)
    if (d.fitHeight && canWrite('fitHeight', fitMin === '' && fitMax === '')) {
      setFitMin(String(d.fitHeight.min))
      setFitMax(String(d.fitHeight.max))
      setFitSource('ai')
      filled.add('fitHeight')
    }
    // 価格欄には AI の値を入れない（下の「価格の目安」＝探している人の予算と食い違うため）。データが足りないときの代わりの案としてだけ持っておく
    if (d.suggestedPrice != null) setAIPrice(d.suggestedPrice)

    setAIFilled(filled)
    // 目立たせるのは、AI が入れた項目と、AI が埋められなかった必須の項目（タイトル・カテゴリ）だけ。
    // 状態は AI が入れないので、ここではなく状態の欄で専用の案内を出す
    const required: AIField[] = ['title', 'categoryCode']
    const check = d.checkFields as AIField[]
    setAICheck(new Set(check.filter((f) => filled.has(f) || required.includes(f))))
  }

  /** 出品者が項目を直したら「AI」の印と「確かめてください」を外す */
  function touched(field: AIField) {
    if (aiFilled.has(field)) setAIFilled((s) => without(s, field))
    if (aiCheck.has(field)) setAICheck((s) => without(s, field))
    if (field === 'fitHeight') setFitSource('seller')
  }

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

  // 送信に失敗したら、エラーを出して、いちばん上のエラーの項目までなめらかに動かし、そこに入力カーソルを置く。
  // 長いフォームの下で押しても、エラーが画面の外のままにならない。エラーの表示を先に画面へ反映させてから（flushSync）動かす
  function showErrors(errs: Errors) {
    flushSync(() => setErrors(errs))
    const fields = FIELD_ORDER.filter((f) => errs[f.name])
    const first = fields[0]
    const box = first ? document.getElementById(`${first.name}-error`)?.parentElement : null
    let suffix = ''
    if (first && box) {
      const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      const top = box.getBoundingClientRect().top
      if (top < 0) suffix = '（上に戻りました）'
      else if (top > window.innerHeight) suffix = '（下へ移動しました）'
      box.scrollIntoView({ block: 'center', behavior: reduce ? 'auto' : 'smooth' })
      // 写真・動画は押せるものがたくさんあるので、枠そのものに置く
      const target =
        first.name === 'photos' || first.name === 'video'
          ? box
          : (box.querySelector<HTMLElement>('input:not([type=file]):not([type=hidden]), select, textarea') ?? box)
      if (target === box) box.tabIndex = -1
      target.focus({ preventScroll: true })
    }
    // どの項目か書く。いちばん上の項目の文に、ほかの項目の名前を足す
    const msg = first ? errs[first.name].replace(/。$/, '') : '入力内容を確認してください'
    const others = fields.slice(1).map((f) => f.label)
    setFormError(`${msg}${suffix}${others.length > 0 ? `。ほかに確認してほしい項目：${others.join('、')}` : ''}`)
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
    const minNum = negotiation === 'ok' && negotiationMin.trim() !== '' ? Number(negotiationMin) : null
    if (minNum !== null && (!Number.isInteger(minNum) || minNum < 300 || minNum > 9_999_999))
      errs.priceNegotiationMin = '下限は300円以上の整数で入れてください。'
    else if (minNum !== null && priceNum !== undefined && minNum > priceNum)
      errs.priceNegotiationMin = '下限は価格以下にしてください。'
    if (uploading) errs.photos = mode === 'video' ? '動画・写真のアップロードが終わるまでお待ちください。' : '写真のアップロードが終わるまでお待ちください。'
    else if (status === 'listed' && donePhotoIds.length === 0)
      errs.photos = mode === 'video' ? '表紙の写真が必要です。写真を1枚追加してください。' : '写真を1枚以上入れてください。'
    if (mode === 'video' && !videoMediaId && !uploading) errs.video = '動画を選んでください。'

    let fitHeight: ItemInput['fitHeight']
    if (fitMin !== '' || fitMax !== '') {
      const a = Number(fitMin)
      const b = Number(fitMax)
      if (fitMin === '' || fitMax === '') errs.fitHeight = '下限と上限の両方を入れてください。'
      else if (!Number.isInteger(a) || !Number.isInteger(b) || a < 100 || b > 230)
        errs.fitHeight = '身長は100〜230cmの整数で入れてください。'
      else if (a > b) errs.fitHeight = '下限は上限以下にしてください。'
      else fitHeight = { min: a, max: b, source: fitSource }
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
      priceNegotiation: negotiation,
      priceNegotiationMin: minNum,
      fitHeight,
      mediaIds: [...donePhotoIds, ...(videoMediaId ? [videoMediaId] : keptVideoIds)],
    }
    if (colorCode) input.colorCode = colorCode
    if (materialCode) input.materialCode = materialCode
    if (aiJobId) input.aiJobId = aiJobId // AI の下書きから作ったことを記録する（新しく出品するときだけ）
    if (refJobId && !initial) input.referencePriceJobId = refJobId // 新しく出品するときだけ（編集では変えられない）
    return { input, errs }
  }

  async function submit(status: 'listed' | 'standby') {
    const { input, errs } = buildInput(status)
    setFormError(null)
    if (Object.keys(errs).length > 0) {
      showErrors(errs)
      return
    }
    setErrors(errs)
    setBusy(true)
    try {
      await onSubmit(input)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'VALIDATION_ERROR') {
        const next: Errors = {}
        for (const [field, reason] of Object.entries(err.fields)) {
          next[field === 'mediaIds' ? 'photos' : field] = fieldErrorMessage(field, reason)
        }
        showErrors(next)
      } else {
        setFormError(err instanceof Error ? err.message : '保存できませんでした。')
      }
      setBusy(false)
    }
  }

  function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    void submit(initial?.status === 'standby' && !relist ? 'standby' : 'listed')
  }

  if (mastersError) return <p className="error">{mastersError}</p>
  if (!masters) return <p className="muted">読み込み中…</p>

  const err = (name: string) =>
    errors[name] ? (
      <p className="field-error" id={`${name}-error`}>
        {errors[name]}
      </p>
    ) : null

  // AI が入れた項目の「AI」の印と、自信が低い項目の注意書き
  const badge = (field: AIField) =>
    aiFilled.has(field) ? (
      <span className="ai-tag" title="AIが入力しました">
        AI
      </span>
    ) : null
  const checkNote = (field: AIField) =>
    aiCheck.has(field) ? <p className="ai-check-note">AIの自信が低い項目です。{mode === 'video' ? '動画' : '写真'}と見比べて確認してください。</p> : null
  const fieldClass = (field: AIField, base = 'field') => (aiCheck.has(field) ? `${base} ai-check` : base)

  const aiRunning = ai.status === 'running'
  const blocked = aiDraft?.safety?.level === 'block' // AI の確認が block なら、出品ボタンを止める（サーバーも 422 で止める）
  const colorName = (code: string) => masters.colors.find((c) => c.code === code)?.nameJa ?? code

  return (
    <form className="stack" onSubmit={handleSubmit} noValidate>
      {mode === 'video' && (
        <section className="field">
          <span className="flabel">
            動画<span className="hint">3分・100MBまで。縦向き・30秒くらいがおすすめ</span>
          </span>
          {video.status === 'none' || (video.status === 'error' && !video.previewUrl) ? (
            <div className="vpick">
              <p className="vpick-t">商品を映しながら、話して撮るだけ</p>
              <ul className="vpick-list">
                <li>いつ買ったか・何回くらい着たか</li>
                <li>サイズ感（自分の身長で着たときの感じ）</li>
                <li>傷や汚れ・気になるところ</li>
              </ul>
              <button type="button" className="btn primary block" onClick={() => videoInput.current?.click()}>
                動画を撮る・選ぶ
              </button>
            </div>
          ) : (
            <div className="vprev">
              {video.previewUrl && <video src={video.previewUrl} controls playsInline muted preload="metadata" />}
              {video.status === 'processing' && <p className="hint">動画を読み込んでいます…</p>}
              {video.status === 'uploading' && (
                <span className="pprog vbar" aria-label={`アップロード中 ${Math.round(video.progress * 100)}%`}>
                  <span style={{ width: `${Math.round(video.progress * 100)}%` }} />
                </span>
              )}
              {video.status === 'done' && <p className="hint">アップロードしました（約{video.durationSec}秒）</p>}
              <button type="button" className="btn ghost sm" disabled={videoBusy || aiRunning} onClick={removeVideo}>
                別の動画にする
              </button>
            </div>
          )}
          {video.status === 'error' && (
            <p className="field-error" role="alert">
              {video.message}
            </p>
          )}
          <input
            ref={videoInput}
            type="file"
            accept="video/mp4,video/quicktime,video/webm,video/*"
            hidden
            onChange={(e) => {
              void pickVideo(e.target.files?.[0])
              e.target.value = '' // 同じ動画をもう一度選べるように
            }}
          />
          {err('video')}
        </section>
      )}

      <section className="field">
        <span className="flabel">
          写真
          <span className="hint">
            最大{MAX_PHOTOS}枚。1枚目が一覧の表紙になります{mode === 'video' ? '（動画の1コマを表紙にします）' : ''}
          </span>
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

      <SafetyNotice safety={aiDraft?.safety} />
      {enableAIDraft && (
        <AIPanel
          mode={mode}
          state={ai}
          canRun={aiReady}
          hasDraft={aiDraft != null}
          onRun={() => void runAIDraft()}
        />
      )}
      {transcript && ai.status === 'done' && (
        <details className="transcript">
          <summary>AIが聞き取った内容</summary>
          <p>{transcript}</p>
        </details>
      )}

      {/* AI の下書きができたら、まず「この服を探している人」を大きく見せる（押すと価格の欄へ。需要が見えるのがこのアプリの強み） */}
      {aiDraft != null && !aiRunning && (
        <SeekersLine variant="hero" categoryCode={categoryCode} colorCode={colorCode} gender={gender} fitMin={fitMin} fitMax={fitMax} />
      )}

      <fieldset className={`stack ai-fields${aiRunning ? ' ai-loading' : ''}`} disabled={aiRunning} aria-busy={aiRunning}>
        <div className={fieldClass('title')}>
          <label htmlFor="title">タイトル{badge('title')}</label>
          {/* 1 行の入力だと AI のタイトルが途中で切れて読めないので、文字数に合わせて高さが伸びる欄にする（改行は入れない） */}
          <textarea id="title" className="grow-1" rows={1} maxLength={50} value={title}
            onKeyDown={(e) => { if (e.key === 'Enter') e.preventDefault() }}
            onChange={(e) => { setTitle(e.target.value.replace(/\r?\n/g, '')); touched('title') }}
            aria-invalid={!!errors.title} aria-describedby={errors.title ? 'title-error' : undefined} />
          {rewriting && <p className="hint ai-rewriting" role="status">説明文を条件に合わせて書き直しています…</p>}
          {checkNote('title')}
          {err('title')}
        </div>

        <div className={fieldClass('description')}>
          <label htmlFor="description">
            商品の説明{badge('description')}<span className="hint">1000文字まで</span>
          </label>
          <textarea id="description" className="grow" rows={6} value={description}
            onChange={(e) => { setDescription(e.target.value); touched('description') }}
            aria-invalid={!!errors.description} />
          {rewriting && <p className="hint ai-rewriting" role="status">説明文を条件に合わせて書き直しています…</p>}
          {err('description')}
        </div>

        <div className={fieldClass('categoryCode')}>
          <label htmlFor="category">カテゴリ{badge('categoryCode')}</label>
          <select id="category" value={categoryCode}
            onChange={(e) => { setCategoryCode(e.target.value); touched('categoryCode') }}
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
          {checkNote('categoryCode')}
          {err('categoryCode')}
        </div>

        <fieldset className={fieldClass('colorCode')}>
          <legend>色{badge('colorCode')}</legend>
          <div className="cpick">
            {masters.colors.map((c) => (
              <button key={c.code} type="button" className="cchip" aria-pressed={colorCode === c.code}
                onClick={() => { setColorCode(colorCode === c.code ? '' : c.code); touched('colorCode') }}>
                <span className={`cdot${c.code === 'multi' ? ' multi' : ''}`} style={{ background: swatch(c.code, c.hex) }} />
                {c.nameJa}
              </button>
            ))}
          </div>
          {colorCode === 'multi' && aiFilled.has('colorCode') && aiDraft && aiDraft.containedColorCodes.length > 0 && (
            // TODO(マルチカラー): 「含まれている色」はまだ商品に保存する場所がない（DB に列を足すときに入力欄にする）
            <p className="hint">AIが読み取った含まれている色：{aiDraft.containedColorCodes.map(colorName).join('・')}</p>
          )}
          {checkNote('colorCode')}
          {err('colorCode')}
        </fieldset>

        <div className={fieldClass('materialCode')}>
          <label htmlFor="material">素材{badge('materialCode')}</label>
          <select id="material" value={materialCode}
            onChange={(e) => { setMaterialCode(e.target.value); touched('materialCode') }}>
            <option value="">指定しない</option>
            {masters.materials.map((m) => (
              <option key={m.code} value={m.code}>
                {m.nameJa}
              </option>
            ))}
          </select>
          {checkNote('materialCode')}
          {err('materialCode')}
        </div>

        <div className="row2">
          <div className={fieldClass('brand')}>
            <label htmlFor="brand">ブランド{badge('brand')}</label>
            <input id="brand" type="text" maxLength={60} value={brand}
              onChange={(e) => { setBrand(e.target.value); touched('brand') }} />
            {checkNote('brand')}
            {err('brand')}
          </div>
          <div className={fieldClass('sizeLabel')}>
            <label htmlFor="size">サイズ表記{badge('sizeLabel')}</label>
            <input id="size" type="text" maxLength={30} placeholder="M、26.5cm など" value={sizeLabel}
              onChange={(e) => { setSizeLabel(e.target.value); touched('sizeLabel') }} />
            {checkNote('sizeLabel')}
            {err('sizeLabel')}
          </div>
        </div>

        <OfficialInfoPanel
          brand={brand}
          title={title}
          categoryCode={categoryCode}
          description={description}
          onDescriptionChange={(next) => {
            setDescription(next)
            touched('description')
          }}
        />

        <fieldset className={aiDraft && condition == null ? 'field ai-check' : 'field'}>
          <legend>商品の状態</legend>
          {relist && (
            <p className="relist-recheck" role="note">
              いまの状態を選び直してください（買ったときは「{conditionLabels[relist.previousCondition]}」でした。着たぶん変わっているかもしれません）
            </p>
          )}
          <div className="rlist">
            {Object.entries(conditionLabels).map(([v, label]) => (
              <label key={v} className="ropt">
                <input type="radio" name="condition" checked={condition === Number(v)}
                  onChange={() => { setCondition(Number(v)); touched('condition') }} />
                <span>{label}</span>
              </label>
            ))}
          </div>
          {aiDraft && condition == null && (
            <p className="ai-check-note">状態は、AIではなくご自身で選んでください（傷や汚れは写真だけでは分からないため）。</p>
          )}
          {err('condition')}
        </fieldset>

        <fieldset className={fieldClass('genderTarget')}>
          <legend>どちら向けの服？{badge('genderTarget')}</legend>
          <div className="seg">
            {(Object.keys(genderTargetLabels) as GenderTarget[]).map((g) => (
              <label key={g} className="seg-opt">
                <input type="radio" name="gender" checked={gender === g}
                  onChange={() => { setGender(g); touched('genderTarget') }} />
                <span>{genderTargetLabels[g]}</span>
              </label>
            ))}
          </div>
          {checkNote('genderTarget')}
          {err('genderTarget')}
        </fieldset>

        <fieldset className={fieldClass('fitHeight')}>
          <legend>
            合う身長の目安{badge('fitHeight')}
            <span className="hint">任意。身長で探す人に届きやすくなります</span>
          </legend>
          <div className="with-unit">
            <input type="number" inputMode="numeric" placeholder="165" aria-label="下限（cm）" value={fitMin}
              onChange={(e) => { setFitMin(e.target.value); touched('fitHeight') }} aria-invalid={!!errors.fitHeight} />
            <span className="unit">〜</span>
            <input type="number" inputMode="numeric" placeholder="175" aria-label="上限（cm）" value={fitMax}
              onChange={(e) => { setFitMax(e.target.value); touched('fitHeight') }} aria-invalid={!!errors.fitHeight} />
            <span className="unit">cm</span>
          </div>
          {aiFilled.has('fitHeight') && <p className="hint">服の種類・サイズ・丈からAIが大まかに推定しました。</p>}
          {checkNote('fitHeight')}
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

        {!initial && <ReferencePricePanel brand={brand} title={title} categoryCode={categoryCode} onJobChange={setRefJobId} />}

        <SeekersLine categoryCode={categoryCode} colorCode={colorCode} gender={gender} fitMin={fitMin} fitMax={fitMax} onBudget={setBudgetHint} />

        <div className={fieldClass('price')}>
          <label htmlFor="price">
            価格{badge('price')}<span className="hint">300〜9,999,999円・送料込み</span>
          </label>
          <div className="with-unit">
            <span className="unit">¥</span>
            <input id="price" type="number" inputMode="numeric" min={300} placeholder={budgetHint != null ? `目安 ${budgetHint.toLocaleString('ja-JP')}` : '価格を入力'} value={price}
              onChange={(e) => { setPrice(e.target.value); touched('price') }} aria-invalid={!!errors.price} />
          </div>
          {aiFilled.has('price') && <p className="hint">AIによる中古相場の大まかな目安です。</p>}
          {err('price')}
          {initial?.status === 'listed' && initial.priceDropAudienceLabel && (
            <p className={`pi-drop-note${initial.price != null && Number(price) < initial.price && price.trim() !== '' ? ' on' : ''}`}>
              値下げすると、いいね・保存した{initial.priceDropAudienceLabel === '少数' ? '少数の人' : ` ${initial.priceDropAudienceLabel}`}
              にお知らせが届きます
            </p>
          )}
        </div>

        <PriceInsightPanel categoryCode={categoryCode} colorCode={colorCode} gender={gender} fitMin={fitMin} fitMax={fitMax}
          price={price} aiPrice={aiPrice}
          onPick={(p) => { setPrice(String(p)); touched('price') }} />

        <fieldset className="field">
          <legend>
            値下げ交渉<span className="hint">受け付けない場合、DM で値下げを頼まれたら AI がていねいにお断りします</span>
          </legend>
          <div className="seg">
            <label className="seg-opt">
              <input type="radio" name="negotiation" checked={negotiation === 'ok'} onChange={() => setNegotiation('ok')} />
              <span>受け付ける</span>
            </label>
            <label className="seg-opt">
              <input type="radio" name="negotiation" checked={negotiation === 'none'} onChange={() => setNegotiation('none')} />
              <span>受け付けない</span>
            </label>
          </div>
          {negotiation === 'ok' && (
            <label htmlFor="negotiation-min" className="hint">
              値下げの下限（〇円まで）・空欄なら下限なし
            </label>
          )}
          {negotiation === 'ok' && (
            <div className="with-unit">
              <span className="unit">¥</span>
              <input id="negotiation-min" type="number" inputMode="numeric" min={300} placeholder="例：2800"
                value={negotiationMin} onChange={(e) => setNegotiationMin(e.target.value)}
                aria-invalid={!!errors.priceNegotiationMin} />
            </div>
          )}
          {negotiation === 'ok' && <p className="hint">下限はあなたにだけ表示されます。下限より低い希望は AI がお断りします。</p>}
          {err('priceNegotiationMin')}
        </fieldset>
      </fieldset>

      {formError && (
        <p className="error" role="alert">
          {formError}
        </p>
      )}

      <div className="cta-bar col">
        <button type="submit" className="btn primary block" disabled={busy || aiRunning || blocked}>
          {busy ? '保存中…' : submitLabel}
        </button>
        {blocked && <p className="hint center-text">AIの確認で出品できない写真と判断されました。写真を差しかえてください。</p>}
      </div>
    </form>
  )
}

/** AI の下書きのボタン・「AIが解析中」・結果の注意書き・失敗とやり直し */
function AIPanel({
  mode,
  state,
  canRun,
  hasDraft,
  onRun,
}: {
  mode: 'photo' | 'video'
  state: AIState
  canRun: boolean
  hasDraft: boolean
  onRun: () => void
}) {
  if (state.status === 'running') return <AIAnalyzing mode={mode} />

  let body: ReactNode
  if (state.status === 'error') {
    body = (
      <div className="ai-banner warn" role="alert">
        <div>
          <b>{state.message}</b>
          <span>下の項目は手で入力して出品することもできます。</span>
        </div>
      </div>
    )
  } else if (state.status === 'done') {
    body = (
      <div className="ai-banner" role="status">
        <span className="ai-tag">AI</span>
        <div>
          <b>AIの下書きです。内容を確認してから出品してください</b>
          <span>「AI」の印がある項目をAIが入力しました。黄色の項目はAIの自信が低いので、特に確認してください。</span>
        </div>
      </div>
    )
  } else {
    body = (
      <div className="ai-banner">
        <span className="ai-tag">AI</span>
        <div>
          <b>{mode === 'video' ? '動画の映像と話した内容からAIが下書きします' : '写真からAIが下書きします'}</b>
          <span>タイトル・説明・カテゴリ・色・素材・状態・サイズ・合う身長の目安・価格の目安</span>
        </div>
      </div>
    )
  }

  return (
    <section className="stack-s">
      {body}
      <button type="button" className="btn secondary block" onClick={onRun} disabled={!canRun}>
        {state.status === 'error' ? 'もう一度ためす' : hasDraft ? 'AIにもう一度下書きしてもらう' : 'AIに下書きしてもらう'}
      </button>
      {!canRun && (
        <p className="hint center-text">{mode === 'video' ? '動画のアップロードが終わると押せます' : '写真のアップロードが終わると押せます'}</p>
      )}
    </section>
  )
}

/**
 * 「AIが解析中」：手順を順に進めて見せる（実際の進み具合ではなく目安）。
 * 写真はふつう数秒〜十数秒、動画は数十秒かかることがあるので、動画のときはゆっくり進める。
 */
function AIAnalyzing({ mode }: { mode: 'photo' | 'video' }) {
  const steps = AI_STEPS[mode]
  const [step, setStep] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setStep((s) => Math.min(s + 1, steps.length - 1)), mode === 'video' ? 6000 : 1800)
    return () => clearInterval(t)
  }, [mode, steps.length])
  return (
    <section className="ai-analyzing" role="status" aria-live="polite">
      <div className="ai-orb" aria-hidden="true">
        AI
      </div>
      <p className="ai-analyzing-t">AIが解析中…</p>
      <p className="hint">
        {mode === 'video' ? '動画の映像と音声から出品情報を下書きしています（1分ほどかかることがあります）' : '写真から出品情報を下書きしています'}
      </p>
      <ol className="ai-steps">
        {steps.map((s, i) => (
          <li key={s} className={i < step ? 'done' : i === step ? 'doing' : ''}>
            {s}
          </li>
        ))}
      </ol>
    </section>
  )
}

function without<T>(s: Set<T>, v: T): Set<T> {
  const next = new Set(s)
  next.delete(v)
  return next
}

// 配送方法のはじめの値：アウター（ジャケット・コート・ダウン・マウンテンパーカー）とブーツは大きめ、それ以外は小さめ
const LARGE_PARCEL = new Set(['jacket', 'coat', 'down_jacket', 'mountain_parka', 'boots'])
function autoShipping(categoryCode: string): ShippingMethod {
  return LARGE_PARCEL.has(categoryCode) ? 'anonymous_large' : 'anonymous_small'
}
