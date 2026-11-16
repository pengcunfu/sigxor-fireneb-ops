<template>
  <el-container class="app-shell">
    <el-aside :width="collapsed ? '64px' : '224px'" class="app-aside">
      <div class="brand" :class="{ compact: collapsed }">
        <div class="brand-logo">db</div>
        <div v-if="!collapsed" class="brand-text">
          <strong>Fireneb Ops</strong>
          <small>{{ store.siteName || DEFAULT_SITE_NAME }}</small>
        </div>
      </div>

      <el-menu
        :default-active="activeMenu"
        :collapse="collapsed"
        :collapse-transition="false"
        router
        class="app-menu"
      >
        <el-menu-item index="/overview">
          <el-icon><Odometer /></el-icon>
          <template #title>概览</template>
        </el-menu-item>
        <el-menu-item index="/hosts">
          <el-icon><Monitor /></el-icon>
          <template #title>服务器</template>
        </el-menu-item>
        <el-menu-item index="/apps">
          <el-icon><Box /></el-icon>
          <template #title>应用</template>
        </el-menu-item>
        <el-menu-item index="/backups">
          <el-icon><FolderOpened /></el-icon>
          <template #title>备份库</template>
        </el-menu-item>
        <el-menu-item index="/probes">
          <el-icon><Aim /></el-icon>
          <template #title>探针</template>
        </el-menu-item>
        <el-menu-item index="/metric-rules">
          <el-icon><Warning /></el-icon>
          <template #title>指标告警</template>
        </el-menu-item>
        <el-menu-item index="/licenses">
          <el-icon><Key /></el-icon>
          <template #title>授权管理</template>
        </el-menu-item>
        <el-menu-item index="/events">
          <el-icon><Bell /></el-icon>
          <template #title>事件</template>
        </el-menu-item>
        <el-menu-item index="/settings">
          <el-icon><Setting /></el-icon>
          <template #title>设置</template>
        </el-menu-item>
      </el-menu>

      <div class="aside-foot">
        <a class="docs-link" href="/docs" target="_blank" rel="noreferrer">
          <el-icon><Document /></el-icon>
          <span v-if="!collapsed">文档</span>
        </a>
        <span
          v-if="!collapsed && version"
          class="app-version"
          :title="`Fireneb Ops v${version}`"
        >v{{ version }}</span>
      </div>
    </el-aside>

    <el-container class="app-body">
      <el-header class="app-header">
        <div class="header-left">
          <el-button text class="collapse-btn" @click="collapsed = !collapsed">
            <el-icon><Expand v-if="collapsed" /><Fold v-else /></el-icon>
          </el-button>
          <span class="page-title">{{ route.meta.title || '控制台' }}</span>
        </div>
        <div class="header-right">
          <span class="user-name">{{ store.user?.displayName || store.user?.username || '' }}</span>
          <el-button text @click="reload">
            <el-icon><Refresh /></el-icon>
            <span class="hide-sm">刷新</span>
          </el-button>
          <el-button text type="danger" @click="doLogout">
            <el-icon><SwitchButton /></el-icon>
            <span class="hide-sm">退出</span>
          </el-button>
        </div>
      </el-header>
      <el-main class="app-main">
        <router-view />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Aim,
  Bell,
  Box,
  Document,
  Expand,
  Fold,
  FolderOpened,
  Key,
  Monitor,
  Odometer,
  Refresh,
  Setting,
  SwitchButton,
  Warning,
} from '@element-plus/icons-vue'
import { logout, store } from '../store'
import { api } from '../api'

const DEFAULT_SITE_NAME = '炎序星图一体化运维中心'

const route = useRoute()
const router = useRouter()
const collapsed = ref(window.innerWidth < 900)
const version = ref('')

onMounted(async () => {
  if (!store.siteName) store.siteName = DEFAULT_SITE_NAME
  if (!version.value) {
    try {
      const health = await api.get('/api/health')
      version.value = health.version || ''
    } catch {
      // The version badge is optional; ignore transient failures.
    }
  }
})

const activeMenu = computed(() => {
  const path = route.path
  if (path.startsWith('/apps')) return '/apps'
  if (path.startsWith('/probes')) return '/probes'
  if (path.startsWith('/backups')) return '/backups'
  if (path.startsWith('/events')) return '/events'
  if (path.startsWith('/settings')) return '/settings'
  return '/overview'
})

function reload() {
  window.location.reload()
}

async function doLogout() {
  await logout()
  router.push({ name: 'login' })
}
</script>

<style scoped>
.app-shell {
  min-height: 100vh;
}

.app-aside {
  display: flex;
  flex-direction: column;
  background: linear-gradient(180deg, #ffffff 0%, #f8fafc 100%);
  border-right: 1px solid var(--db-border-soft);
  position: sticky;
  top: 0;
  height: 100vh;
  transition: width 160ms ease;
  overflow: hidden;
}

.brand {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 18px 16px 22px;
}

.brand.compact {
  justify-content: center;
  padding-left: 0;
  padding-right: 0;
}

.brand-logo {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #2563eb, #2f6bd9);
  color: #fff;
  font-weight: 800;
  font-size: 14px;
  letter-spacing: -0.04em;
  box-shadow: 0 6px 18px rgba(79, 140, 255, 0.35);
}

.brand-text strong {
  display: block;
  font-size: 15px;
  line-height: 1.2;
}

.brand-text small {
  color: var(--db-muted);
  font-size: 11.5px;
}

.app-menu {
  border-right: 0;
  background: transparent;
  padding: 0 8px;
}

.app-menu :deep(.el-menu-item) {
  height: 42px;
  border-radius: 8px;
  margin-bottom: 3px;
  color: var(--db-muted);
}

.app-menu :deep(.el-menu-item.is-active) {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}

.app-menu :deep(.el-menu-item:hover) {
  background: rgba(15, 23, 42, 0.04);
}

.aside-foot {
  margin-top: auto;
  padding: 12px 12px 18px;
  border-top: 1px solid var(--db-border-soft);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.docs-link {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: 1;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 8px;
  color: var(--db-muted);
  font-size: 13px;
}

.app-version {
  flex: 0 0 auto;
  padding-right: 4px;
  color: var(--db-muted);
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  opacity: 0.85;
}

.docs-link:hover {
  background: rgba(15, 23, 42, 0.04);
  color: var(--db-text);
  text-decoration: none;
}

.app-body {
  min-width: 0;
}

.app-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 0 24px;
  height: 60px;
  background: rgba(255, 255, 255, 0.86);
  backdrop-filter: blur(10px);
  border-bottom: 1px solid var(--db-border-soft);
  position: sticky;
  top: 0;
  z-index: 10;
}

.header-left,
.header-right {
  display: flex;
  align-items: center;
  gap: 10px;
}

.collapse-btn {
  padding: 6px;
}

.page-title {
  font-size: 15px;
  font-weight: 650;
}

.user-name {
  color: var(--db-muted);
  font-size: 13px;
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.app-main {
  padding: 24px;
  background: var(--db-bg);
  min-height: calc(100vh - 60px);
}

@media (max-width: 720px) {
  .app-header {
    padding: 0 12px;
  }
  .app-main {
    padding: 14px;
  }
  .hide-sm,
  .user-name {
    display: none;
  }
}
</style>
