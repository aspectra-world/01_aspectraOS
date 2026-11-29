import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App'

const theme = localStorage.getItem('aspectra-theme')
document.documentElement.classList.toggle('dark', theme !== 'light')

const render = () =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )

if (import.meta.env.VITE_DEMO === '1') import('./demo/demo').then(render)
else render()
