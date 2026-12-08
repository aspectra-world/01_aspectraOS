// aspectraOS service worker: shows push messages and opens the right page on tap.
// It does not cache anything – aspectraOS always loads fresh from your server.
self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))

self.addEventListener('push', (e) => {
  let m = {}
  try { m = e.data ? e.data.json() : {} } catch { m = { title: 'aspectraOS', body: e.data ? e.data.text() : '' } }
  const urgent = m.kind === 'home.doorbell' || m.kind === 'clock.alarm' || m.kind === 'clock.timer' || m.level === 'error'
  e.waitUntil(self.registration.showNotification(m.title || 'aspectraOS', {
    body: m.body || '',
    tag: m.tag || undefined,
    renotify: !!m.tag,
    requireInteraction: urgent,
    icon: '/apple-touch-icon.png',
    badge: '/favicon.png',
    image: m.image || undefined,
    timestamp: Date.now(),
    data: { url: m.url || '/' },
  }))
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const url = new URL((e.notification.data && e.notification.data.url) || '/', self.location.origin).href
  e.waitUntil((async () => {
    const all = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
    for (const c of all) {
      if (new URL(c.url).origin === self.location.origin) {
        await c.focus()
        if ('navigate' in c) try { await c.navigate(url) } catch { /* other origin or not allowed */ }
        return
      }
    }
    await self.clients.openWindow(url)
  })())
})
