// 声で探す（POST /api/ai/voice-search）。録音の形式選びと、API の呼び出し、結果を検索の条件に直す道具。
// 音声はサーバーに保存されない。検索の需要ログは、結果の条件でふつうの検索を実行したときの 1 回だけ。
import { api } from './api'
import { emptyFilters, type SearchState } from './search'

export type VoiceFilters = {
  category: string | null
  colors: string[]
  materials: string[]
  gender: 'mens' | 'womens' | null
  height: number | null
  conditionMin: number | null
  priceMin: number | null
  priceMax: number | null
  keyword: string
}

export type VoiceResult = {
  transcript: string
  filters: VoiceFilters
  summary: string // 「黒・ジャケット・170cm前後・1万円まで」
}

/** マイクが使えるブラウザか（使えないときは、ボタンごと出さない） */
export function voiceSupported(): boolean {
  return typeof navigator !== 'undefined' && !!navigator.mediaDevices?.getUserMedia
}

/** 録音できる形式を選ぶ。Chrome は webm（opus）、iOS Safari は mp4。どれも使えなければ null（ブラウザの既定にまかせる） */
export function pickMimeType(): string | null {
  if (typeof MediaRecorder === 'undefined' || typeof MediaRecorder.isTypeSupported !== 'function') return null
  const candidates = ['audio/webm;codecs=opus', 'audio/webm', 'audio/mp4', 'audio/ogg;codecs=opus', 'audio/aac']
  return candidates.find((m) => MediaRecorder.isTypeSupported(m)) ?? null
}

/** 音声を送って、文字起こしと条件を受け取る。signal で通信をやめられる */
export function searchByVoice(blob: Blob, signal?: AbortSignal): Promise<VoiceResult> {
  const ext = blob.type.includes('mp4') ? 'm4a' : blob.type.includes('ogg') ? 'ogg' : 'webm'
  const form = new FormData()
  form.append('audio', blob, `voice.${ext}`)
  return api<VoiceResult>('POST', '/ai/voice-search', form, signal)
}

/** 聞き取った条件で、検索の状態を作り直す（前の条件は残さない。並び順だけ引き継ぐ） */
export function voiceToSearch(r: VoiceResult, sort: SearchState['sort']): SearchState {
  const f = r.filters
  return {
    q: f.keyword,
    sort,
    filters: {
      ...emptyFilters,
      category: f.category,
      colors: f.colors,
      materials: f.materials,
      gender: f.gender,
      height: f.height,
      conditionMin: f.conditionMin,
      priceMin: f.priceMin,
      priceMax: f.priceMax,
    },
  }
}

/** マイクが使えなかった理由を、直し方つきの日本語にする */
export function micErrorMessage(err: unknown): { text: string; help?: string } {
  const name = err instanceof DOMException || err instanceof Error ? err.name : ''
  if (name === 'NotAllowedError' || name === 'SecurityError') {
    return {
      text: 'マイクが許可されていません。',
      help: 'iPhone：アドレスバーの「ぁあ」→「Webサイトの設定」→ マイクを「許可」。\nAndroid：アドレスバーの鍵（設定）マーク →「権限」→ マイクを「許可」。\n許可したら、もう一度マイクを押してください。',
    }
  }
  if (name === 'NotFoundError' || name === 'OverconstrainedError') {
    return { text: 'マイクが見つかりませんでした。キーワードで探してください。' }
  }
  if (name === 'NotReadableError' || name === 'AbortError') {
    return { text: 'マイクを使えませんでした。ほかのアプリが使っていないか確かめてください。' }
  }
  return { text: 'この端末では声で探せません。キーワードで探してください。' }
}
