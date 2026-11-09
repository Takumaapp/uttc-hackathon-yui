// WantLink のロゴ：紺の角丸の四角に、白い L（グラフの軸）と、その上を右あがりに走る緑の W。
// 先に W（Want）、次に L（Link）が目に入るように、W を上・太め、L を下・細めにしている。
// 緑は「需要」の色。ことばといっしょに置くときは aria-hidden にする。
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
      <path d="M9.5 12 L9.5 30.5 L31 30.5" fill="none" stroke="#FFFFFF" strokeWidth="3.2" strokeLinecap="round" strokeLinejoin="round" />
      <path d="M14 8.5 L18.5 21.5 L23 14 L27 21.5 L31 6.5" fill="none" stroke="#3DDC97" strokeWidth="3.5" strokeLinecap="round" strokeLinejoin="round" />
      <circle cx="31" cy="6.5" r="3" fill="#3DDC97" />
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
