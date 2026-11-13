// さがすの「この条件を探している人」：検索結果の上の細い帯（kind="strip"）と、0 件の画面の 1 行（kind="zero"）。
// AI が正規化した条件（カテゴリ・色・対象・身長）を、出品フォームと同じ GET /demand/seekers で数える（includeMe：自分の検索も 1 人）。
// 3 人未満は人数を出さず「少数」。カテゴリが読めない・数えられない・0 人のときは何も出さない（嘘の数字は出さない）。
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import type { Masters } from '../lib/masters'
import type { SearchState } from '../lib/search'
import { searchDemandCondition, searchDemandLabel, searchDemandQuery } from '../lib/searchDemand'
import type { Normalized, Seekers } from '../lib/types'
import { CondText } from './CondText'
import { FlameIcon } from './Icons'

type Props = {
  kind: 'strip' | 'zero'
  state: SearchState
  masters: Masters | null
  normalized: Normalized | null
  /** この検索を、サーバーが需要として記録したか（記録したときだけ「あなたの検索も届きます」と言える） */
  mine: boolean
}

export function SearchDemand({ kind, state, masters, normalized, mine }: Props) {
  const cond = searchDemandCondition(state, normalized)
  const key = cond ? searchDemandQuery(cond) : null
  // 結果は「どの条件の結果か（key）」と一緒に持つ。data が null なら数えられなかった
  const [res, setRes] = useState<{ key: string; data: Seekers | null } | null>(null)
  useEffect(() => {
    if (!key) return
    let alive = true
    api<Seekers>('GET', `/demand/seekers?${key}`).then(
      (data) => alive && setRes({ key, data }),
      () => alive && setRes({ key, data: null }), // 数えられなくても検索は使えるので、何も出さない
    )
    return () => {
      alive = false
    }
  }, [key])

  const s = key && res?.key === key ? res.data : null
  if (!cond || !masters || !s) return null
  const n = s.peopleCount != null && s.peopleCount >= 3 ? s.peopleCount : null
  const few = n == null // 3 人未満（0 人も、自分の検索を含めて数えているので「少数」と言う）
  if (few && kind === 'strip' && !s.peopleLabel) return null // 結果があるのに「いない」とは言わない

  if (kind === 'zero') {
    return (
      <p className="seek-line zero-count" aria-live="polite">
        <FlameIcon size={16} />
        <span>
          {few ? (
            <>
              この条件を探しているのは、まだ少数です。{mine ? '最初の一人として売り手に届きます' : ''}
            </>
          ) : (
            <>
              この条件を探している人 <b className="hot-n">{n}人</b>
              {mine && '（あなたを含む）'}
            </>
          )}
        </span>
      </p>
    )
  }
  const label = searchDemandLabel(cond, masters)
  return (
    <p className="seek-line search-demand" aria-live="polite">
      <FlameIcon size={16} />
      <span>
        {few ? (
          <>
            この条件を探している人：少数{mine && '（あなたの検索も売り手に届きます）'}
          </>
        ) : (
          <>
            <CondText text={label} /> を探している人 <b className="hot-n">{n}人</b>
            {s.budgetCenter != null && <>・予算の中心 {yen(s.budgetCenter)}</>}
          </>
        )}
      </span>
    </p>
  )
}
