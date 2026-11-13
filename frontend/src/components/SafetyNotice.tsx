// AI の出品チェック（POST /ai/listing-drafts/... の draft.safety）の表示。
// caution は黄色（出品はできる）、block は赤（出品ボタンを止める）。ok・なしのときは何も出さない。
import type { AISafety, AISafetyReason } from '../lib/types'

/** 注意（caution）のときの文 */
const cautionText: Record<AISafetyReason, string> = {
  counterfeit_suspected: 'ブランドのタグやロゴが読み取りにくいため、偽物と疑われることがあります。本物とわかる写真（タグ・購入証明）を足してください。',
  used_underwear: '使用済みの下着・水着は出品できません。',
  not_clothing: 'このアプリで出品できるのは、服と靴だけです。',
  weapon_or_dangerous: '刃物などの危険物は出品できません。',
  personal_info_visible: '写真に名前や住所が写っているかもしれません。見えないように撮り直してください。',
  adult_content: '成人向けの商品は出品できません。',
  other: '写真の内容に気になる点があります。出品の前にもう一度確認してください。',
}

/** 出品できない（block）のときの文 */
const blockText: Record<AISafetyReason, string> = {
  ...cautionText,
  counterfeit_suspected: 'ブランド品の偽物と思われるため、出品できません。',
}

export default function SafetyNotice({ safety, compact = false }: { safety: AISafety | null | undefined; compact?: boolean }) {
  if (!safety || safety.level === 'ok') return null
  const block = safety.level === 'block'
  const texts = safety.reasons.map((r) => (block ? blockText[r] : cautionText[r])).filter(Boolean)
  if (texts.length === 0) texts.push(cautionText.other)

  // 需要チェック（出品しない画面）では、小さな 1 行だけにする
  if (compact) {
    return (
      <p className="safety-line" role="status">
        <b>AIの確認</b>
        {texts[0]}
      </p>
    )
  }
  return (
    <div className={`ai-banner safety ${block ? 'warn' : 'caution'}`} role={block ? 'alert' : 'status'}>
      <span className="ai-tag">AI</span>
      <div>
        <b>{block ? 'この写真では出品できません' : 'AIの確認：出品前にご確認ください'}</b>
        {texts.length === 1 ? (
          <span>{texts[0]}</span>
        ) : (
          <ul>
            {texts.map((t) => (
              <li key={t}>{t}</li>
            ))}
          </ul>
        )}
        {safety.note && <span className="safety-note">AIのコメント：{safety.note}</span>}
        {block && <span>写真を差しかえて、「AIにもう一度下書きしてもらう」を押すと、もう一度確認できます。</span>}
      </div>
    </div>
  )
}
