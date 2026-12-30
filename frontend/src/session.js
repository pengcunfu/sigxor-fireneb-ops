import { reactive } from 'vue'

const TOKEN_KEY = 'sigxoroperations_token'
const USER_KEY = 'sigxoroperations_user'

function readJSON(key) {
  try {
    return JSON.parse(localStorage.getItem(key) || 'null')
  } catch {
    return null
  }
}

export const session = reactive({
  token: localStorage.getItem(TOKEN_KEY) || '',
  user: readJSON(USER_KEY),
  siteName: '燧岚运维',
  settings: null,
  bootError: '',
})

export function setSession(token, user) {
  session.token = token || ''
  session.user = user || null
  session.bootError = ''
  if (token) localStorage.setItem(TOKEN_KEY, token)
  else localStorage.removeItem(TOKEN_KEY)
  if (user) localStorage.setItem(USER_KEY, JSON.stringify(user))
  else localStorage.removeItem(USER_KEY)
}

export function clearSession() {
  setSession('', null)
}

export function setSiteName(name) {
  session.siteName = name || '燧岚运维'
}
