// パソコン・プロジェクターで開いたときの「スマホの枠」（2026-11-20）。
// それまでは枠が画面の上から下まで続く細長い帯で、大きい画面ほど縦に伸びて、スマホの形に見えなかった。
// いまは幅 390・高さ 844（よくあるスマホと同じ比率）の箱にアプリを入れ、画面に入りきらないときは全体を縮める。
// スクロールは枠の中（.app-scroll）で起きる。スマホで開いたとき（幅 600 以下など）は何も変えない（index.css）。
export const PHONE_W = 390
export const PHONE_H = 844
// 枠の外側の大きさ（中の画面のまわりに、上 26・左右 10・下 14 のふちがある。index.css の #root）
const FRAME_W = PHONE_W + 20
const FRAME_H = PHONE_H + 40
/** 枠を使う画面の大きさ。index.css の @media と同じにする */
export const FRAME_MQ = '(min-width: 601px) and (min-height: 600px)'
const MARGIN = 40 // 枠の上下（左右）にあける余白の合計の半分くらい。ふちの太さも含める

/** 下からせり上がるシートなどを置く場所。パソコンでは枠（#root）の中に置き、枠からはみ出さないようにする */
export function portalRoot(): HTMLElement {
  return document.getElementById('root') ?? document.body
}

/** 画面のいちばん上に戻す（スマホは window、パソコンは枠の中のスクロール） */
export function scrollToTop(): void {
  window.scrollTo(0, 0)
  document.querySelector('.app-scroll')?.scrollTo(0, 0)
}

/** 画面の大きさに合わせて、枠を縮める倍率（--phone-s）を決める。大きくはしない（文字がにじむため） */
export function fitPhoneFrame(): void {
  const set = () => {
    const s = Math.min(1, (window.innerHeight - MARGIN * 2) / FRAME_H, (window.innerWidth - MARGIN * 2) / FRAME_W)
    document.documentElement.style.setProperty('--phone-s', String(Math.max(0.5, Math.round(s * 1000) / 1000)))
  }
  set()
  window.addEventListener('resize', set)
}
