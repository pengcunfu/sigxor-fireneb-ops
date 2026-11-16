<template>
  <div class="login-page">
    <div class="login-glow" />
    <div class="login-card">
      <div class="login-brand">
        <div class="login-logo">db</div>
        <div>
          <h1>{{ store.siteName || '炎序星图一体化运维中心' }}</h1>
          <p>Fireneb Ops · 数据备份 · 服务器监控 · 授权验证</p>
        </div>
      </div>

      <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="submit">
        <el-form-item label="用户名" prop="username">
          <el-input v-model="form.username" size="large" autocomplete="username" placeholder="admin@fireneb.com">
            <template #prefix><el-icon><User /></el-icon></template>
          </el-input>
        </el-form-item>
        <el-form-item label="密码" prop="password">
          <el-input
            v-model="form.password"
            size="large"
            type="password"
            show-password
            autocomplete="current-password"
            placeholder="请输入密码"
            @keyup.enter="submit"
          >
            <template #prefix><el-icon><Lock /></el-icon></template>
          </el-input>
        </el-form-item>

        <el-alert v-if="error" type="error" :closable="false" show-icon :title="error" class="login-error" />

        <el-button type="primary" size="large" class="login-submit" :loading="loading" native-type="submit">
          登录
        </el-button>
      </el-form>

      <div class="login-foot">
        <router-link to="/docs">查看接入与部署文档 →</router-link>
      </div>
    </div>

    <div class="login-side">
      <h2>把备份与探活集中到一处</h2>
      <ul>
        <li>应用直接写入对象存储，不占服务器带宽</li>
        <li>HTTP / TCP 探针与心跳超时统一告警</li>
        <li>事件、保留策略、Webhook 一站式管理</li>
      </ul>
    </div>

    <div class="login-copyright">
      © {{ year }} 炎序星图 · Fireneb Ops · 企业级一体化运维平台
    </div>
  </div>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Lock, User } from '@element-plus/icons-vue'
import { login, store } from '../store'
import { applyTitle } from '../router'

const route = useRoute()
const router = useRouter()
const formRef = ref()
const loading = ref(false)
const error = ref('')

const form = reactive({ username: '', password: '' })
const year = new Date().getFullYear()
const rules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
}

async function submit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  error.value = ''
  try {
    await login(form.username.trim(), form.password)
    applyTitle()
    const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : '/overview'
    ElMessage.success('登录成功')
    await router.replace(redirect)
  } catch (err) {
    if (err.message !== 'unauthorized') error.value = err.message
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.login-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: clamp(40px, 5vw, 80px);
  padding: 40px;
  background:
    radial-gradient(1200px 600px at 15% 10%, rgba(37, 99, 235, 0.12), transparent 60%),
    radial-gradient(900px 500px at 90% 90%, rgba(20, 184, 166, 0.1), transparent 55%),
    #f4f6fa;
  position: relative;
  overflow: hidden;
}

.login-glow {
  position: absolute;
  inset: 0;
  background-image: linear-gradient(rgba(148, 163, 184, 0.08) 1px, transparent 1px),
    linear-gradient(90deg, rgba(148, 163, 184, 0.08) 1px, transparent 1px);
  background-size: 42px 42px;
  mask-image: radial-gradient(circle at 50% 40%, black, transparent 75%);
  pointer-events: none;
}

.login-card {
  position: relative;
  width: 400px;
  max-width: 100%;
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid var(--db-border-soft);
  border-radius: 18px;
  padding: 32px;
  box-shadow: 0 24px 60px rgba(15, 23, 42, 0.1);
  backdrop-filter: blur(12px);
}

.login-brand {
  display: flex;
  align-items: center;
  gap: 13px;
  margin-bottom: 26px;
}

.login-logo {
  width: 46px;
  height: 46px;
  border-radius: 13px;
  display: grid;
  place-items: center;
  background: linear-gradient(135deg, #2563eb, #2f6bd9);
  color: #fff;
  font-weight: 800;
  font-size: 17px;
  box-shadow: 0 10px 24px rgba(79, 140, 255, 0.35);
}

.login-brand h1 {
  margin: 0;
  font-size: 21px;
  letter-spacing: -0.02em;
}

.login-brand p {
  margin: 2px 0 0;
  color: var(--db-muted);
  font-size: 12.5px;
}

.login-error {
  margin-bottom: 14px;
}

.login-submit {
  width: 100%;
  margin-top: 4px;
}

.login-foot {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid var(--db-border-soft);
  color: var(--db-muted);
  font-size: 12px;
}

.login-side {
  position: relative;
  max-width: 360px;
  color: var(--db-text);
}

.login-side h2 {
  font-size: 30px;
  line-height: 1.25;
  letter-spacing: -0.03em;
  margin: 0 0 20px;
}

.login-side ul {
  margin: 0;
  padding-left: 18px;
  color: var(--db-muted);
  line-height: 2;
}

.login-copyright {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 18px;
  text-align: center;
  font-size: 12px;
  color: var(--db-muted);
  opacity: 0.72;
  letter-spacing: 0.01em;
}

@media (max-width: 1080px) {
  .login-side {
    display: none;
  }
  .login-page {
    gap: 0;
  }
}
</style>
