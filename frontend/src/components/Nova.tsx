// Nova, the aspectra astronaut: one picture per pose, used for greetings,
// tips and empty states. The SVGs are separate files, so they do not grow the JS.
import celebrate from '../assets/nova/celebrate.svg'
import coffee from '../assets/nova/coffee.svg'
import point from '../assets/nova/point.svg'
import read from '../assets/nova/read.svg'
import sleep from '../assets/nova/sleep.svg'
import think from '../assets/nova/think.svg'
import wave from '../assets/nova/wave.svg'
import worried from '../assets/nova/worried.svg'
import type { ReactNode } from 'react'
import { cx } from './ui'

export const NOVA = { celebrate, coffee, point, read, sleep, think, wave, worried }
export type NovaPose = keyof typeof NOVA

export function NovaPic({ pose, className }: { pose: NovaPose; className?: string }) {
  return <img src={NOVA[pose]} alt="" draggable={false} className={cx('pointer-events-none select-none', className)} />
}

/** An empty state with Nova: a picture, one line of title and an optional hint or action. */
export function NovaEmpty({ pose = 'think', title, children, small }: { pose?: NovaPose; title: string; children?: ReactNode; small?: boolean }) {
  return (
    <div className={cx('flex h-full flex-col items-center justify-center gap-2 p-4 text-center', small && '@container')}>
      <NovaPic pose={pose} className={small ? 'size-14' : 'size-24'} />
      <div className="text-sm font-medium">{title}</div>
      {children && <div className="max-w-xs text-xs text-muted">{children}</div>}
    </div>
  )
}
