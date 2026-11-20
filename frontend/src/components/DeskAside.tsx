// パソコン・プロジェクターで開いたときだけ、スマホ幅の枠の左右に出す説明（2026-11-16）。
// 発表で画面を映すと、枠の左右が灰色の空白だった。左にロゴ・ひとこと・3 つの強み、右に「いま探されているもの」（本物の上位 3 件。
// 1 分ごとに読み直す）と、スマホで開く QR コードを置く。
// 枠（#root）の外に出したいので document.body にポータルで置く。幅が足りないとき（1180px 未満）は CSS で隠し、読み込みもしない。
import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { useAuth } from '../auth/AuthContext'
import { api } from '../lib/api'
import { yen } from '../lib/labels'
import type { RankingsResponse } from '../lib/types'
import qrUrl from '../assets/qr-app.svg'
import { CondText } from './CondText'
import { CameraIcon, FlameIcon, SparkleIcon } from './Icons'
import { Wordmark } from './Logo'

const WIDE = '(min-width: 1180px) and (min-height: 600px)' // index.css の .desk-side と同じ
const REFRESH_MS = 60_000

function useWide(): boolean {
  const [wide, setWide] = useState(() => typeof window !== 'undefined' && window.matchMedia(WIDE).matches)
  useEffect(() => {
    const mq = window.matchMedia(WIDE)
    const on = () => setWide(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])
  return wide
}

const POINTS = [
  { icon: <CameraIcon size={20} />, t: '撮るだけ需要チェック', s: '持っている服を撮るだけで、その服を探している人の数と予算がわかる' },
  { icon: <FlameIcon size={20} />, t: '探している人が見える', s: '検索・いいねから、名前を出さずに数える（3人未満は出さない）' },
  { icon: <SparkleIcon size={20} />, t: 'AIが出品を下書き', s: '写真や動画から、タイトル・説明・合う身長まで数秒で' },
]

export function DeskAside() {
  const wide = useWide()
  const { state } = useAuth()
  const signedIn = state.status === 'ready'
  const [top, setTop] = useState<RankingsResponse['items']>([])

  useEffect(() => {
    if (!wide || !signedIn) return
    let alive = true
    const load = () =>
      api<RankingsResponse>('GET', '/demand/rankings?limit=3&growthBase=7d').then(
        (r) => alive && setTop(r.items),
        () => {}, // 読めなければ前のまま（説明の飾りなので、エラーは出さない）
      )
    void load()
    const t = window.setInterval(load, REFRESH_MS)
    return () => {
      alive = false
      window.clearInterval(t)
    }
  }, [wide, signedIn])

  if (!wide) return null
  return createPortal(
    <>
      <aside className="desk-side left" aria-label="WantLink について">
        <Wordmark size={44} />
        <p className="desk-lead">
          売る前に、
          <br />
          探している人が見える。
        </p>
        <ul className="desk-points">
          {POINTS.map((p) => (
            <li key={p.t}>
              <span className="desk-ic" aria-hidden="true">
                {p.icon}
              </span>
              <span>
                <b>{p.t}</b>
                <span className="desk-s">{p.s}</span>
              </span>
            </li>
          ))}
        </ul>
      </aside>
      <aside className="desk-side right" aria-label="いま探されているもの">
        {top.length > 0 && (
          <section className="desk-live">
            <p className="desk-live-h">
              <span className="desk-dot" aria-hidden="true" />
              いま探されているもの
            </p>
            <ol>
              {top.map((g) => (
                <li key={g.label}>
                  <span className="desk-rank">{g.rank}</span>
                  <span className="desk-g">
                    <span className="desk-g-l">
                      <CondText text={g.label} />
                    </span>
                    <span className="desk-g-n">
                      <b>{g.peopleLabel}</b>が探している{g.budgetCenter != null ? `・予算 ${yen(g.budgetCenter)}` : ''}
                    </span>
                  </span>
                </li>
              ))}
            </ol>
          </section>
        )}
        <section className="desk-qr">
          <img src={qrUrl} alt="スマホで開く QR コード" width={132} height={132} />
          <p>
            <b>スマホで試す</b>
            <span className="desk-s">カメラで読み取ると、このアプリが開きます</span>
          </p>
        </section>
      </aside>
    </>,
    document.body,
  )
}
