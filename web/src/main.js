import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import 'element-plus/dist/index.css'
import 'highlight.js/styles/github.css'

import App from './App.vue'
import router from './router'
import { bootstrap } from './store'
import { setUnauthorizedHandler } from './api'
import './styles.css'

let appReady = false

setUnauthorizedHandler(() => {
  if (!appReady) return // boot-time 401: the route guard sends us to /login
  const current = router.currentRoute.value
  if (current.meta.public) return
  router.push({ name: 'login', query: { redirect: current.fullPath } })
})

bootstrap().finally(() => {
  createApp(App).use(ElementPlus, { locale: zhCn }).use(router).mount('#app')
  appReady = true
})
