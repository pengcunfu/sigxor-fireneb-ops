<template>
  <div class="docs-shell">
    <header class="docs-header">
      <div class="docs-header-inner">
        <router-link to="/docs" class="docs-brand">
          <div class="docs-logo">db</div>
          <div>
            <strong>炎序星图一体化运维中心</strong>
            <small>Fireneb Ops 文档</small>
          </div>
        </router-link>

        <nav class="docs-tabs">
          <router-link to="/docs" exact-active-class="active">文档首页</router-link>
          <router-link to="/docs/api" active-class="active">API</router-link>
          <router-link to="/docs/deploy" active-class="active">部署</router-link>
          <router-link to="/docs/openapi" active-class="active">OpenAPI</router-link>
        </nav>

        <div class="docs-actions">
          <a class="repo-link" href="/api/openapi.yaml" target="_blank" rel="noreferrer">openapi.yaml</a>
          <el-button v-if="store.token" type="primary" @click="goConsole">进入控制台</el-button>
          <el-button v-else type="primary" @click="goLogin">登录</el-button>
        </div>
      </div>
    </header>

    <main class="docs-main">
      <router-view />
    </main>

    <footer class="docs-footer">
      炎序星图一体化运维中心（Fireneb Ops） · 自托管备份与探活平台 · 文档随二进制一起发布
    </footer>
  </div>
</template>

<script setup>
import { useRouter } from 'vue-router'
import { store } from '../store'

const router = useRouter()

function goConsole() {
  router.push('/overview')
}

function goLogin() {
  router.push({ name: 'login' })
}
</script>

<style scoped>
.docs-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: var(--db-bg);
}

.docs-header {
  position: sticky;
  top: 0;
  z-index: 20;
  background: rgba(255, 255, 255, 0.9);
  backdrop-filter: blur(10px);
  border-bottom: 1px solid var(--db-border-soft);
}

.docs-header-inner {
  max-width: 1280px;
  margin: 0 auto;
  padding: 12px 24px;
  display: flex;
  align-items: center;
  gap: 28px;
}

.docs-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--db-text);
  text-decoration: none;
  flex: 0 0 auto;
}

.docs-logo {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #2563eb, #2f6bd9);
  color: #fff;
  font-weight: 800;
  font-size: 13px;
  box-shadow: 0 6px 16px rgba(79, 140, 255, 0.3);
}

.docs-brand strong {
  display: block;
  font-size: 14px;
  line-height: 1.2;
}

.docs-brand small {
  color: var(--db-muted);
  font-size: 11.5px;
}

.docs-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
  min-width: 0;
  overflow-x: auto;
}

.docs-tabs a {
  padding: 7px 12px;
  border-radius: 7px;
  color: var(--db-muted);
  font-size: 13px;
  white-space: nowrap;
  text-decoration: none;
}

.docs-tabs a:hover {
  background: rgba(15, 23, 42, 0.04);
  color: var(--db-text);
}

.docs-tabs a.active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
  font-weight: 600;
}

.docs-actions {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 0 0 auto;
}

.repo-link {
  font-family: var(--db-mono);
  font-size: 12px;
  color: var(--db-muted);
}

.docs-main {
  flex: 1;
}

.docs-footer {
  text-align: center;
  padding: 26px 16px;
  color: #94a3b8;
  font-size: 12px;
}

@media (max-width: 900px) {
  .docs-header-inner {
    flex-wrap: wrap;
    gap: 10px;
    padding: 10px 14px;
  }
  .docs-tabs {
    order: 3;
    flex-basis: 100%;
  }
  .docs-actions {
    margin-left: auto;
  }
  .repo-link {
    display: none;
  }
}
</style>
