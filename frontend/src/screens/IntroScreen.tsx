// 初回のご案内：ログインの前に出す 3 枚のスライド（横にスワイプ）。
// 絵は CSS とアプリのアイコンで描く。1 枚目だけ、デモの写真（Unsplash、backend/db/seed/demo/CREDITS.md）を 1 枚使う
// （灰色の四角のままだと、デモの机で最初に見る画面が未完成に見えた。2026-12-04）。
import { useRef, useState, type ReactNode } from 'react'
import { BoxIcon, ChatIcon, FlameIcon, PersonIcon, TagIcon } from '../components/Icons'
import { CondText } from '../components/CondText'
import { Wordmark } from '../components/Logo'
import { useGuestSignIn } from '../lib/guest'
import introJacket from '../assets/intro-jacket.jpg'

type Slide = { title: string; body: string; art: ReactNode }

const slides: Slide[] = [
  {
    title: '誰が探しているかが見える',
    body: '買いたい人の検索を、名前を伏せて集めます。売れる服が、出品する前にわかります。',
    art: (
      <div className="intro-art" aria-hidden="true">
        <div className="intro-card">
          <div className="intro-photo">
            <img src={introJacket} alt="" width={420} height={560} />
            <span className="intro-demand">
              <FlameIcon size={14} />
              探している人 12人
            </span>
          </div>
          <p className="intro-line"><CondText text="ブラック／ジャケット／170cm前後／メンズ" /></p>
          <div className="intro-people">
            <PersonIcon size={18} />
            <PersonIcon size={18} />
            <PersonIcon size={18} />
            <PersonIcon size={18} />
            <span>+8</span>
          </div>
        </div>
      </div>
    ),
  },
  {
    title: '探している人に届けて、その場で売れる',
    body: '探している人へ、ワンタップでオファー。価格の相談もメッセージ内でできて、決まればそのまま購入です。',
    art: (
      <div className="intro-art" aria-hidden="true">
        <div className="intro-chat">
          <p className="intro-bubble hot">
            <ChatIcon size={14} />
            探しているあなたへ　¥4,200
          </p>
          <p className="intro-bubble me">¥3,800 でどうですか？</p>
          <p className="intro-bubble ok">
            <TagIcon size={14} />
            承認しました ¥3,800
          </p>
        </div>
      </div>
    ),
  },
  {
    title: '売れたお金で、次の服を',
    body: '売れた代金は「売上金」としてたまり、そのまま次の買い物に使えます。手放した服が、次の1着になります。',
    art: (
      <div className="intro-art" aria-hidden="true">
        <div className="intro-money">
          <div className="intro-balance">
            <span>売上金</span>
            <strong>¥12,800</strong>
          </div>
          <span className="intro-arrow">→</span>
          <div className="intro-next">
            <BoxIcon size={26} />
            <span>次の服</span>
          </div>
        </div>
      </div>
    ),
  },
]

export function IntroScreen({ onDone }: { onDone: () => void }) {
  const [index, setIndex] = useState(0)
  const track = useRef<HTMLDivElement>(null)
  const guest = useGuestSignIn()
  const last = slides.length - 1

  function onScroll() {
    const el = track.current
    if (!el || el.clientWidth === 0) return
    setIndex(Math.round(el.scrollLeft / el.clientWidth))
  }

  function goTo(i: number) {
    const el = track.current
    if (!el) return
    el.scrollTo({ left: i * el.clientWidth, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }

  return (
    <main className="screen intro">
      <div className="intro-top">
        <Wordmark size={28} subtitle={false} />
        <button type="button" className="btn ghost intro-skip" onClick={onDone}>
          スキップ
        </button>
      </div>

      <div
        className="intro-track"
        ref={track}
        onScroll={onScroll}
        role="region"
        aria-roledescription="スライド"
        aria-label="はじめに"
        tabIndex={0}
      >
        {slides.map((s, i) => (
          <section className="intro-slide" key={s.title} aria-label={`${i + 1} / ${slides.length}`}>
            {s.art}
            <h1 className="intro-title">{s.title}</h1>
            <p className="intro-body">{s.body}</p>
          </section>
        ))}
      </div>

      <div className="intro-dots" role="group" aria-label="スライドの位置">
        {slides.map((s, i) => (
          <button
            key={s.title}
            type="button"
            className="intro-dot"
            aria-label={`${i + 1}枚目へ`}
            aria-current={i === index ? 'true' : undefined}
            onClick={() => goTo(i)}
          />
        ))}
      </div>

      <div className="intro-actions stack">
        {index === last ? (
          <>
            <button type="button" className="btn primary block" onClick={() => void guest.start()} disabled={guest.busy}>
              {guest.busy ? '準備しています…' : 'ゲストで試す'}
            </button>
            <button type="button" className="btn secondary block" onClick={onDone} disabled={guest.busy}>
              ログイン／登録
            </button>
            {guest.error && (
              <p className="error" role="alert">
                {guest.error}
              </p>
            )}
          </>
        ) : (
          <button type="button" className="btn primary block" onClick={() => goTo(index + 1)}>
            次へ
          </button>
        )}
      </div>
    </main>
  )
}
