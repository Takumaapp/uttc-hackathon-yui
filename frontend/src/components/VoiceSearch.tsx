// 声で探す：マイクのボタンと、下からせり上がる録音のシート。
// 話す → 1.5 秒しゃべらなければ自動で止める（最長 15 秒・タップでも止まる）→ サーバーで文字起こしと条件づくり
// → 聞き取った言葉と条件を 1 秒見せて、検索に反映する。音声はサーバーに保存されない。
// マイクが使えない・許可されていないときは、直し方を出して、キーワードの検索はそのまま使える。
import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../lib/api'
import { micErrorMessage, pickMimeType, searchByVoice, voiceSupported, type VoiceResult } from '../lib/voice'
import { MicIcon } from './Icons'

type Phase = 'asking' | 'listening' | 'thinking' | 'result' | 'error'
type Failure = { text: string; help?: string; retry: boolean }

const MAX_MS = 15_000 // 最長
const SILENCE_MS = 1_500 // 話したあと、この時間しゃべらなければ止める
const NO_SPEECH_MS = 8_000 // 一度も声が聞こえないまま、この時間たったらやめる
const MIN_SPEECH_MS = 300 // これ以上の声があって、初めて「話した」と数える
const RESULT_MS = 1_100 // 結果を見せてから検索に反映するまで
const BARS = 28

/** AudioContext（古い iOS Safari は webkit つき） */
function newAudioContext(): AudioContext | null {
  const w = window as unknown as { AudioContext?: typeof AudioContext; webkitAudioContext?: typeof AudioContext }
  const Ctx = w.AudioContext ?? w.webkitAudioContext
  try {
    return Ctx ? new Ctx() : null
  } catch {
    return null
  }
}

const buzz = () => {
  try {
    navigator.vibrate?.(10)
  } catch {
    // 振動できない端末は何もしない
  }
}

type Session = { cleanup: () => void; stop: () => void }

export function VoiceSearch({ onResult }: { onResult: (r: VoiceResult) => void }) {
  const [phase, setPhase] = useState<Phase | null>(null)
  const [failure, setFailure] = useState<Failure | null>(null)
  const [result, setResult] = useState<VoiceResult | null>(null)

  const btnRef = useRef<HTMLButtonElement>(null)
  const sheetRef = useRef<HTMLDivElement>(null)
  const orbRef = useRef<HTMLButtonElement>(null)
  const barsRef = useRef<(HTMLSpanElement | null)[]>([])
  const sessionRef = useRef<Session | null>(null)
  const sidRef = useRef(0) // 録音のたびに増やす。古い録音の続きの処理を捨てるため
  const abortRef = useRef<AbortController | null>(null)
  const timerRef = useRef<number | null>(null)
  const onResultRef = useRef(onResult)
  useEffect(() => {
    onResultRef.current = onResult
  }, [onResult])

  const teardown = useCallback(() => {
    sidRef.current++
    sessionRef.current?.cleanup()
    sessionRef.current = null
    abortRef.current?.abort()
    abortRef.current = null
    if (timerRef.current != null) window.clearTimeout(timerRef.current)
    timerRef.current = null
  }, [])

  const close = useCallback(() => {
    teardown()
    setPhase(null)
    setFailure(null)
    setResult(null)
    btnRef.current?.focus()
  }, [teardown])

  const fail = useCallback((f: Failure) => {
    sessionRef.current?.cleanup()
    sessionRef.current = null
    setFailure(f)
    setPhase('error')
  }, [])

  async function upload(blob: Blob, sid: number) {
    const ctrl = new AbortController()
    abortRef.current = ctrl
    try {
      const r = await searchByVoice(blob, ctrl.signal)
      if (sid !== sidRef.current) return
      setResult(r)
      setPhase('result')
      timerRef.current = window.setTimeout(() => {
        close()
        onResultRef.current(r)
      }, RESULT_MS)
    } catch (err) {
      if (sid !== sidRef.current) return
      const text = err instanceof ApiError || err instanceof Error ? err.message : '聞き取れませんでした。'
      fail({ text, retry: !(err instanceof ApiError && err.status === 429) })
    }
  }

  async function start(retry = false) {
    if (phase && !retry) return
    teardown()
    const sid = sidRef.current
    setFailure(null)
    setResult(null)
    setPhase('asking')
    buzz()

    // iPhone の Safari は、タップの直後に AudioContext を作って動かさないと音が取れないことがある
    const ctx = newAudioContext()
    void ctx?.resume()

    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
      })
    } catch (err) {
      void ctx?.close()
      if (sid === sidRef.current) fail({ ...micErrorMessage(err), retry: false })
      return
    }
    if (sid !== sidRef.current) {
      stream.getTracks().forEach((t) => t.stop())
      void ctx?.close()
      return
    }
    if (typeof MediaRecorder === 'undefined') {
      stream.getTracks().forEach((t) => t.stop())
      void ctx?.close()
      fail({ text: 'このブラウザは録音に対応していません。キーワードで探してください。', retry: false })
      return
    }

    const mime = pickMimeType()
    let recorder: MediaRecorder
    try {
      recorder = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined)
    } catch {
      stream.getTracks().forEach((t) => t.stop())
      void ctx?.close()
      fail({ text: 'このブラウザは録音に対応していません。キーワードで探してください。', retry: false })
      return
    }

    const chunks: Blob[] = []
    let raf = 0
    let maxTimer = 0
    let ended = false
    let send = true
    const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
    const hist = new Array<number>(BARS).fill(0)

    const release = () => {
      cancelAnimationFrame(raf)
      window.clearTimeout(maxTimer)
      stream.getTracks().forEach((t) => t.stop())
      void ctx?.close().catch(() => {})
    }
    const finish = (sendIt: boolean) => {
      if (ended) return
      ended = true
      send = sendIt
      cancelAnimationFrame(raf)
      window.clearTimeout(maxTimer)
      if (recorder.state !== 'inactive') recorder.stop()
      else release()
    }

    recorder.ondataavailable = (e) => {
      if (e.data.size > 0) chunks.push(e.data)
    }
    recorder.onstop = () => {
      release()
      if (!send || sid !== sidRef.current) return
      const blob = new Blob(chunks, { type: recorder.mimeType || mime || 'audio/webm' })
      if (blob.size < 600) {
        fail({ text: '声が聞こえませんでした。マイクに近づいて、もう一度話してみてください。', retry: true })
        return
      }
      void upload(blob, sid)
    }

    // 声の大きさ（メーター）と、「話し終わったか」の見張り。周りがうるさい場所でも使えるよう、静かさの目安は少しずつ追いかける
    let analyser: AnalyserNode | null = null
    if (ctx) {
      try {
        const src = ctx.createMediaStreamSource(stream)
        analyser = ctx.createAnalyser()
        analyser.fftSize = 1024
        analyser.smoothingTimeConstant = 0.6
        src.connect(analyser)
      } catch {
        analyser = null
      }
    }
    const t0 = performance.now()
    let last = t0
    let floor: number | null = null
    let speechMs = 0
    let lastVoice = t0
    let lastDraw = 0
    const data = new Uint8Array(analyser ? analyser.fftSize : 0)
    const tick = (now: number) => {
      if (ended || !analyser) return
      analyser.getByteTimeDomainData(data)
      let sum = 0
      for (let i = 0; i < data.length; i++) {
        const v = (data[i] - 128) / 128
        sum += v * v
      }
      const rms = Math.sqrt(sum / data.length)
      const dt = now - last
      last = now
      floor = floor == null ? rms : rms < floor ? floor * 0.9 + rms * 0.1 : floor + (rms - floor) * 0.002
      const voiced = rms > Math.max(0.02, floor * 2.2 + 0.012)
      if (voiced) {
        speechMs += dt
        lastVoice = now
      }
      const heard = speechMs >= MIN_SPEECH_MS
      if (heard && now - lastVoice > SILENCE_MS) {
        buzz()
        setPhase('thinking')
        finish(true)
        return
      }
      if (!heard && now - t0 > NO_SPEECH_MS) {
        finish(false)
        fail({ text: '声が聞こえませんでした。マイクに近づいて、もう一度話してみてください。', retry: true })
        return
      }
      // メーター：動きを抑える設定のときは、1 秒に 4 回だけ更新する
      if (!reduced || now - lastDraw > 250) {
        lastDraw = now
        hist.push(Math.min(1, rms * 5))
        hist.shift()
        const lv = hist[hist.length - 1]
        hist.forEach((h, i) => {
          const el = barsRef.current[i]
          if (el) el.style.transform = `scaleY(${0.1 + h * 0.9})`
        })
        orbRef.current?.style.setProperty('--lv', lv.toFixed(2))
      }
      raf = requestAnimationFrame(tick)
    }

    recorder.start(250)
    setPhase('listening')
    maxTimer = window.setTimeout(() => {
      buzz()
      setPhase('thinking')
      finish(true)
    }, MAX_MS)
    if (analyser) raf = requestAnimationFrame(tick)

    sessionRef.current = {
      cleanup: () => {
        ended = true
        send = false
        if (recorder.state !== 'inactive') recorder.stop()
        else release()
      },
      stop: () => {
        buzz()
        setPhase('thinking')
        finish(true)
      },
    }
  }

  // シートが開いている間：フォーカス・Esc・後ろの画面を動かさない・画面を離れたら中止
  const open = phase != null
  useEffect(() => {
    if (!open) return
    sheetRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close()
    }
    const onHide = () => {
      if (document.hidden) close()
    }
    document.addEventListener('keydown', onKey)
    document.addEventListener('visibilitychange', onHide)
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.removeEventListener('keydown', onKey)
      document.removeEventListener('visibilitychange', onHide)
      document.body.style.overflow = prev
    }
  }, [open, close])

  // 画面を離れるとき、マイクを必ず放す
  useEffect(() => teardown, [teardown])

  // 聞いている間は、メーターの丸にフォーカスを置く（Enter / スペースで止められる）
  useEffect(() => {
    if (phase === 'listening') orbRef.current?.focus()
    else if (open) sheetRef.current?.focus()
  }, [phase, open])

  function trapTab(e: React.KeyboardEvent) {
    if (e.key !== 'Tab') return
    const els = Array.from(sheetRef.current?.querySelectorAll<HTMLElement>('button:not([disabled])') ?? [])
    if (els.length === 0) return
    const first = els[0]
    const lastEl = els[els.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      lastEl.focus()
    } else if (!e.shiftKey && document.activeElement === lastEl) {
      e.preventDefault()
      first.focus()
    }
  }

  if (!voiceSupported()) return null

  const title =
    phase === 'asking'
      ? 'マイクを準備しています'
      : phase === 'listening'
        ? '話してください'
        : phase === 'thinking'
          ? '聞き取り中…'
          : phase === 'result'
            ? 'こう聞こえました'
            : 'うまくいきませんでした'
  const announce =
    phase === 'asking'
      ? 'マイクの許可を待っています'
      : phase === 'listening'
        ? '録音中です。話してください。話し終わると自動で止まります'
        : phase === 'thinking'
          ? '聞き取り中です'
          : phase === 'result' && result
            ? `「${result.transcript}」。${result.summary}で探します`
            : phase === 'error' && failure
              ? failure.text
              : ''
  const chips = result ? result.summary.split('・').filter(Boolean) : []

  return (
    <>
      <button ref={btnRef} type="button" className="voice-btn" aria-label="声で探す" aria-haspopup="dialog" onClick={() => void start()}>
        <MicIcon size={22} />
      </button>
      {open && (
        <div className="sheet-wrap">
          <button type="button" className="sheet-backdrop" aria-label="声で探すを閉じる" onClick={close} />
          <div
            className="sheet voice-sheet"
            role="dialog"
            aria-modal="true"
            aria-labelledby="voice-title"
            tabIndex={-1}
            ref={sheetRef}
            onKeyDown={trapTab}
          >
            <div className="sheet-head">
              <h2 id="voice-title">{title}</h2>
              <button type="button" className="icon-btn" aria-label="やめる" onClick={close}>
                ×
              </button>
            </div>
            <p className="visually-hidden" role="status" aria-live="polite">
              {announce}
            </p>

            <div className="voice-body">
              {(phase === 'asking' || phase === 'listening') && (
                <>
                  <button
                    ref={orbRef}
                    type="button"
                    className={`voice-orb${phase === 'listening' ? ' live' : ''}`}
                    aria-label="話し終わったので検索する"
                    disabled={phase !== 'listening'}
                    onClick={() => sessionRef.current?.stop()}
                  >
                    <span className="voice-ring" aria-hidden="true" />
                    <MicIcon size={36} />
                  </button>
                  <div className="voice-bars" aria-hidden="true">
                    {Array.from({ length: BARS }, (_, i) => (
                      <span key={i} ref={(el) => { barsRef.current[i] = el }} />
                    ))}
                  </div>
                  <p className="voice-hint">{phase === 'asking' ? 'マイクの許可を押してください' : '話し終わると自動で検索します（タップでも止められます）'}</p>
                  <p className="voice-example">例：黒のジャケットで170cmくらい、1万円まで</p>
                </>
              )}

              {phase === 'thinking' && (
                <>
                  <div className="voice-dots" aria-hidden="true">
                    <span />
                    <span />
                    <span />
                  </div>
                  <p className="voice-hint">条件を読み取っています</p>
                </>
              )}

              {phase === 'result' && result && (
                <>
                  <p className="voice-transcript">「{result.transcript}」</p>
                  <div className="chips voice-chips">
                    {chips.map((c) => (
                      <span key={c} className="chip on">
                        {c}
                      </span>
                    ))}
                  </div>
                  <p className="voice-hint">この条件で探します</p>
                </>
              )}

              {phase === 'error' && failure && (
                <>
                  <p className="voice-error" role="alert">
                    {failure.text}
                  </p>
                  {failure.help && <p className="voice-help">{failure.help}</p>}
                  <div className="voice-actions">
                    {failure.retry && (
                      <button
                        type="button"
                        className="btn primary block"
                        onClick={() => {
                          teardown()
                          setPhase(null)
                          void start(true)
                        }}
                      >
                        もう一度話す
                      </button>
                    )}
                    <button type="button" className="btn secondary block" onClick={close}>
                      キーワードで探す
                    </button>
                  </div>
                </>
              )}
            </div>
          </div>
        </div>
      )}
    </>
  )
}
