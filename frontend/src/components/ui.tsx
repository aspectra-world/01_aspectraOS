import { AnimatePresence, motion } from 'framer-motion'
import { AlertTriangle, Check, Loader2, X } from 'lucide-react'
import { createPortal } from 'react-dom'
import { Component, useEffect, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'

export function cx(...c: (string | false | null | undefined)[]) {
  return c.filter(Boolean).join(' ')
}

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'
export function Button({ variant = 'secondary', loading, className, children, size = 'md', ...p }:
  ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; loading?: boolean; size?: 'sm' | 'md' }) {
  const v = {
    // aspectra kit: main button filled with the accent, secondary dark with a light edge; hover lights the edge
    primary: 'bg-[var(--color-accent)] text-white shadow-[inset_0_1px_0_rgb(255_255_255/0.25)] hover:shadow-[0_0_0_3px_color-mix(in_srgb,var(--color-accent)_35%,transparent)]',
    secondary: 'bg-chip shadow-[inset_0_0_0_1px_var(--line),inset_0_1px_0_rgb(255_255_255/0.06)] hover:shadow-[inset_0_0_0_1px_color-mix(in_srgb,var(--color-accent)_55%,transparent)]',
    ghost: 'hover:bg-chip',
    danger: 'bg-red-500/90 text-white hover:shadow-[0_0_0_3px_rgb(239_68_68/0.3)]',
  }[variant]
  return (
    <button
      {...p}
      disabled={p.disabled || loading}
      className={cx(
        'inline-flex items-center justify-center gap-2 rounded-xl font-medium transition active:scale-[0.97] disabled:opacity-45 disabled:pointer-events-none select-none whitespace-nowrap',
        size === 'sm' ? 'h-8 px-3 text-[13px]' : 'h-10 px-4 text-sm',
        v, className,
      )}
    >
      {loading && <Loader2 className="size-4 animate-spin" />}
      {children}
    </button>
  )
}

export function Input({ label, hint, className, ...p }: InputHTMLAttributes<HTMLInputElement> & { label?: string; hint?: string }) {
  return (
    <label className="block">
      {label && <span className="mb-1.5 block text-[13px] font-medium text-muted">{label}</span>}
      <input
        {...p}
        className={cx('h-11 w-full rounded-xl border border-line bg-chip px-3.5 text-[15px] outline-none transition placeholder:text-muted/70 focus:border-[var(--color-accent)] focus:bg-transparent', className)}
      />
      {hint && <span className="mt-1 block text-xs text-muted">{hint}</span>}
    </label>
  )
}

export function Toggle({ checked, onChange, disabled, label }: { checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; label?: string }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={cx('relative h-[26px] w-[44px] shrink-0 rounded-full transition disabled:opacity-40', checked ? 'bg-[var(--color-ok)]' : 'bg-[var(--line)]')}
    >
      <motion.span layout transition={{ type: 'spring', stiffness: 600, damping: 35 }}
        className={cx('absolute top-[3px] size-5 rounded-full bg-white shadow', checked ? 'right-[3px]' : 'left-[3px]')} />
    </button>
  )
}

export function Badge({ tone = 'neutral', children }: { tone?: 'neutral' | 'ok' | 'warn' | 'bad' | 'accent'; children: ReactNode }) {
  const t = {
    neutral: 'bg-chip text-muted',
    ok: 'bg-emerald-500/15 text-emerald-500 dark:text-emerald-300',
    warn: 'bg-amber-500/15 text-amber-600 dark:text-amber-300',
    bad: 'bg-red-500/15 text-red-600 dark:text-red-300',
    accent: 'bg-[var(--color-accent)]/15 text-[var(--color-accent)]',
  }[tone]
  return <span className={cx('inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11.5px] font-medium', t)}>{children}</span>
}

/** Section label in the aspectra style: mono, with an accent dot. */
export function Kicker({ children, className }: { children: ReactNode; className?: string }) {
  return <h2 className={cx('kicker', className)}>{children}</h2>
}

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cx('rounded-2xl border border-line bg-chip p-4', className)}>{children}</div>
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cx('size-5 animate-spin text-muted', className)} />
}

export function Empty({ icon, title, children }: { icon?: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 px-6 py-16 text-center">
      {icon && <div className="grid size-14 place-items-center rounded-2xl bg-chip text-muted">{icon}</div>}
      <div className="text-base font-semibold">{title}</div>
      {children && <div className="max-w-md text-sm text-muted">{children}</div>}
    </div>
  )
}

export function ErrorNote({ children }: { children: ReactNode }) {
  if (!children) return null
  return (
    <div className="flex items-start gap-2 rounded-xl bg-red-500/10 px-3 py-2.5 text-sm text-red-600 dark:text-red-300">
      <AlertTriangle className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 break-words">{children}</div>
    </div>
  )
}

export function Tabs<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: { id: T; label: string; count?: number }[] }) {
  return (
    <div className="scroll-thin flex gap-1 overflow-x-auto rounded-xl bg-chip p-1">
      {items.map((i) => (
        <button key={i.id} onClick={() => onChange(i.id)}
          className={cx('relative h-8 shrink-0 rounded-lg px-3 text-[13px] font-medium transition', value === i.id ? 'text-[var(--fg)]' : 'text-muted hover:text-[var(--fg)]')}>
          {value === i.id && <motion.span layoutId={`tab-${items.map((x) => x.id).join()}`} className="absolute inset-0 rounded-lg bg-[var(--glass-strong)] shadow-sm" transition={{ type: 'spring', stiffness: 500, damping: 40 }} />}
          <span className="relative">{i.label}{i.count !== undefined && <span className="ml-1.5 text-muted">{i.count}</span>}</span>
        </button>
      ))}
    </div>
  )
}

/** Centered modal dialog. */
export function Modal({ open, onClose, title, children, wide }: { open: boolean; onClose: () => void; title: string; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    if (!open) return
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [open, onClose])
  // Portal to <body>: the sheet that opens a modal is its own stacking context (z-40),
  // which would otherwise leave the dock (z-50) on top of the dialog's buttons.
  return createPortal(
    <AnimatePresence>
      {open && (
        <motion.div className="fixed inset-0 z-[80] grid place-items-center p-4" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
          <div className="absolute inset-0 bg-[rgb(5_6_13/0.72)]" onClick={onClose} />
          <motion.div role="dialog" aria-modal="true" aria-label={title}
            initial={{ scale: 0.96, y: 12, opacity: 0 }} animate={{ scale: 1, y: 0, opacity: 1 }} exit={{ scale: 0.97, y: 8, opacity: 0 }}
            transition={{ type: 'spring', stiffness: 420, damping: 34 }}
            className={cx('glass-strong shadow-float relative max-h-[88vh] w-full overflow-y-auto rounded-3xl p-6 scroll-thin', wide ? 'max-w-2xl' : 'max-w-md')}>
            <div className="mb-4 flex items-start justify-between gap-4">
              <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
              <button onClick={onClose} className="-m-1 rounded-lg p-1 text-muted hover:bg-chip" aria-label="Schließen"><X className="size-5" /></button>
            </div>
            {children}
          </motion.div>
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
  )
}

/**
 * Confirmation for dangerous actions. With `typeToConfirm` the user must type
 * that text (e.g. the container name) before the action is enabled.
 */
export function Confirm({ open, onClose, title, body, action, danger = true, typeToConfirm, onConfirm, children }: {
  open: boolean; onClose: () => void; title: string; body: ReactNode; action: string; danger?: boolean
  typeToConfirm?: string; onConfirm: () => Promise<unknown>; children?: ReactNode
}) {
  const [typed, setTyped] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  useEffect(() => { if (open) { setTyped(''); setErr(''); setBusy(false) } }, [open])
  const ready = !typeToConfirm || typed === typeToConfirm
  return (
    <Modal open={open} onClose={onClose} title={title}>
      <div className="space-y-4">
        <div className="text-sm leading-relaxed text-muted">{body}</div>
        {children}
        {typeToConfirm && (
          <Input label={`Zur Bestätigung „${typeToConfirm}“ eingeben`} value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus spellCheck={false} />
        )}
        <ErrorNote>{err}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button variant="ghost" onClick={onClose}>Abbrechen</Button>
          <Button variant={danger ? 'danger' : 'primary'} disabled={!ready} loading={busy}
            onClick={async () => {
              setBusy(true); setErr('')
              try { await onConfirm(); onClose() } catch (e) { setErr((e as Error).message) } finally { setBusy(false) }
            }}>
            {action}
          </Button>
        </div>
      </div>
    </Modal>
  )
}

export function Progress({ value, tone = 'accent' }: { value: number; tone?: 'accent' | 'ok' | 'warn' | 'bad' }) {
  const c = { accent: 'bg-[var(--color-accent)]', ok: 'bg-emerald-400', warn: 'bg-amber-400', bad: 'bg-red-400' }[tone]
  // the bar slides in from the left (transform only), so the rounded end keeps its shape
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--line)]">
      <motion.div className={cx('h-full w-full rounded-full', c)} initial={false} animate={{ x: `${Math.max(2, Math.min(100, value)) - 100}%` }} transition={{ duration: 0.4, ease: [0.2, 0.8, 0.2, 1] }} />
    </div>
  )
}

export function StatusDot({ state }: { state: string }) {
  const c = state === 'running' || state === 'healthy' || state === 'succeeded' ? 'bg-emerald-400'
    : state === 'error' || state === 'unhealthy' || state === 'failed' || state === 'dead' ? 'bg-red-400'
    : state === 'starting' || state === 'partial' || state === 'restarting' || state === 'running-job' ? 'bg-amber-400'
    : 'bg-zinc-400'
  return <span className={cx('inline-block size-2 shrink-0 rounded-full', c, state === 'running' && 'shadow-[0_0_0_3px_rgba(52,211,153,0.18)]')} />
}

export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 py-2.5 text-sm">
      <span className="shrink-0 text-muted">{label}</span>
      <span className="min-w-0 break-words text-right font-medium">{children}</span>
    </div>
  )
}

export function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-[15px] font-semibold tracking-tight">{title}</h3>
        {action}
      </div>
      {children}
    </section>
  )
}

export function SuccessIcon() {
  return <span className="grid size-5 place-items-center rounded-full bg-emerald-500/20 text-emerald-500"><Check className="size-3.5" /></span>
}

/**
 * Catches render errors of one area (e.g. an app sheet) so a bug there shows a
 * message instead of unmounting the whole interface. Reset by changing `key`.
 */
export class ErrorBoundary extends Component<{ children: ReactNode; onClose?: () => void; closeLabel?: string }, { error: Error | null }> {
  state = { error: null as Error | null }
  static getDerivedStateFromError(error: Error) { return { error } }
  componentDidCatch(error: Error) { console.error('[aspectraOS] UI-Fehler:', error) }
  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="mx-auto max-w-md py-10 text-center">
        <div className="mx-auto mb-4 grid size-14 place-items-center rounded-2xl bg-red-500/10 text-red-500"><AlertTriangle className="size-6" /></div>
        <h2 className="text-lg font-semibold tracking-tight">Hier ist etwas schiefgelaufen</h2>
        <p className="mt-1.5 text-sm text-muted">Dieser Bereich konnte nicht angezeigt werden. Der Rest von aspectraOS läuft normal weiter.</p>
        <p className="mt-3 break-words rounded-xl bg-chip px-3 py-2 font-mono text-xs text-muted">{this.state.error.message}</p>
        <div className="mt-5 flex justify-center gap-2">
          <Button onClick={() => this.setState({ error: null })}>Erneut versuchen</Button>
          {this.props.onClose && <Button variant="primary" onClick={this.props.onClose}>{this.props.closeLabel ?? 'Schließen'}</Button>}
        </div>
      </div>
    )
  }
}
