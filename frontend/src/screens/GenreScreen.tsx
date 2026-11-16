// ジャンルの詳細（ホットの行をタップしたとき）：探している人・予算の中心・よく希望される状態・伸び・素材の内訳。
// 「この条件で出品する」で、カテゴリ・色・対象・身長を入れた出品フォームを開く。
// ランキングの行は画面の移動のときに一緒に渡す。URL を直接開いたときは、ランキングを読み直して探す。
import { useEffect, useState } from 'react'
import { Link, useLocation, useSearchParams } from 'react-router-dom'
import { CountUp } from '../components/CountUp'
import { PageHeader } from '../components/PageHeader'
import { api } from '../lib/api'
import { growthText, rankMove, sameGenre, sellPath } from '../lib/demand'
import { conditionLabels, yen } from '../lib/labels'
import type { DemandGenre, RankingsResponse } from '../lib/types'
import { CondText } from '../components/CondText'

export function GenreScreen() {
  const [sp] = useSearchParams()
  const passed = (useLocation().state as { genre?: DemandGenre } | null)?.genre
  const [found, setFound] = useState<DemandGenre | null>(null)
  const [error, setError] = useState<string | null>(null)
  const genre = passed ?? found

  useEffect(() => {
    if (passed) return
    let alive = true
    api<RankingsResponse>('GET', '/demand/rankings?limit=50').then(
      (r) => {
        if (!alive) return
        const g = r.items.find((x) => sameGenre(x, sp))
        if (g) setFound(g)
        else setError('このジャンルはいまのランキングにありません。')
      },
      (err: unknown) => alive && setError(err instanceof Error ? err.message : '読み込めませんでした。'),
    )
    return () => {
      alive = false
    }
  }, [passed, sp])

  if (!genre) {
    return (
      <main className="screen tabbed">
        <PageHeader title="ジャンルの詳細" back />
        {error ? <p className="error">{error}</p> : <p className="muted">読み込み中…</p>}
      </main>
    )
  }

  const g = genre
  const few = g.peopleCount == null
  const growth = growthText(g)
  const move = rankMove(g)
  return (
    <main className="screen tabbed">
      <PageHeader title="ジャンルの詳細" back />
      <section className="stack-s">
        <p className="mine-label">
          <CondText text={g.label} />
          {g.matchesMe && <span className="you-chip">あなたに合う</span>}
        </p>
        <div className="mine-stats three">
          <div>
            <span className="demand-n">
              <CountUp value={g.peopleLabel} />
            </span>
            <span className="lbl-s">探している人</span>
          </div>
          <div>
            <span className="stat-n">{g.budgetCenter != null ? yen(g.budgetCenter) : '—'}</span>
            <span className="lbl-s">予算の中心</span>
          </div>
          <div>
            <span className="stat-n">{g.rank}位</span>
            <span className="lbl-s">いまの順位（{move ? move.text : '初登場'}）</span>
          </div>
        </div>
      </section>

      {few ? (
        <p className="note">探している人が3人未満のため、くわしい数字は表示しません。</p>
      ) : (
        <>
          <dl className="kv-list">
            <div className="kv">
              <dt>よく希望される状態</dt>
              <dd>{g.conditionMin != null ? `${conditionLabels[g.conditionMin]}${g.conditionMin > 1 ? ' 以上' : ''}` : '—'}</dd>
            </div>
            <div className="kv">
              <dt>前の週からの伸び</dt>
              <dd>{growth ? <span className={`trend ${growth.cls}`}>{growth.text}</span> : '—'}</dd>
            </div>
          </dl>
          {g.materialBreakdown.length > 0 && (
            <div className="dist">
              <span className="flabel">素材の内訳（ランキングは素材で分けずに数えます）</span>
              {g.materialBreakdown.map((m) => (
                <div key={m.code} className={`bar-row${m.code === 'none' ? ' nospec' : ''}`}>
                  <span>{m.nameJa}</span>
                  <span className="bar" aria-hidden="true">
                    <i style={{ width: `${Math.min(100, Math.round((m.peopleCount / (g.peopleCount ?? 1)) * 100))}%` }} />
                  </span>
                  <span>{m.peopleCount}人</span>
                </div>
              ))}
              <p className="note">1人が複数の素材を選ぶこともあるので、合計は人数より多くなることがあります。</p>
            </div>
          )}
        </>
      )}

      <p className="note">🔒 売り手に見えるのは人数と予算の目安だけです。誰が探しているかはわかりません。</p>

      <div className="cta-bar col">
        <Link to={sellPath(g)} className="btn primary block">
          この条件で出品する
        </Link>
        <Link
          to={`/search?${new URLSearchParams({
            category: g.category.code,
            ...(g.color ? { color: g.color.code } : {}),
            ...(g.heightBucket != null ? { height: String(g.heightBucket) } : {}),
            ...(g.genderTarget === 'mens' || g.genderTarget === 'womens' ? { gender: g.genderTarget } : {}),
          })}`}
          className="btn secondary block"
        >
          この条件の出品を見る
        </Link>
      </div>
    </main>
  )
}
