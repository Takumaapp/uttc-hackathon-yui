// 線で描いたアイコン（下のタブなど）。どれも 24×24・線の太さ 1.8 で、文字の色（currentColor）を使う。
import type { ReactNode } from 'react'

function Svg({ size = 22, children }: { size?: number; children: ReactNode }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {children}
    </svg>
  )
}

export function HomeIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M4 10.5 12 4l8 6.5V19a1 1 0 0 1-1 1h-4.5v-5.5h-5V20H5a1 1 0 0 1-1-1z" />
    </Svg>
  )
}

export function SearchIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <circle cx="11" cy="11" r="6.5" />
      <path d="m16 16 4 4" />
    </Svg>
  )
}

export function PlusIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M12 5v14M5 12h14" />
    </Svg>
  )
}

/** ホット（いま探されているジャンル）の炎 */
export function FlameIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M12 21c-3.9 0-6.5-2.6-6.5-6.2 0-3.3 2.3-5.3 3.6-7.4.4 1.6 1.3 2.7 2.4 3.2C11.3 7.6 12.6 5 15 3c.2 3 1.6 4.6 2.6 6.2.6 1.1.9 2.3.9 3.6C18.5 18.4 15.9 21 12 21z" />
      <path d="M12 21c-1.7 0-2.8-1.2-2.8-2.8 0-1.7 1.5-2.8 2.3-4.4.9 1.4 3.3 2.4 3.3 4.4 0 1.6-1.1 2.8-2.8 2.8z" />
    </Svg>
  )
}

/** マイページ（人のシルエット） */
export function PersonIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <circle cx="12" cy="8" r="3.8" />
      <path d="M4.5 20.5c.6-3.9 3.7-6.2 7.5-6.2s6.9 2.3 7.5 6.2" />
    </Svg>
  )
}
