import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App'
import { ErrorBoundary } from './components/ui'

const theme = localStorage.getItem('aspectra-theme')
document.documentElement.classList.toggle('dark', theme !== 'light')

const render = () =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <ErrorBoundary onClose={() => location.reload()} closeLabel="Neu laden">
        <App />
      </ErrorBoundary>
    </StrictMode>,
  )

if (import.meta.env.VITE_DEMO === '1') import('./demo/demo').then(render)
else render()
