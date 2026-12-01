import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import { lazy, Suspense } from 'react'
import App from './App'

const GuestApp = lazy(() => import('./pages/guest'))
const guest = location.pathname.startsWith('/guest')
import { ErrorBoundary } from './components/ui'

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

if (import.meta.env.VITE_DEMO === '1') import('./demo/demo').then(render)
else render()
