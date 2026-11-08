// 撮るだけ需要チェック（/check）：持っている服の写真を選ぶだけで、「その服を探している人」が何人いるかを見せる。出品はまだしない。
//   写真 → アップロード（出品フォームと同じ pending のアップロード）→ AI の下書き（POST /ai/listing-drafts/photos）
//   → 読み取った条件（カテゴリ・色・対象・身長）で GET /demand/price-insight（人数・予算の中心・見通し・似た出品）。
// 条件は札（チップ）で直せて、直すと数え直す。3 人未満は「少数」「まだいません」（出品フォームの SeekersLine と同じ。この画面でも正確な少人数は出さない）。
// 「この内容で出品する」は、送り済みの写真と AI の下書きをそのまま出品フォーム（/sell/photo）に渡す（もう一度送らない・AI を呼び直さない）。
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { FlameIcon } from '../components/Icons'
import { PageHeader } from '../components/PageHeader'
import { api, ApiError } from '../lib/api'
import { requestPhotoDraft } from '../lib/aiDraft'
import {
  conditionFromDraft,
  conditionLabel,
  HEIGHT_CENTERS,
  headlineOf,
  insightQuery,
  insightSentence,
  prefillOf,
  trendWords,
  type CheckCondition,
} from '../lib/demandCheck'
import { genderTargetLabels, swatch, yen } from '../lib/labels'
import { useMasters, type Masters } from '../lib/masters'
import { completeUpload, downscalePhoto, putFile, requestPhotoUploads } from '../lib/upload'
import type { AIDraft, GenderTarget, PriceInsight } from '../lib/types'

type Phase =
  | { s: 'idle' }
  | { s: 'working'; previewUrl: string; step: 'upload' | 'ai' }
  | { s: 'error'; message: string }
  | { s: 'result'; previewUrl: string; mediaId: string; jobId: string; draft: AIDraft }

const DEBOUNCE_MS = 400
const GENDERS: GenderTarget[] = ['mens', 'womens', 'unisex']

export function DemandCheckScreen() {
  const navigate = useNavigate()
  const { masters } = useMasters()
  const [phase, setPhase] = useState<Phase>({ s: 'idle' })
  const [cond, setCond] = useState<CheckCondition>({ category: '', color: '', gender: 'unisex', height: null })
  const fileInput = useRef<HTMLInputElement>(null)
  // 見せている写真のプレビュー URL。出品フォームに渡したあとは、フォームが片付ける
  const preview = useRef<string | null>(null)
  const handedOver = useRef(false)
  useEffect(
    () => () => {
      if (preview.current && !handedOver.current) URL.revokeObjectURL(preview.current)
    },
    [],
  )

  function reset() {
    if (preview.current) URL.revokeObjectURL(preview.current)
    preview.current = null
    setPhase({ s: 'idle' })
  }

  async function pick(file: File | undefined) {
    if (!file) return
    if (preview.current) URL.revokeObjectURL(preview.current)
    const previewUrl = URL.createObjectURL(file)
    preview.current = previewUrl
    setPhase({ s: 'working', previewUrl, step: 'upload' })
    try {
      const blob = await downscalePhoto(file)
      const [target] = await requestPhotoUploads([blob])
      await putFile(target, blob, () => {})
      await completeUpload(target.mediaId)
      setPhase({ s: 'working', previewUrl, step: 'ai' })
      const res = await requestPhotoDraft([target.mediaId])
      setCond(conditionFromDraft(res.draft))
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
    <main className="screen tabbed">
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
      {phase.s === 'idle' && <Intro onPick={() => fileInput.current?.click()} />}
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
          onCond={setCond}
          onSell={() => {
            handedOver.current = true
            navigate('/sell/photo', {
              state: {
                demandCheck: {
                  ...prefillOf(cond),
                  photo: { mediaId: phase.mediaId, previewUrl: phase.previewUrl },
                  draft: { draft: phase.draft, jobId: phase.jobId },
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

function Working({ previewUrl, step }: { previewUrl: string; step: 'upload' | 'ai' }) {
  return (
    <section className="dc-working" role="status" aria-live="polite">
      <img className="dc-working-img" src={previewUrl} alt="選んだ写真" />
      <div className="ai-analyzing">
        <div className="ai-orb" aria-hidden="true">
          AI
        </div>
        <p className="ai-analyzing-t">{step === 'upload' ? '写真を送っています…' : 'AIが服を読み取っています…'}</p>
        <ol className="ai-steps">
          <li className={step === 'upload' ? 'doing' : 'done'}>写真を送る</li>
          <li className={step === 'ai' ? 'doing' : ''}>色・形・カテゴリ・合う身長を読み取り</li>
          <li>探している人を数える</li>
        </ol>
      </div>
    </section>
  )
}

type ResultProps = {
  phase: Extract<Phase, { s: 'result' }>
  masters: Masters
  cond: CheckCondition
  onCond: (c: CheckCondition) => void
  onSell: () => void
  onAgain: () => void
}

function Result({ phase, masters, cond, onCond, onSell, onAgain }: ResultProps) {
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

  const colorMaster = masters.colors.find((c) => c.code === cond.color)
  const names = useMemo(() => {
    const cat = masters.categories.flatMap((p) => p.children ?? []).find((c) => c.code === cond.category)
    return { category: cat?.nameJa, color: colorMaster?.nameJa }
  }, [masters, cond.category, colorMaster])

  const fresh = res?.key === key
  const data = res?.data ?? null
  const failed = fresh && res?.data == null
  const head = data ? headlineOf(data) : null
  const trend = data?.outlook.available ? data.outlook.trend : undefined
  // 少数・0 人のときは、人数のわかる数字（予算・見通し）は出さない（サーバーも出さない）
  const budget = head?.kind === 'count' ? data!.budget.center : null
  const rivalPrice = data?.rivals.priceMedian ?? null
  const marketPrice = rivalPrice ?? draft.suggestedPrice
  const marketLabel = rivalPrice != null ? '似た出品の中央値' : 'AIが写真から推定'
  const showFacts = head != null && (trend != null || (marketPrice != null && marketPrice > 0) || (data?.rivals.count ?? 0) > 0)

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
                <span className="dc-n">{head.n}</span>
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
        <p className="dc-cond">{conditionLabel(cond, names)}</p>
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
      </section>

      {showFacts && (
        <section className="dc-facts" aria-label="まわりの様子">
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
            <span className="dc-chip-k">合う身長</span>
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
            <span className="dc-chip-k">対象</span>
            <span className="dc-seg">
              {GENDERS.map((g) => (
                <button key={g} type="button" aria-pressed={cond.gender === g} onClick={() => onCond({ ...cond, gender: g })}>
                  {genderTargetLabels[g]}
                </button>
              ))}
            </span>
          </div>
          {draft.brand && (
            <span className="dc-chip ro">
              <span className="dc-chip-k">ブランド</span>
              <span className="dc-chip-v">{draft.brand}</span>
            </span>
          )}
          {draft.sizeLabel && (
            <span className="dc-chip ro">
              <span className="dc-chip-k">サイズ</span>
              <span className="dc-chip-v">{draft.sizeLabel}</span>
            </span>
          )}
        </div>
      </section>

      <p className="dc-note">
        探している人の数は、過去30日にこの条件で探した人の数です（名前は出ません）。3人未満は「少数」と表示します。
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
