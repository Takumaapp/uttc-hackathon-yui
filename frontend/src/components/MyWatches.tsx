// マイページの「見張っている服」（GET /api/users/me/watches）。需要チェックで「売りどきが来たら知らせて」を押した服。
// 写真・条件・いま探している人（3 人未満は「少数」）・▲ 増えているか・やめるボタン。服を押すと、写真と条件のまま出品へ進める（/check/watch/{id}）。
// 見張りがなければ、区切りごと出さない（読み込みに失敗したときも、ほかの欄の邪魔をしない）。
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { fetchWatches, removeWatch, type Watch } from '../lib/watch'
import { showToast } from '../lib/toast'
import { trendMark } from '../lib/trend'
import { CondText } from './CondText'
import { FlameIcon } from './Icons'


export function MyWatches() {
  const [items, setItems] = useState<Watch[] | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)

  useEffect(() => {
    let alive = true
    fetchWatches().then(
      (w) => alive && setItems(w),
      () => alive && setItems([]),
    )
    return () => {
      alive = false
    }
  }, [])

  async function remove(w: Watch) {
    setBusyId(w.id)
    try {
      await removeWatch(w.id)
      setItems((prev) => (prev ?? []).filter((x) => x.id !== w.id))
      showToast('見張りをやめました')
    } catch (err) {
      showToast(err instanceof Error ? err.message : 'やめられませんでした。')
    } finally {
      setBusyId(null)
    }
  }

  if (!items || items.length === 0) return null

  return (
    <section className="stack" aria-label="見張っている服">
      <div className="sec-row">
        <h2 className="sec-h">見張っている服</h2>
        <Link to="/check" className="sec-link">
          撮ってチェック
        </Link>
      </div>
      <p className="sec-sub">探している人が増えたら知らせます（1日1件まで）。</p>
      <ul className="bought-list">
        {items.map((w) => (
          <li key={w.id} className="bought-card watch-card">
            <Link to={`/check/watch/${w.id}`} className="bought-thumb" aria-label={`${w.conditionLabel}の需要チェック`}>
              {w.photoUrl ? <img src={w.photoUrl} alt="" loading="lazy" /> : <span className="bought-noimg">写真なし</span>}
            </Link>
            <div className="bought-main">
              <p className="bought-title"><CondText text={w.conditionLabel} /></p>
              <p className="watch-now">
                <FlameIcon size={14} />
                <span>いま探している人</span>
                <b className={`watch-n${w.peopleLabel === '少数' || !w.peopleLabel ? ' few' : ''}`}>{w.peopleLabel ?? 'まだいません'}</b>
                {w.justStarted && <span className="watch-trend flat">見張り始めたばかり</span>}
                {w.trend && <span className={`watch-trend ${w.trend}`}>{trendMark[w.trend]}</span>}
              </p>
              <div className="watch-actions">
                <Link to={`/check/watch/${w.id}`} className="btn primary sm">
                  出品する
                </Link>
                <button type="button" className="btn ghost sm" disabled={busyId === w.id} onClick={() => void remove(w)}>
                  見張りをやめる
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}
