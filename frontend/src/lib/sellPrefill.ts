// 出品の入口（＋出品・ホットの「この条件で出品する」）から、出品フォームに先に入れておく値を URL のクエリで渡す。
import type { ItemPrefill } from '../components/ItemForm'
import type { GenderTarget } from './types'

/** URL のクエリ（category・color・gender・height）を出品フォームの初めの値にする。何もなければ undefined */
export function prefillFrom(sp: URLSearchParams): ItemPrefill | undefined {
  const p: ItemPrefill = {}
  const category = sp.get('category')
  const color = sp.get('color')
  const gender = sp.get('gender')
  const height = Number(sp.get('height'))
  if (category) p.categoryCode = category
  if (color) p.colorCode = color
  if (gender === 'mens' || gender === 'womens' || gender === 'unisex') p.genderTarget = gender as GenderTarget
  // 身長は「170cm前後」（5cm 刻みのまとまり）なので、合う身長の幅は前後 5cm にしておく（あとで直せる）
  if (Number.isInteger(height) && height >= 105 && height <= 225) p.fitHeight = { min: height - 5, max: height + 5 }
  return Object.keys(p).length > 0 ? p : undefined
}
