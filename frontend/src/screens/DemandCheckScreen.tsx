// 撮るだけ需要チェック（/check）：持っている服の写真を選ぶだけで、「その服を探している人」が何人いるかを見せる。出品はまだしない。
//   写真 → アップロード（出品フォームと同じ pending のアップロード）→ AI の下書き（POST /ai/listing-drafts/photos）
//   → 読み取った条件（カテゴリ・色・対象・身長）で GET /demand/price-insight（人数・予算の中心・見通し・似た出品）。
// 条件は札（チップ）で直せて、直すと数え直す。3 人未満は「少数」「まだいません」（出品フォームの SeekersLine と同じ。この画面でも正確な少人数は出さない）。
// 「この内容で出品する」は、送り済みの写真と AI の下書きをそのまま出品フォーム（/sell/photo）に渡す（もう一度送らない・AI を呼び直さない）。
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { CountUp, HERO_COUNT_MS } from '../components/CountUp'
import { CondText } from '../components/CondText'
import { FlameIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'
import { useAuth } from '../auth/AuthContext'
import { api, ApiError } from '../lib/api'
import { profileHint, requestPhotoDraft } from '../lib/aiDraft'
import {
  conditionFromDraftWithProfile,
  conditionLabel,
  draftIsStale,
  fromProfileAfter,
  HEIGHT_CENTERS,
  headlineOf,
  insightQuery,
  isProfileGender,
  nearbyConditions,
  nearbyLabel,
  insightSentence,
  prefillOf,
  trendWords,
  type CheckCondition,
  type FromProfile,
} from '../lib/demandCheck'
import { genderTargetLabels, swatch, yen } from '../lib/labels'
import { useMasters, type Masters } from '../lib/masters'
import { completeUpload, downscalePhoto, putFile, requestPhotoUploads } from '../lib/upload'
import { fetchWatch, removeWatch, saveWatch, type Watch } from '../lib/watch'
import { showToast } from '../lib/toast'
import SafetyNotice from '../components/SafetyNotice'
import type { AIDraft, GenderTarget, Me, PriceInsight, RankingsResponse } from '../lib/types'
import { useLoad } from '../lib/useLoad'

type Phase =
  | { s: 'idle' }
  | { s: 'working'; previewUrl: string; step: 'upload' | 'ai' }
  | { s: 'error'; message: string }
  // draft は、見張りの通知から開いたときは null（写真と条件だけ。出品フォームで AI がもう一度下書きを作る）
  | { s: 'result'; previewUrl: string; mediaId: string; jobId: string; draft: AIDraft | null }

const DEBOUNCE_MS = 400
const GENDERS: GenderTarget[] = ['mens', 'womens', 'unisex']

export function DemandCheckScreen() {
  const navigate = useNavigate()
  const { masters } = useMasters()
  const { state: auth } = useAuth()
  const me = auth.status === 'ready' || auth.status === 'needsOnboarding' ? auth.me : null
  const [phase, setPhase] = useState<Phase>({ s: 'idle' })
  const [cond, setCond] = useState<CheckCondition>({ category: '', color: '', gender: 'unisex', height: null })
  // AI が決めきれず、プロフィールの身長・性別で補った項目（画面に「プロフィールから」と出す。直したら外す）
  const [fromProfile, setFromProfile] = useState<FromProfile>({ gender: false, height: false })
  // AI の読み取りでは 0・少数なので、プロフィールの対象の結果を先に見せたとき：もとの AI の読み取り（「戻す」ボタン用）
  const [aiCond, setAiCond] = useState<CheckCondition | null>(null)
  const [autoSwitched, setAutoSwitched] = useState(false) // 写真 1 枚につき、自動で切り替えるのは 1 回だけ
  const fileInput = useRef<HTMLInputElement>(null)
  // 「この服を見張る」：保存した見張りの id（なければ null）。条件を直したら null に戻す（もう一度押すと条件を更新して保存し直す）
  const { id: watchRouteId } = useParams()
  const [watchedId, setWatchedId] = useState<string | null>(null)
  const [watchBusy, setWatchBusy] = useState(false)
  // 見張りカードと同じ「増減」の言葉にそろえるための、保存してある見張りの様子（サーバーの trend / justStarted。条件を直したら捨てる）
  const [watchTrend, setWatchTrend] = useState<Pick<Watch, 'trend' | 'justStarted'> | null>(null)
  // 見せている写真のプレビュー URL。出品フォームに渡したあとは、フォームが片付ける
  const preview = useRef<string | null>(null)
  const handedOver = useRef(false)
  useEffect(
    () => () => {
      if (preview.current && !handedOver.current) URL.revokeObjectURL(preview.current)
    },
    [],
  )


  // 見張りの通知（/check/watch/:id）から開いたとき：保存した写真と条件で結果を出す（AI は呼ばない）
  useEffect(() => {
    if (!watchRouteId) return
    let alive = true
    fetchWatch(watchRouteId).then(
      (w) => {
        if (!alive) return
        if (!w.mediaId || !w.photoUrl) {
          setPhase({ s: 'error', message: 'この見張りの写真が見つかりません。もう一度、服を撮ってチェックしてください。' })
          return
        }
        setCond({ category: w.category.code, color: w.color?.code ?? '', gender: w.genderTarget, height: w.heightCenter })
        setWatchedId(w.id)
        setWatchTrend({ trend: w.trend, justStarted: w.justStarted })
        setPhase({ s: 'result', previewUrl: w.photoUrl, mediaId: w.mediaId, jobId: '', draft: null })
      },
      () => alive && setPhase({ s: 'error', message: 'この見張りは見つかりませんでした。' }),
    )
    return () => {
      alive = false
    }
  }, [watchRouteId])

  function changeCond(c: CheckCondition) {
    setFromProfile((p) => fromProfileAfter(p, cond, c, me))
    setCond(c)
    setWatchedId(null)
    setWatchTrend(null)
    setAiCond(null)
  }

  /** AI の読み取りが 0・少数で、プロフィールの対象なら 3 人以上いるとき：そちらを先に見せ、AI の読み取りは「戻す」で選べるようにする */
  function switchToProfile(c: CheckCondition) {
    setAutoSwitched(true)
    const from = cond
    setFromProfile((p) => fromProfileAfter(p, from, c, me))
    setCond(c)
    setAiCond(from)
  }

  function backToAi() {
    if (!aiCond) return
    setFromProfile({ gender: false, height: false })
    setCond(aiCond)
    setAiCond(null)
  }

  async function toggleWatch() {
    if (phase.s !== 'result') return
    setWatchBusy(true)
    try {
      if (watchedId) {
        await removeWatch(watchedId)
        setWatchedId(null)
        setWatchTrend(null)
        showToast('見張りをやめました')
      } else {
        const w = await saveWatch({ mediaId: phase.mediaId, cond, title: phase.draft?.title })
        setWatchedId(w.id)
        setWatchTrend({ trend: w.trend, justStarted: w.justStarted })
        showToast('見張りを始めました。探している人が増えたら知らせます')
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'うまくいきませんでした。')
    } finally {
      setWatchBusy(false)
    }
  }
  function reset() {
    if (preview.current) URL.revokeObjectURL(preview.current)
    preview.current = null
    setPhase({ s: 'idle' })
    setWatchedId(null)
    setFromProfile({ gender: false, height: false })
    setAiCond(null)
    setAutoSwitched(false)
    if (watchRouteId) navigate('/check', { replace: true })
  }

  async function pick(file: File | undefined) {
    if (!file) return
    if (preview.current) URL.revokeObjectURL(preview.current)
    const previewUrl = URL.createObjectURL(file)
    preview.current = previewUrl
    setAutoSwitched(false)
    setAiCond(null)
    setPhase({ s: 'working', previewUrl, step: 'upload' })
    try {
      const blob = await downscalePhoto(file)
      const [target] = await requestPhotoUploads([blob])
      await putFile(target, blob, () => {})
      await completeUpload(target.mediaId)
      setPhase({ s: 'working', previewUrl, step: 'ai' })
      const res = await requestPhotoDraft([target.mediaId], profileHint(me)) // 出品フォームの直接の下書きと同じ「ゆるいヒント」（確かな AI の読み取りは優先される）
      const filled = conditionFromDraftWithProfile(res.draft, me)
      setCond(filled.cond)
      setFromProfile(filled.fromProfile)
      setPhase({ s: 'result', previewUrl, mediaId: target.mediaId, jobId: res.jobId, draft: res.draft })
    } catch (err) {
      const message =
        err instanceof ApiError && err.status === 429
          ? err.message
          : err instanceof ApiError && err.status === 502
            ? 'AIが写真を読み取れませんでした。もう一度試してください。'
            : err instanceof ApiError && err.code === 'VALIDATION_ERROR'
              ? 'この写真は使えません（JPEG・PNG・WebP で 10MB まで）。'
              : err instanceof Error
                ? err.message
                : '写真を読み取れませんでした。'
      setPhase({ s: 'error', message })
    }
  }

  return (
    <main className="screen tabbed dc-screen">
      <PageHeader title="撮るだけ需要チェック" back />
      <input
        ref={fileInput}
        type="file"
        accept="image/jpeg,image/png,image/webp,image/*"
        hidden
        onChange={(e) => {
          void pick(e.target.files?.[0])
          e.target.value = '' // 同じ写真をもう一度選べるように
        }}
      />
      {phase.s === 'idle' && watchRouteId && <p className="muted dc-loading">読み込み中…</p>}
      {phase.s === 'idle' && !watchRouteId && (
        <>
          <Intro onPick={() => fileInput.current?.click()} />
          <HowItWorks />
        </>
      )}
      {phase.s === 'working' && <Working previewUrl={phase.previewUrl} step={phase.step} />}
      {phase.s === 'error' && (
        <section className="dc-intro">
          <p className="error" role="alert">
            {phase.message}
          </p>
          <button type="button" className="btn primary block" onClick={() => fileInput.current?.click()}>
            写真を選び直す
          </button>
        </section>
      )}
      {phase.s === 'result' && masters && (
        <Result
          phase={phase}
          masters={masters}
          cond={cond}
          onCond={changeCond}
          me={me}
          fromProfile={fromProfile}
          aiCond={aiCond}
          onBackToAi={backToAi}
          autoSwitchable={!autoSwitched && phase.draft != null}
          onAutoSwitch={switchToProfile}
          watched={watchedId != null}
          watchTrend={watchedId != null ? watchTrend : null}
          watchBusy={watchBusy}
          onWatch={() => void toggleWatch()}
          onSell={() => {
            handedOver.current = true
            navigate('/sell/photo', {
              state: {
                demandCheck: {
                  ...prefillOf(cond),
                  photo: { mediaId: phase.mediaId, previewUrl: phase.previewUrl },
                  ...(phase.draft
                    ? {
                        draft: {
                          draft: phase.draft,
                          jobId: phase.jobId,
                          // 画面で直した対象・身長が AI の読み取りと違うときは、その条件で文章を書き直してもらう
                          ...(draftIsStale(phase.draft, cond)
                            ? { rewriteWith: { genderTarget: cond.gender, fitHeightMin: cond.height != null ? cond.height - 5 : undefined, fitHeightMax: cond.height != null ? cond.height + 5 : undefined } }
                            : {}),
                        },
                      }
                    : {}),
                },
              },
            })
          }}
          onAgain={reset}
        />
      )}
    </main>
  )
}

function Intro({ onPick }: { onPick: () => void }) {
  return (
    <section className="dc-intro">
      <p className="dc-intro-ic" aria-hidden="true">
        <FlameIcon size={30} />
      </p>
      <h2 className="dc-intro-t">服を撮るだけ。その服を探している人がわかります</h2>
      <p className="dc-intro-s">出品はまだしません。写真からAIがカテゴリ・色・対象・身長を読み取って、探している人の数を出します。</p>
      <button type="button" className="btn primary block" onClick={onPick}>
        写真を撮る・選ぶ
      </button>
      <p className="hint">写真は、出品するまで他の人には見えません。</p>
      <p className="dc-tagline">「いくらで売れるか」より先に、「誰が探しているか」。</p>
    </section>
  )
}

const HOW_STEPS = [
  { t: '撮る', s: '持っている服を1枚' },
  { t: 'AIが読み取る', s: '種類・色・身長・対象' },
  { t: '人数がわかる', s: '探している人と予算' },
]

/**
 * 写真を選ぶ前に見せる「こんなふうにわかります」（2026-11-15。画面の下半分が空いていて、押す前に何が出るか想像しにくかった）。
 * 3 つの手順と、結果の見本 1 枚。見本の数字は、いま 1 位の条件の本物の人数・予算（ホット・ホームと同じ数字）。
 * 3 人未満・読めなかったときは見本を出さない（手順だけ）。
 */
function HowItWorks() {
  const state = useLoad(() => api<RankingsResponse>('GET', '/demand/rankings?limit=1&growthBase=7d'))
  const top = state.status === 'ok' ? state.data.items[0] : undefined
  return (
    <section className="dc-how" aria-label="こんなふうにわかります">
      <h2 className="dc-h">こんなふうにわかります</h2>
      <ol className="dc-steps">
        {HOW_STEPS.map((st, i) => (
          <li key={st.t} className="dc-step">
            <span className="dc-step-n" aria-hidden="true">{i + 1}</span>
            <b className="dc-step-t">{st.t}</b>
            <span className="dc-step-s">{st.s}</span>
          </li>
        ))}
      </ol>
      {top && top.peopleCount != null && (
        <div className="dc-sample">
          <span className="dc-sample-tag">結果の例</span>
          <p className="dc-eyebrow">
            <FlameIcon size={14} />
            この服を探している人
          </p>
          <p className="dc-big">
            <span className="dc-n dc-n-s">{top.peopleCount}</span>
            <span className="dc-unit">人</span>
          </p>
          <p className="dc-sample-cond">
            <CondText text={top.label} />
          </p>
          {top.budgetCenter != null && (
            <p className="dc-sample-budget">
              予算の中心 <b>{yen(top.budgetCenter)}</b>
            </p>
          )}
        </div>
      )}
    </section>
  )
}

function Working({ previewUrl, step }: { previewUrl: string; step: 'upload' | 'ai' }) {
  // 手順は 1.2 秒ごとに次へ進めて、3 つが順番に点く。最後の「探している人を数える」は、結果が出るまで「進行中」のまま
  const [tick, setTick] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setTick((n) => Math.min(n + 1, 2)), 1200)
    return () => clearInterval(t)
  }, [])
  // 実際の進み（upload → ai）より遅れて見えないよう、時間の進みと実際の進みの大きいほうを使う
  const cur = Math.max(tick, step === 'ai' ? 1 : 0)
  const steps = ['写真を送る', '色・形・カテゴリ・合う身長を読み取り', '探している人を数える']
  return (
    <section className="dc-working" role="status" aria-live="polite">
      <img className="dc-working-img" src={previewUrl} alt="選んだ写真" />
      <div className="ai-analyzing">
        <div className="ai-orb" aria-hidden="true">
          AI
        </div>
        <p className="ai-analyzing-t">{step === 'upload' ? '写真を送っています…' : 'AIが服を読み取っています…'}</p>
        <ol className="ai-steps">
          {steps.map((s, i) => (
            <li key={s} className={i < cur ? 'done' : i === cur ? 'doing' : ''}>
              {s}
            </li>
          ))}
        </ol>
        {/* 終わりの見えない細い進行バー（光が流れる。視差効果を減らす設定では止まって見える） */}
        <span className="ai-bar" aria-hidden="true" />
      </div>
    </section>
  )
}

type ResultProps = {
  phase: Extract<Phase, { s: 'result' }>
  masters: Masters
  cond: CheckCondition
  onCond: (c: CheckCondition) => void
  me: Pick<Me, 'gender' | 'heightCm'> | null
  fromProfile: FromProfile
  aiCond: CheckCondition | null
  onBackToAi: () => void
  autoSwitchable: boolean
  onAutoSwitch: (c: CheckCondition) => void
  watched: boolean
  /** 見張り中のとき、その見張りの増減（見張りカードと同じ言葉にする）。null なら画面のその場の数え方 */
  watchTrend: Pick<Watch, 'trend' | 'justStarted'> | null
  watchBusy: boolean
  onWatch: () => void
  onSell: () => void
  onAgain: () => void
}

function Result({ phase, masters, cond, onCond, me, fromProfile, aiCond, onBackToAi, autoSwitchable, onAutoSwitch, watched, watchTrend, watchBusy, onWatch, onSell, onAgain }: ResultProps) {
  const { draft } = phase
  // 条件を直すたびに少し待って（0.4 秒）数え直す。前の答えは次の答えが来るまで薄くして残す
  const key = insightQuery(cond)
  const [res, setRes] = useState<{ key: string; data: PriceInsight | null } | null>(null)
  useEffect(() => {
    if (!key) return
    let alive = true
    const t = window.setTimeout(() => {
      api<PriceInsight>('GET', `/demand/price-insight?${key}`).then(
        (r) => alive && setRes({ key, data: r }),
        () => alive && setRes({ key, data: null }), // 数えられなくても出品はできる
      )
    }, DEBOUNCE_MS)
    return () => {
      alive = false
      window.clearTimeout(t)
    }
  }, [key])

  // 人数が 0・少数のときだけ、身長・対象を変えた近い条件を数えて、いちばん近くて 3 人以上になるものを 1 つすすめる（追加の問い合わせは多くても 4 回）
  const lowNow = res?.key === key && res.data != null && headlineOf(res.data).kind !== 'count'
  const [near, setNear] = useState<{ key: string; cond: CheckCondition; n: number } | null>(null)
  useEffect(() => {
    if (!key || !lowNow) return
    let alive = true
    Promise.all(
      nearbyConditions(cond, me).map((c) =>
        api<PriceInsight>('GET', '/demand/price-insight?' + insightQuery(c)).then(
          (r) => {
            const h = headlineOf(r)
            return h.kind === 'count' ? { cond: c, n: h.n } : null // 3 人未満は人数にしない
          },
          () => null,
        ),
      ),
    ).then((found) => {
      if (!alive) return
      const best = found.find((x) => x != null) ?? null // 近い順に並べてあるので、最初に 3 人以上になったものをすすめる
      setNear(best && { key, ...best })
    })
    return () => {
      alive = false
    }
    // cond は key（= 条件の文字列）から決まる
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, lowNow])
  const suggestion = lowNow && near?.key === key ? near : null
  // すすめる条件が、プロフィールの対象なら 3 人以上いる：AI の読み取りより先に、そちらを結果にする（3 人未満の数は使わない）
  useEffect(() => {
    if (autoSwitchable && suggestion && isProfileGender(suggestion.cond, me) && !isProfileGender(cond, me)) onAutoSwitch(suggestion.cond)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [suggestion, autoSwitchable])

  const colorMaster = masters.colors.find((c) => c.code === cond.color)
  const names = useMemo(() => {
    const cat = masters.categories.flatMap((p) => p.children ?? []).find((c) => c.code === cond.category)
    return { category: cat?.nameJa, color: colorMaster?.nameJa }
  }, [masters, cond.category, colorMaster])

  const fresh = res?.key === key
  const data = res?.data ?? null
  const failed = fresh && res?.data == null
  const head = data ? headlineOf(data) : null
  // 見張り中の服は、見張りカードと同じきまり（始めて 1 日たつまでは「見張り始めたばかり」・増減は見張りの trend）で言う
  const justStarted = watchTrend?.justStarted === true
  const trend = watchTrend ? (watchTrend.trend ?? undefined) : data?.outlook.available ? data.outlook.trend : undefined
  // 少数・0 人のときは、人数のわかる数字（予算・見通し）は出さない（サーバーも出さない）
  const budget = head?.kind === 'count' ? data!.budget.center : null
  const rivalPrice = data?.rivals.priceMedian ?? null
  // 価格の目安は 1 つだけ出す。似た出品の中央値があればそれ、なければ上の「予算の中心」に任せて出さない。
  // 市場のデータが何もないときだけ、AI が写真から推定した値を「推定」と断って出す
  const marketPrice = rivalPrice ?? (budget == null ? draft?.suggestedPrice ?? null : null)
  // 「似た出品の／中央値」の 2 行にきれいに折り返す（言葉の途中で切らない）
  const marketLabel = rivalPrice != null ? <><span className="cond-seg">似た出品の</span><span className="cond-seg">中央値</span></> : 'AIが写真から推定（相場データなし）'
  const showFacts = head != null && (trend != null || justStarted || (marketPrice != null && marketPrice > 0) || (data?.rivals.count ?? 0) > 0)

  return (
    <>
      <section className={`dc-hero${fresh ? '' : ' busy'}`} aria-live="polite" aria-busy={!fresh}>
        <div className="dc-hero-top">
          <img className="dc-photo" src={phase.previewUrl} alt="チェックした服" />
          <div className="dc-hero-main">
            <p className="dc-eyebrow">
              <FlameIcon size={15} />
              この服を探している人
            </p>
            {!key ? (
              <p className="dc-big few">カテゴリを選ぶと数えます</p>
            ) : failed ? (
              <p className="dc-big few">数えられませんでした</p>
            ) : head?.kind === 'count' ? (
              <p className="dc-big">
                <span className="dc-n">
                  <CountUp value={`${head.n}`} ms={HERO_COUNT_MS} />
                </span>
                <span className="dc-unit">人</span>
              </p>
            ) : head?.kind === 'few' ? (
              <p className="dc-big few">少数</p>
            ) : head?.kind === 'none' ? (
              <p className="dc-big few">まだいません</p>
            ) : (
              <p className="dc-big few" aria-hidden="true">
                …
              </p>
            )}
          </div>
        </div>
        <p className="dc-cond"><CondText text={conditionLabel(cond, names)} /></p>
        <SafetyNotice safety={draft?.safety} compact />
        {(fromProfile.height || fromProfile.gender) && (
          <p className="dc-from">
            {[fromProfile.height && '身長', fromProfile.gender && '対象'].filter(Boolean).join('・')}はプロフィールから入れています
          </p>
        )}
        {budget != null && (
          <p className="dc-budget">
            予算の中心 <b className="hot-n">{yen(budget)}</b>
          </p>
        )}
        {head && (
          <p className="dc-insight">
            {insightSentence(head, trend).map((line) => (
              <span key={line}>{line}</span>
            ))}
          </p>
        )}
        {aiCond && (
          <button type="button" className="dc-near ai" onClick={onBackToAi}>
            <span>AIの読み取り（<CondText text={conditionLabel(aiCond, names)} />）</span>
            <span className="dc-near-go" aria-hidden="true">この条件で見る ›</span>
          </button>
        )}
        {suggestion && (
          <button type="button" className="dc-near" onClick={() => onCond(suggestion.cond)}>
            <span>{nearbyLabel(suggestion.cond)}</span>
            <b>{suggestion.n}人</b>
            <span>が探しています</span>
            <span className="dc-near-go" aria-hidden="true">この条件で見る ›</span>
          </button>
        )}
      </section>

      <section className={`dc-watch${watched ? ' on' : ''}`} aria-label="見張り">
        <button type="button" className="btn secondary block" aria-pressed={watched} disabled={watchBusy || !cond.category} onClick={onWatch}>
          {watched ? '見張り中 ✓' : 'この服を見張る'}
        </button>
        <p className="hint">
          {watched
            ? 'マイページの「見張っている服」で見られます。やめるときは、もう一度押します。'
            : '探している人が増えたら知らせます（1日1件まで）'}
        </p>
      </section>

      {showFacts && (
        <section className="dc-facts" aria-label="まわりの様子">
          {justStarted && (
            <div className="dc-fact">
              <span className="dc-fact-k">売りどき</span>
              <b className="dc-fact-v flat">見張り始めたばかり</b>
              <span className="dc-fact-s">増減は、あすからお知らせします</span>
            </div>
          )}
          {trend && (
            <div className="dc-fact">
              <span className="dc-fact-k">売りどき</span>
              <b className={`dc-fact-v ${trend}`}>
                {trendWords[trend].mark} {trend === 'up' ? '増加中' : trend === 'flat' ? '横ばい' : '落ち着き'}
              </b>
              <span className="dc-fact-s">{trend === 'up' ? 'いま出すのが◎' : trendWords[trend].text}</span>
            </div>
          )}
          {marketPrice != null && marketPrice > 0 && (
            <div className="dc-fact">
              <span className="dc-fact-k">相場の目安</span>
              <b className="dc-fact-v">{yen(marketPrice)}</b>
              <span className="dc-fact-s">{marketLabel}</span>
            </div>
          )}
          {data && data.rivals.count > 0 && (
            <div className="dc-fact">
              <span className="dc-fact-k">似た出品</span>
              <b className="dc-fact-v">{data.rivals.count}件</b>
              <span className="dc-fact-s">いま出品中</span>
            </div>
          )}
        </section>
      )}

      <section className="dc-edit" aria-label="AIが読み取った内容">
        <h2 className="dc-h">
          <span className="ai-tag">AI</span>が読み取った内容<span className="hint">ちがうところは直せます</span>
        </h2>
        <div className="dc-chips">
          <label className="dc-chip">
            <span className="dc-chip-k">カテゴリ</span>
            <select value={cond.category} onChange={(e) => onCond({ ...cond, category: e.target.value })}>
              <option value="">選んでください</option>
              {masters.categories.map((p) => (
                <optgroup key={p.code} label={p.nameJa}>
                  {p.children?.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.nameJa}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
          </label>
          <label className="dc-chip">
            <span className="dc-chip-k">色</span>
            <select value={cond.color} onChange={(e) => onCond({ ...cond, color: e.target.value })}>
              <option value="">指定なし</option>
              {masters.colors.map((c) => (
                <option key={c.code} value={c.code}>
                  {c.nameJa}
                </option>
              ))}
            </select>
            {colorMaster && <span className="dc-dot" style={{ background: swatch(colorMaster.code, colorMaster.hex) }} aria-hidden="true" />}
          </label>
          <label className="dc-chip">
            <span className="dc-chip-k">合う身長{fromProfile.height && <em className="dc-from-tag">プロフィールから</em>}</span>
            <select
              value={cond.height ?? ''}
              onChange={(e) => onCond({ ...cond, height: e.target.value === '' ? null : Number(e.target.value) })}
            >
              <option value="">指定なし</option>
              {HEIGHT_CENTERS.map((h) => (
                <option key={h} value={h}>
                  {h}cm前後
                </option>
              ))}
            </select>
          </label>
          <div className="dc-chip seg" role="group" aria-label="どちら向けか">
            <span className="dc-chip-k">対象{fromProfile.gender && <em className="dc-from-tag">プロフィールから</em>}</span>
            <span className="dc-seg">
              {GENDERS.map((g) => (
                <button key={g} type="button" aria-pressed={cond.gender === g} onClick={() => onCond({ ...cond, gender: g })}>
                  {genderTargetLabels[g]}
                </button>
              ))}
            </span>
          </div>
          {draft?.brand && (
            <span className={`dc-chip ro${draft.confidence?.brand === 'high' ? '' : ' warn'}`}>
              <span className="dc-chip-k">ブランド{draft.confidence?.brand !== 'high' && <em className="dc-from-tag">要確認</em>}</span>
              <span className="dc-chip-v">{draft.brand}</span>
            </span>
          )}
          {draft?.sizeLabel && (
            <span className={`dc-chip ro${draft.confidence?.sizeLabel === 'high' ? '' : ' warn'}`}>
              <span className="dc-chip-k">サイズ{draft.confidence?.sizeLabel !== 'high' && <em className="dc-from-tag">要確認</em>}</span>
              <span className="dc-chip-v">{draft.sizeLabel}</span>
            </span>
          )}
        </div>
      </section>

      <p className="dc-note">
        この人数は、過去30日にこの条件を探している人の数です（名前は出ません）。3人未満は「少数」と表示します。
      </p>

      <div className="dc-cta">
        <button type="button" className="btn primary block" onClick={onSell}>
          この内容で出品する
        </button>
        <button type="button" className="btn ghost block" onClick={onAgain}>
          別の服をチェック
        </button>
      </div>
    </>
  )
}
