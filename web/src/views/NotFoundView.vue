<template>
  <div class="notfound">
    <el-card shadow="never" class="notfound-card">
      <div class="code">404</div>
      <h2>页面不存在</h2>
      <p class="muted">你访问的地址可能已经移动，或者从未存在。</p>
      <div class="actions">
        <el-button type="primary" @click="router.push(store.token ? '/overview' : '/login')">
          {{ store.token ? '返回概览' : '去登录' }}
        </el-button>
        <el-button @click="router.push('/docs')">查看文档</el-button>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { useRouter } from 'vue-router'
import { store } from '../store'

const router = useRouter()
</script>

<style scoped>
.notfound {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
  background: var(--db-bg);
}

.notfound-card {
  width: 420px;
  max-width: 100%;
  text-align: center;
  border: 1px solid var(--db-border-soft);
}

.code {
  font-size: 56px;
  font-weight: 800;
  letter-spacing: -0.05em;
  color: var(--el-color-primary);
  line-height: 1;
  margin-bottom: 10px;
}

h2 {
  margin: 0 0 6px;
}

.actions {
  display: flex;
  justify-content: center;
  gap: 10px;
  margin-top: 20px;
}
</style>
