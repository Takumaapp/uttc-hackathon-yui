import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import { BrowserRouter } from 'react-router-dom'
import App from './App.tsx'
import { DeskAside } from './components/DeskAside'
import { AuthProvider } from './auth/AuthProvider.tsx'
import { fitPhoneFrame } from './lib/phoneFrame'

fitPhoneFrame()

// .app-scroll：パソコンではスマホの枠の中でスクロールする箱（lib/phoneFrame.ts）。スマホでは何もしない
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AuthProvider>
      <BrowserRouter>
        <div className="app-scroll">
          <App />
        </div>
        <DeskAside />
      </BrowserRouter>
    </AuthProvider>
  </StrictMode>,
)
