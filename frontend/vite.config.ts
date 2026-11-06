import react from '@vitejs/plugin-react'
import { defineConfig, loadEnv, type Plugin } from 'vite'

// API のサーバーへの接続を、ページを開いてすぐ始めておく（<link rel="preconnect">）。
// 本番の API の場所（VITE_API_BASE_URL）はビルドのときに分かるので、ここで index.html に差し込む。
// 同じ場所（空）や自分の端末向け（localhost）のときは何も足さない。
function preconnectApi(apiBase: string | undefined): Plugin {
  return {
    name: 'preconnect-api',
    transformIndexHtml() {
      if (!apiBase) return
      let origin: string
      try {
        origin = new URL(apiBase).origin
      } catch {
        return
      }
      if (/\/\/(localhost|127\.0\.0\.1)/.test(origin)) return
      return [{ tag: 'link', attrs: { rel: 'preconnect', href: origin, crossorigin: '' }, injectTo: 'head-prepend' }]
    },
  }
}

// https://vite.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'VITE_')
  return {
    plugins: [react(), preconnectApi(env.VITE_API_BASE_URL)],
    build: {
      rolldownOptions: {
        output: {
          // 変わらない部品（React 一式・Firebase）は別のファイルにして、アプリを直しても読み込み直さなくてよいようにする
          codeSplitting: {
            groups: [
              { name: 'firebase', test: /node_modules\/(@firebase|firebase)\//, priority: 20 },
              { name: 'react', test: /node_modules\/(react|react-dom|react-router|react-router-dom|scheduler)\//, priority: 10 },
            ],
          },
        },
      },
    },
  }
})
