// 条件の名前を、人が書いたような言い方で出す。
//   サーバーの形：「[色]／カテゴリ／[170cm前後]／[メンズ]／[サイズ M]」（色・身長・対象・サイズはないこともある）
//   画面の形：「ブラックのジャケット 170cm前後・メンズ」（「／」を並べた機械的な見え方をやめる）
// 「色のカテゴリ」と「身長・対象・サイズ」はそれぞれ nowrap にして、折り返すのはその間だけにする（言葉の途中で切れない）。
// 「／」が無い文字（ふつうのタイトルなど）は、そのまま出す。
//
// 全体を 1 つの span（.cond-text）に包む：親が flex / inline-flex（.chip など）でも、中身が 1 つの箱として並ぶ。
// 2 つの間はふつうの空白 1 つ（折り返したとき行の頭に消えるので、2 行目が字下げにならない。余白の margin だと字下げになった）。
import { condParts } from '../lib/cond'

export function CondText({ text }: { text: string }) {
  if (!text.includes('／')) return <>{text}</>
  const { main, sub } = condParts(text)
  return (
    <span className="cond-text">
      <span className="cond-seg">{main}</span>
      {sub && ' '}
      {sub && <span className="cond-seg cond-sub">{sub}</span>}
    </span>
  )
}
