import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import { lazy, Suspense } from 'react'
import App from './App'

const GuestApp = lazy(() => import('./pages/guest'))
const guest = location.pathname.startsWith('/guest')
import { ErrorBoundary } from './components/ui'
import { startI18n } from './lib/i18n'

const theme = localStorage.getItem('aspectra-theme')
document.documentElement.classList.toggle('dark', theme !== 'light')

const render = () =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <ErrorBoundary onClose={() => location.reload()} closeLabel="Neu laden">
        {guest ? <Suspense fallback={null}><GuestApp /></Suspense> : <App />}
      </ErrorBoundary>
    </StrictMode>,
  )

const ready = startI18n().catch(() => {})
if (import.meta.env.VITE_DEMO === '1') Promise.all([import('./demo/demo'), ready]).then(render)
else ready.then(render)
