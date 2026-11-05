// 初回のご案内（3 枚のスライド）を見たかどうかを、この端末の localStorage に覚えておく。
// localStorage は使えないことがある（プライベートモードなど）ので、読み書きは必ず try/catch。
// 読めないときは「見ていない」とみなして、ご案内をまた出す。
const KEY = 'introSeen.v1'

export function hasSeenIntro(): boolean {
  try {
    return window.localStorage.getItem(KEY) === '1'
  } catch {
    return false
  }
}

export function markIntroSeen(): void {
  try {
    window.localStorage.setItem(KEY, '1')
  } catch {
    // 保存できなくても、この回は先へ進める
  }
}
