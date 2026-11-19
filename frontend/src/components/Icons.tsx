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

/** お知らせのベル（試作 docs/wireframe の bell と同じ形） */
export function BellIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M6 16.5V11a6 6 0 0 1 12 0v5.5l1.5 1.5h-15z" />
      <path d="M10 20.5a2 2 0 0 0 4 0" />
    </Svg>
  )
}

/** 公開の質問・コメント（吹き出し） */
export function ChatIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M5 5h14a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-8l-4.5 3.5V16H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z" />
    </Svg>
  )
}

/** メッセージ（DM。封筒） */
export function MailIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <rect x="3.5" y="5.5" width="17" height="13" rx="1.5" />
      <path d="m4 7 8 6 8-6" />
    </Svg>
  )
}

/** 取引（箱） */
export function BoxIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M4 7.5 12 4l8 3.5v9L12 20l-8-3.5z" />
      <path d="M4 7.5 12 11l8-3.5M12 11v9" />
    </Svg>
  )
}

/** 評価（星） */
export function StarIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="m12 4 2.4 5 5.4.7-4 3.8 1 5.4L12 16.3 7.2 18.9l1-5.4-4-3.8 5.4-.7z" />
    </Svg>
  )
}

/** 値下げ（値札） */
export function TagIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M4 12.6V5a1 1 0 0 1 1-1h7.6l7.7 7.7a1 1 0 0 1 0 1.4l-6.9 6.9a1 1 0 0 1-1.4 0z" />
      <circle cx="8.5" cy="8.5" r="1.4" />
    </Svg>
  )
}

/** きらり（塗りつぶし。「あなたが持っていそうな物」の案内などに） */
export function SparkleIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path
        fill="currentColor"
        stroke="none"
        d="M12 2.5l2 5.6 5.6 2-5.6 2-2 5.6-2-5.6-5.6-2 5.6-2zM19 15l.9 2.1 2.1.9-2.1.9L19 21l-.9-2.1-2.1-.9 2.1-.9z"
      />
    </Svg>
  )
}

/** 鍵（見えない・守られている、の合図） */
export function LockIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M6.5 11h11v9h-11zM8.5 11V8a3.5 3.5 0 0 1 7 0v3" />
    </Svg>
  )
}

export function MicIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <rect x="9" y="3" width="6" height="11" rx="3" />
      <path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21M8.5 21h7" />
    </Svg>
  )
}

// 写真で出品（カメラ）
export function CameraIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M4 8.5A1.5 1.5 0 0 1 5.5 7h2.2l1.3-2h6l1.3 2h2.2A1.5 1.5 0 0 1 20 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 17.5z" />
      <circle cx="12" cy="13" r="3.4" />
    </Svg>
  )
}

// 動画でしゃべって出品（ビデオカメラ）
export function VideoIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <rect x="3.5" y="6.5" width="12.5" height="11" rx="2" />
      <path d="m16 10.5 4.5-2.5v8L16 13.5" />
    </Svg>
  )
}

/** 右向きの矢印（›）。文字の「>」の代わり */
export function ChevronRightIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="m9 6 6 6-6 6" />
    </Svg>
  )
}

/** 棒グラフ（データ分析・出品の分析） */
export function ChartIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M4 20h16" />
      <path d="M7 16v-4M12 16V7M17 16v-7" />
    </Svg>
  )
}

/** 上向きの矢印（質問・コメント・メッセージを送る） */
export function SendIcon({ size }: { size?: number }) {
  return (
    <Svg size={size}>
      <path d="M12 19V5" />
      <path d="m6 11 6-6 6 6" />
    </Svg>
  )
}
