// 条件の名前（「ブラック／ジャケット／170cm前後／メンズ」）を、「／」のところだけで折り返すように出す。
// 1 つ 1 つの言葉は nowrap の span に入れ、「／」のあとに <wbr> を置く（言葉の途中で切れない）。
// 「／」が無い文字（ふつうのタイトルなど）は、そのまま出す。
import { Fragment } from 'react'

export function CondText({ text }: { text: string }) {
  if (!text.includes('／')) return <>{text}</>
  const parts = text.split('／')
  // 「／」は直前の言葉にくっつけて nowrap にする（「／」が次の行の頭に来ないように）。折り返せるのは「／」のあとだけ
  return (
    <>
      {parts.map((p, i) => (
        <Fragment key={i}>
          <span className="cond-seg">{i < parts.length - 1 ? `${p}／` : p}</span>
          {i < parts.length - 1 && <wbr />}
        </Fragment>
      ))}
    </>
  )
}
