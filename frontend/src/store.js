import { api } from './api'
import { session, setSession, setSiteName } from './session'

export const store = session

const DESKTOP_SECRET_KEY = 'sigxoroperations_desktop_secret'

let appsPromise = null

// readDesktopSecret picks the per-launch secret from the URL hash placed by the
// desktop splash page, stores it for reloads, and removes it from the address
// bar.
function readDesktopSecret() {
  try {
    const match = window.location.hash.match(/(?:^#|&)desktop=([a-f0-9]+)/)
    if (match) {
      sessionStorage.setItem(DESKTOP_SECRET_KEY, match[1])
      window.history.replaceState(null, '', window.location.pathname + window.location.search)
      return match[1]
    }
    return sessionStorage.getItem(DESKTOP_SECRET_KEY) || ''
  } catch {
    return ''
  }
}

// desktopLogin opens the local admin session without a login form. The
// desktop process embeds a secret in the splash page; non-desktop callers
// cannot use this endpoint.
export async function desktopLogin() {
  const secret = readDesktopSecret()
  if (session.token) return true
  if (!secret) return false
  try {
    const res = await fetch('/api/auth/desktop', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ secret }),
    })
    if (!res.ok) return false
    const data = await res.json()
    setSession(data.token, data.user)
    await bootstrap()
    return true
  } catch {
    return false
  }
}

export async function bootstrap() {
  if (!session.token) return
  try {
    const user = await api.get('/api/me')
    setSession(session.token, user)
    try {
      const settings = await api.get('/api/settings')
      store.settings = settings
      setSiteName(settings.site_name)
    } catch {
      // Settings are optional for bootstrapping; the page can still load.
    }
  } catch (err) {
    if (err.message === 'unauthorized') return
    store.bootError = err.message
  }
}

export async function refreshSettings() {
  const settings = await api.get('/api/settings')
  store.settings = settings
  setSiteName(settings.site_name)
  return settings
}

export function invalidateApps() {
  store.apps = null
  appsPromise = null
}

export async function appsCache(force = false) {
  if (store.apps && !force) return store.apps
  if (!appsPromise || force) {
    appsPromise = api
      .get('/api/apps?per=100')
      .then((data) => {
        store.apps = data.items
        return store.apps
      })
      .finally(() => {
        appsPromise = null
      })
  }
  return appsPromise
}

export function appName(id) {
  const app = (store.apps || []).find((a) => String(a.id) === String(id))
  return app ? app.name : `#${id}`
}
