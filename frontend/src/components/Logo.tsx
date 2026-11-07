// WantLink のロゴ：紺の角丸の四角に、買う人と売る人（2 つの点）を右あがりの線でつないだ印。
// 線と点の緑は「需要」の色。ことばといっしょに置くときは aria-hidden にする。
export function Logo({ size = 40, label = false }: { size?: number; label?: boolean }) {
  return (
    <svg
      className="wl-logo"
      width={size}
      height={size}
      viewBox="0 0 40 40"
      role={label ? 'img' : undefined}
      aria-label={label ? 'WantLink' : undefined}
      aria-hidden={label ? undefined : true}
      focusable="false"
    >
      <rect width="40" height="40" rx="11" fill="#13203F" />
      <path d="M9 27 L17 19 L23 24 L31 13" fill="none" stroke="#3DDC97" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx="9" cy="27" r="3.4" fill="#FFFFFF" />
      <circle cx="31" cy="13" r="3.4" fill="#3DDC97" />
    </svg>
  )
}

// 名前の入った見出し：ロゴ + 「WantLink」 + 小さく「需要が見えるフリマ」
export function Wordmark({ size = 36, subtitle = true, stacked = false }: { size?: number; subtitle?: boolean; stacked?: boolean }) {
  return (
    <span className={stacked ? 'wl-mark stacked' : 'wl-mark'}>
      <Logo size={size} />
      <span className="wl-text">
        <span className="wl-name">WantLink</span>
        {subtitle && <span className="wl-sub">需要が見えるフリマ</span>}
      </span>
    </span>
  )
}
