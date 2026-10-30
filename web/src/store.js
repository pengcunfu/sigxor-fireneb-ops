import { api } from './api'
import { clearSession, session, setSession, setSiteName } from './session'

export const store = session

let appsPromise = null

export async function login(username, password) {
  const data = await api.post('/api/auth/login', { username, password })
  setSession(data.token, data.user)
  await bootstrap()
  return data
}

export async function logout() {
  try {
    await api.post('/api/auth/logout')
  } catch {
    // The local session is dropped even if the server call fails.
  }
  clearSession()
  store.settings = null
  store.apps = null
  appsPromise = null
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
