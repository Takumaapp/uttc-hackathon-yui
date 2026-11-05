// 「ライブ」の小さな点：WebSocket がつながっていて、数字が自動で変わるときだけ出す。
export function LiveDot() {
  return (
    <span className="live-dot" title="いま探している人の数を自動で更新しています">
      <i aria-hidden="true" />
      ライブ
    </span>
  )
}
