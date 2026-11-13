// 条件の名前（「ブラック／ジャケット／170cm前後／メンズ」）を、「／」のところだけで折り返すように出す。
// 1 つ 1 つの言葉は nowrap の span に入れ、「／」のあとに <wbr> を置く（言葉の途中で切れない）。
// 「／」が無い文字（ふつうのタイトルなど）は、そのまま出す。
//
// 全体を 1 つの span（.cond-text）に包む：親が flex / inline-flex（.chip など）だと、中の span が 1 つ 1 つの「箱」として
// gap の分だけ離れ、「／」のあとに幅のあるすき間ができていた。包んでおけば親から見て中身は 1 つなので、すき間は出ない。
// JSX の中で span どうしの間に空白や改行の文字を入れないこと（入れるとそれも 1 文字ぶんのすき間になる）。
import { Fragment } from 'react'

export function CondText({ text }: { text: string }) {
  if (!text.includes('／')) return <>{text}</>
  const parts = text.split('／')
  // 「／」は直前の言葉にくっつけて nowrap にする（「／」が次の行の頭に来ないように）。折り返せるのは「／」のあとだけ
  return (
    <span className="cond-text">
      {parts.map((p, i) => (
        <Fragment key={i}>
          <span className="cond-seg">{i < parts.length - 1 ? `${p}／` : p}</span>
          {i < parts.length - 1 && <wbr />}
        </Fragment>
      ))}
    </span>
  )
}
