import { AnimatePresence, motion } from 'framer-motion'
import { useCallback, useEffect, useState } from 'react'
import { get, post, setUnauthorizedHandler, type User } from './lib/api'
import { startLive, stopLive } from './lib/live'
import { Shell } from './components/Shell'
import { Button, ErrorNote, Input, Spinner } from './components/ui'
import { Logo } from './components/Logo'
import { Wallpaper } from './components/wallpaper/Wallpaper'
import { loadPrefs } from './lib/prefs'
import { AskHost } from './components/Ask'
import { loadAccess } from './lib/access'
import { passkeyLogin, passkeysSupported } from './lib/webauthn'
import { KeyRound } from 'lucide-react'

type Phase = { kind: 'loading' } | { kind: 'setup'; hostname: string } | { kind: 'login' } | { kind: 'ready'; user: User } | { kind: 'offline' }

export default function App() {
  const [phase, setPhase] = useState<Phase>({ kind: 'loading' })

  const boot = useCallback(async () => {
    try {
      const s = await get<{ needsSetup: boolean; hostname: string }>('/setup')
      if (s.needsSetup) return setPhase({ kind: 'setup', hostname: s.hostname })
      try {
        const user = await get<User>('/auth/me')
        setPhase({ kind: 'ready', user })
      } catch {
        setPhase({ kind: 'login' })
      }
    } catch {
      setPhase({ kind: 'offline' })
    }
  }, [])

  useEffect(() => {
    boot()
    setUnauthorizedHandler(() => setPhase({ kind: 'login' }))
  }, [boot])

  useEffect(() => {
    if (phase.kind === 'ready') { startLive(); loadPrefs(); loadAccess() }
    else stopLive()
  }, [phase.kind])

  return (
    <>
      <Wallpaper authed={phase.kind === 'ready'} />
      <div className="relative z-10 h-full">
        <AnimatePresence mode="wait">
          {phase.kind === 'loading' && (
            <motion.div key="l" className="grid h-full place-items-center" exit={{ opacity: 0 }}><Spinner /></motion.div>
          )}
          {phase.kind === 'offline' && (
            <AuthCard key="o" title="Server nicht erreichbar" subtitle="aspectraOS antwortet gerade nicht. Startet das System vielleicht neu?">
              <Button variant="primary" className="w-full" onClick={boot}>Erneut versuchen</Button>
            </AuthCard>
          )}
          {phase.kind === 'setup' && <Setup key="s" hostname={phase.hostname} onDone={(user) => setPhase({ kind: 'ready', user })} />}
          {phase.kind === 'login' && <Login key="li" onDone={(user) => setPhase({ kind: 'ready', user })} />}
          {phase.kind === 'ready' && (
            <motion.div key="r" className="h-full" initial={{ opacity: 0, scale: 1.02 }} animate={{ opacity: 1, scale: 1 }} transition={{ duration: 0.5, ease: [0.2, 0.8, 0.2, 1] }}>
              <Shell user={phase.user} onLogout={async () => { await post('/auth/logout').catch(() => {}); setPhase({ kind: 'login' }) }} onUserChange={(user) => setPhase({ kind: 'ready', user })} />
            </motion.div>
          )}
        </AnimatePresence>
      </div>
      <AskHost />
    </>
  )
}

function AuthCard({ title, subtitle, children }: { title: string; subtitle: string; children: React.ReactNode }) {
  return (
    <motion.div className="grid min-h-full place-items-center p-5"
      initial={{ opacity: 0, y: 16 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -10 }} transition={{ type: 'spring', stiffness: 260, damping: 30 }}>
      <div className="glass shadow-float w-full max-w-[400px] rounded-[28px] p-7 sm:p-8">
        <div className="mb-7 flex flex-col items-center text-center">
          <Logo className="mb-5 size-14" />
          <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
          <p className="mt-1.5 text-sm text-muted">{subtitle}</p>
        </div>
        {children}
      </div>
    </motion.div>
  )
}

function Login({ onDone }: { onDone: (u: User) => void }) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [challenge, setChallenge] = useState('')
  const [code, setCode] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  if (challenge) return (
    <AuthCard title="Bestätigungscode" subtitle="Gib den 6-stelligen Code aus deiner Authenticator-App ein – oder einen deiner Wiederherstellungscodes.">
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { onDone(await post<User>('/auth/totp', { token: challenge, code })) } catch (e) { setErr((e as Error).message); if ((e as Error).message.includes('abgelaufen')) setChallenge('') } finally { setBusy(false) }
      }}>
        <Input placeholder="123 456" inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} autoFocus className="text-center text-xl tracking-[0.3em]" />
        <ErrorNote>{err}</ErrorNote>
        <Button variant="primary" className="mt-2 h-11 w-full" loading={busy} disabled={code.replace(/\s/g, '').length < 6}>Bestätigen</Button>
        <button type="button" className="w-full text-center text-xs text-muted" onClick={() => { setChallenge(''); setCode(''); setErr('') }}>Zurück</button>
      </form>
    </AuthCard>
  )
  return (
    <AuthCard title="Willkommen zurück" subtitle="Melde dich bei aspectraOS an">
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try {
          const r = await post<User | { need: 'totp'; token: string }>('/auth/login', { username, password })
          if ('need' in r) { setChallenge(r.token); setCode('') } else onDone(r)
        } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>
        <Input placeholder="Benutzername" autoComplete="username webauthn" value={username} onChange={(e) => setUsername(e.target.value)} autoFocus />
        <Input placeholder="Passwort" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        <ErrorNote>{err}</ErrorNote>
        <Button variant="primary" className="mt-2 h-11 w-full" loading={busy} disabled={!username || !password}>Anmelden</Button>
        {passkeysSupported() && (
          <Button type="button" variant="ghost" className="h-11 w-full" onClick={async () => {
            setErr('')
            try { onDone(await passkeyLogin()) } catch (e) { setErr((e as Error).message) }
          }}><KeyRound className="size-4" />Mit Passkey anmelden</Button>
        )}
      </form>
    </AuthCard>
  )
}

function Setup({ hostname, onDone }: { hostname: string; onDone: (u: User) => void }) {
  const [step, setStep] = useState(0)
  const [displayName, setDisplayName] = useState('')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  if (step === 0)
    return (
      <AuthCard title="Willkommen bei aspectraOS" subtitle={`Dein Home-Server „${hostname}“ ist bereit für die Einrichtung.`}>
        <Button variant="primary" className="h-11 w-full" onClick={() => setStep(1)}>Einrichtung starten</Button>
      </AuthCard>
    )
  const mismatch = confirm !== '' && confirm !== password
  return (
    <AuthCard title="Administratorkonto" subtitle="Mit diesem Konto verwaltest du Apps, Docker und das System.">
      <form className="space-y-3" onSubmit={async (e) => {
        e.preventDefault(); setBusy(true); setErr('')
        try { onDone(await post<User>('/setup', { username, displayName, password })) } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
      }}>
        <Input placeholder="Dein Name" value={displayName} onChange={(e) => {
          setDisplayName(e.target.value)
          if (!username || username === slug(displayName)) setUsername(slug(e.target.value))
        }} autoFocus />
        <Input placeholder="Benutzername" autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value.toLowerCase())} />
        <Input placeholder="Passwort (mind. 10 Zeichen)" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
        <Input placeholder="Passwort wiederholen" type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
        {mismatch && <p className="text-xs text-red-400">Passwörter stimmen nicht überein</p>}
        <ErrorNote>{err}</ErrorNote>
        <Button variant="primary" className="mt-2 h-11 w-full" loading={busy} disabled={!username || password.length < 10 || password !== confirm}>Konto erstellen</Button>
      </form>
    </AuthCard>
  )
}

function slug(s: string) {
  return s.toLowerCase().normalize('NFKD').replace(/[̀-ͯ]/g, '').replace(/[^a-z0-9._-]+/g, '').slice(0, 32)
}
