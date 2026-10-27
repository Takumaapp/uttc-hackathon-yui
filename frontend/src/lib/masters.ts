// カテゴリ・色・素材の選択肢（GET /api/categories・/colors・/materials）。
// マスタはめったに変わらないので、1 回読んだらアプリを開いているあいだ覚えておく。
import { useEffect, useState } from 'react'
import { api } from './api'
import type { Category, CodeName, Color } from './types'

export type Masters = { categories: Category[]; colors: Color[]; materials: CodeName[] }

let cache: Promise<Masters> | null = null

function loadMasters(): Promise<Masters> {
  if (!cache) {
    cache = Promise.all([
      api<{ categories: Category[] }>('GET', '/categories'),
      api<{ colors: Color[] }>('GET', '/colors'),
      api<{ materials: CodeName[] }>('GET', '/materials'),
    ]).then(([c, col, m]) => ({ categories: c.categories, colors: col.colors, materials: m.materials }))
    // 失敗したら覚えず、次にもう一度読み直す
    cache.catch(() => {
      cache = null
    })
  }
  return cache
}

/** マスタを読む。読み込み中は masters が null */
export function useMasters(): { masters: Masters | null; error: string | null } {
  const [masters, setMasters] = useState<Masters | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    let alive = true
    loadMasters().then(
      (m) => alive && setMasters(m),
      (e: unknown) => alive && setError(e instanceof Error ? e.message : '選択肢を読み込めませんでした。'),
    )
    return () => {
      alive = false
    }
  }, [])
  return { masters, error }
}
