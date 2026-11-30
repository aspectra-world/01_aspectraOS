// Home-screen board: devices from aspectra Home the user pinned (only shown when there are some).
import { lazy, Suspense } from 'react'
import type { User } from '../lib/api'
import { useHomePins } from '../pages/home/lib'

const Board = lazy(() => import('../pages/home/Board'))

export function HomeBoard({ user }: { user: User }) {
  const { pins, save } = useHomePins()
  if (!pins || pins.length === 0) return null
  return <Suspense fallback={null}><Board user={user} pins={pins} save={save} /></Suspense>
}
