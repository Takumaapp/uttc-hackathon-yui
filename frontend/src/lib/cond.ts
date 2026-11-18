// 条件の名前を、人が書いたような言い方に直す（components/CondText.tsx と、文の中に入れるとき）。
//   サーバーの形：「[色]／カテゴリ／[170cm前後]／[メンズ]／[サイズ M]」（色・身長・対象・サイズはないこともある）
//   画面の形：「ブラックのジャケット」＋「170cm前後・メンズ」

/** 身長・対象・サイズなど「付け足しの条件」か（ここから後ろは「・」でつなぐ） */
function isAttr(p: string): boolean {
  return /cm前後$/.test(p) || /^サイズ /.test(p) || ['メンズ', 'レディース', 'ユニセックス', '男女兼用'].includes(p)
}

/** 「ブラック／ジャケット／170cm前後／メンズ」→ { main: 'ブラックのジャケット', sub: '170cm前後・メンズ' } */
export function condParts(text: string): { main: string; sub: string } {
  const parts = text.split('／').filter((p) => p !== '')
  const at = parts.findIndex(isAttr)
  const head = at < 0 ? parts : parts.slice(0, at)
  const tail = at < 0 ? [] : parts.slice(at)
  const main = head.length === 2 ? `${head[0]}の${head[1]}` : head.join('・')
  return { main, sub: tail.join('・') }
}

/** 文の中に入れる 1 行の言い方（「ブラックのジャケット（メンズ）」）。「／」が無ければそのまま */
export function condPhrase(text: string): string {
  if (!text.includes('／')) return text
  const { main, sub } = condParts(text)
  return sub ? `${main}（${sub}）` : main
}
