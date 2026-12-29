<template>
  <div class="page">
    <div v-if="loading" class="loading-box"><el-skeleton :rows="8" animated /></div>
    <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" />

    <template v-else-if="app">
      <div class="page-toolbar detail-head">
        <div class="detail-title">
          <el-button text :icon="ArrowLeft" @click="router.push('/apps')">返回</el-button>
          <div>
            <div class="title-row">
              <h2>{{ app.name }}</h2>
              <el-tag :type="app.enabled ? 'success' : 'info'" effect="light" round>
                {{ app.enabled ? '启用' : '停用' }}
              </el-tag>
            </div>
            <div class="muted small">
              <span class="mono">{{ app.slug }}</span>
              · {{ app.server || '未填写服务器' }}
            </div>
          </div>
        </div>
        <div class="row-actions">
          <el-button :icon="Edit" @click="openEditApp">编辑</el-button>
          <el-button v-if="app.enabled" type="danger" plain @click="archiveApp">停用</el-button>
          <el-button v-else type="success" plain @click="enableApp">启用</el-button>
        </div>
      </div>

      <el-card shadow="never" class="panel-card">
        <template #header><span class="panel-title">基本信息</span></template>
        <el-descriptions :column="2" border>
          <el-descriptions-item label="描述">{{ app.description || '—' }}</el-descriptions-item>
          <el-descriptions-item label="标签">
            <template v-if="app.tags?.length">
              <el-tag v-for="t in app.tags" :key="t" size="small" effect="plain" class="tag-gap">{{ t }}</el-tag>
            </template>
            <span v-else class="muted">—</span>
          </el-descriptions-item>
          <el-descriptions-item label="心跳超时">{{ app.heartbeatTimeoutSec ? `${app.heartbeatTimeoutSec} 秒` : '不检测' }}</el-descriptions-item>
          <el-descriptions-item label="备份预期">{{ app.expectedBackupHours ? `每 ${app.expectedBackupHours} 小时` : '不检测' }}</el-descriptions-item>
          <el-descriptions-item label="保留份数">{{ app.retentionMaxCount || '不限制' }}</el-descriptions-item>
          <el-descriptions-item label="保留天数">{{ app.retentionMaxAgeDays || '不限制' }}</el-descriptions-item>
          <el-descriptions-item label="创建时间">{{ fmtTime(app.createdAt) }}</el-descriptions-item>
          <el-descriptions-item label="最近更新">{{ fmtTime(app.updatedAt) }}</el-descriptions-item>
        </el-descriptions>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">API 密钥</span>
            <el-button size="small" type="primary" :icon="Plus" @click="openKeyCreate">新建密钥</el-button>
          </div>
        </template>
        <el-table :data="keys" empty-text="还没有密钥，新建后即可让应用接入。">
          <el-table-column label="前缀" width="130">
            <template #default="{ row }"><span class="mono">{{ row.prefix }}…</span></template>
          </el-table-column>
          <el-table-column prop="name" label="名称" min-width="120" />
          <el-table-column label="最近使用" width="180">
            <template #default="{ row }">
              <span class="muted small">{{ row.lastUsedAt ? fmtTime(row.lastUsedAt) : '从未使用' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag :type="row.revokedAt ? 'info' : 'success'" effect="light" round>
                {{ row.revokedAt ? '已吊销' : '有效' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
          </el-table-column>
          <el-table-column label="操作" width="90">
            <template #default="{ row }">
              <el-button v-if="!row.revokedAt" link type="danger" @click="revokeKey(row)">吊销</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">接入示例</span>
            <a class="panel-link" href="/api/openapi.yaml" target="_blank" rel="noreferrer">OpenAPI 文档</a>
          </div>
        </template>
        <el-tabs v-model="snippetTab">
          <el-tab-pane label="上传备份" name="upload">
            <CodeBlock title="curl" :code="uploadCode" />
          </el-tab-pane>
          <el-tab-pane label="上报心跳" name="heartbeat">
            <CodeBlock title="curl" :code="heartbeatCode" />
          </el-tab-pane>
          <el-tab-pane label="查询状态" name="status">
            <CodeBlock title="curl" :code="statusCode" />
          </el-tab-pane>
        </el-tabs>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">心跳实例</span>
            <el-button size="small" text :icon="Refresh" @click="load">刷新</el-button>
          </div>
        </template>
        <el-table :data="heartbeats" empty-text="暂无心跳。应用上报后会显示在这里。">
          <el-table-column prop="instance" label="实例" min-width="120">
            <template #default="{ row }"><span class="mono">{{ row.instance }}</span></template>
          </el-table-column>
          <el-table-column prop="name" label="名称" min-width="100">
            <template #default="{ row }">{{ row.name || '—' }}</template>
          </el-table-column>
          <el-table-column prop="hostname" label="主机" min-width="120">
            <template #default="{ row }">{{ row.hostname || '—' }}</template>
          </el-table-column>
          <el-table-column prop="version" label="版本" width="90">
            <template #default="{ row }">{{ row.version || '—' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="90">
            <template #default="{ row }"><StatusTag :status="row.status" /></template>
          </el-table-column>
          <el-table-column label="最后上报" width="180">
            <template #default="{ row }">
              <span :title="fmtTime(row.lastSeen)">{{ relTime(row.lastSeen) }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="message" label="消息" min-width="160">
            <template #default="{ row }"><span class="muted small">{{ row.message || '—' }}</span></template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">探针</span>
            <el-button size="small" type="primary" :icon="Plus" @click="openProbeCreate">新建探针</el-button>
          </div>
        </template>
        <el-table :data="probes" empty-text="还没有探针。">
          <el-table-column label="名称 / 目标" min-width="240">
            <template #default="{ row }">
              <div>{{ row.name }}</div>
              <div class="muted small mono">{{ row.kind }} · {{ row.target }}</div>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="90">
            <template #default="{ row }"><StatusTag :status="row.enabled ? row.status : 'disabled'" /></template>
          </el-table-column>
          <el-table-column label="间隔" width="90">
            <template #default="{ row }">{{ row.intervalSec }} 秒</template>
          </el-table-column>
          <el-table-column label="失败" width="90">
            <template #default="{ row }">{{ row.consecutiveFailures }} / {{ row.failureThreshold }}</template>
          </el-table-column>
          <el-table-column label="最后检查" width="130">
            <template #default="{ row }">
              <span :title="fmtTime(row.lastCheckedAt)">{{ row.lastCheckedAt ? relTime(row.lastCheckedAt) : '未检查' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="延迟" width="90">
            <template #default="{ row }">{{ row.lastCheckedAt ? `${row.lastLatencyMs} ms` : '—' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="240" fixed="right">
            <template #default="{ row }">
              <el-button link type="primary" @click="checkProbe(row)">检查</el-button>
              <el-button link type="primary" @click="router.push(`/probes/${row.id}`)">结果</el-button>
              <el-button link type="primary" @click="openProbeEdit(row)">编辑</el-button>
              <el-button link type="danger" @click="deleteProbe(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">备份</span>
            <div class="row-actions">
              <el-button size="small" :icon="Upload" @click="uploadOpen = true">上传备份</el-button>
              <router-link :to="`/backups?appId=${app.id}`" class="panel-link">查看全部</router-link>
            </div>
          </div>
        </template>
        <el-table :data="backups" empty-text="暂无备份。">
          <el-table-column label="文件" min-width="240">
            <template #default="{ row }">
              <div>{{ row.filename }}</div>
              <div class="muted small">{{ row.note || '' }}</div>
            </template>
          </el-table-column>
          <el-table-column label="类型" width="120">
            <template #default="{ row }"><KindTag :kind="row.kind" /></template>
          </el-table-column>
          <el-table-column label="大小" width="110">
            <template #default="{ row }">{{ fmtSize(row.size) }}</template>
          </el-table-column>
          <el-table-column label="时间" width="180">
            <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
          </el-table-column>
          <el-table-column label="操作" width="150" fixed="right">
            <template #default="{ row }">
              <el-link :href="row.downloadUrl" type="primary">下载</el-link>
              <el-button link type="danger" @click="deleteBackup(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <AppFormDialog v-model="editAppOpen" :app="app" @saved="load" />
      <ProbeFormDialog v-model="probeDialogOpen" :probe="editingProbe" :preset-app-id="app.id" @saved="load" />
      <UploadBackupDialog v-model="uploadOpen" :preset-app-id="app.id" @saved="load" />

      <el-dialog v-model="keyDialogOpen" title="新建 API 密钥" width="460px">
        <el-form label-position="top">
          <el-form-item label="名称">
            <el-input v-model="keyName" placeholder="用于哪台服务器" @keyup.enter="createKey" />
          </el-form-item>
        </el-form>
        <el-alert type="info" :closable="false" show-icon title="创建后明文只显示一次，请立即复制保存。" />
        <template #footer>
          <el-button @click="keyDialogOpen = false">取消</el-button>
          <el-button type="primary" :loading="creatingKey" @click="createKey">创建</el-button>
        </template>
      </el-dialog>

      <KeyRevealDialog v-model="revealOpen" :api-key="revealedKey" />
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Edit, Plus, Refresh, Upload } from '@element-plus/icons-vue'
import { api } from '../api'
import AppFormDialog from '../components/AppFormDialog.vue'
import CodeBlock from '../components/CodeBlock.vue'
import KeyRevealDialog from '../components/KeyRevealDialog.vue'
import KindTag from '../components/KindTag.vue'
import ProbeFormDialog from '../components/ProbeFormDialog.vue'
import StatusTag from '../components/StatusTag.vue'
import UploadBackupDialog from '../components/UploadBackupDialog.vue'
import { invalidateApps } from '../store'
import { fmtSize, fmtTime, relTime, uploadSnippet } from '../utils'

const route = useRoute()
const router = useRouter()
const id = computed(() => Number(route.params.id))

const app = ref(null)
const keys = ref([])
const heartbeats = ref([])
const probes = ref([])
const backups = ref([])
const directUpload = ref(false)
const loading = ref(true)
const error = ref('')
const snippetTab = ref('upload')

const editAppOpen = ref(false)
const probeDialogOpen = ref(false)
const editingProbe = ref(null)
const uploadOpen = ref(false)
const keyDialogOpen = ref(false)
const keyName = ref('default')
const creatingKey = ref(false)
const revealOpen = ref(false)
const revealedKey = ref('')

const base = window.location.origin

const uploadCode = computed(() => uploadSnippet(base, '<你的 API Key>', directUpload.value))
const heartbeatCode = computed(() => `curl -X POST '${base}/api/v1/heartbeat' \\
  -H 'X-API-Key: <你的 API Key>' \\
  -H 'Content-Type: application/json' \\
  -d '{"instance":"web-1","status":"ok"}'`)
const statusCode = computed(() => `curl '${base}/api/v1/status' -H 'X-API-Key: <你的 API Key>'`)

async function load() {
  loading.value = true
  try {
    const [appData, keysData, hbData, probeData, backupData, storage] = await Promise.all([
      api.get(`/api/apps/${id.value}`),
      api.get(`/api/apps/${id.value}/keys`),
      api.get(`/api/apps/${id.value}/heartbeats`),
      api.get(`/api/apps/${id.value}/probes`),
      api.get(`/api/backups?appId=${id.value}&per=10`),
      api.get('/api/storage'),
    ])
    app.value = appData
    keys.value = keysData.items || []
    heartbeats.value = hbData.items || []
    probes.value = probeData.items || []
    backups.value = backupData.items || []
    directUpload.value = !!storage.directUpload
    error.value = ''
  } catch (err) {
    if (err.message !== 'unauthorized') error.value = err.message
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(id, () => {
  snippetTab.value = 'upload'
  load()
})

function openEditApp() {
  editAppOpen.value = true
}

async function archiveApp() {
  try {
    await ElMessageBox.confirm(
      '停用后该应用的 API Key 会立即失效，探针也会停止；历史备份会保留。',
      '停用应用',
      { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' },
    )
    await api.del(`/api/apps/${id.value}`)
    invalidateApps()
    ElMessage.success('应用已停用')
    router.push('/apps')
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function enableApp() {
  try {
    await api.patch(`/api/apps/${id.value}`, { enabled: true })
    invalidateApps()
    ElMessage.success('应用已启用')
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

function openKeyCreate() {
  keyName.value = 'default'
  keyDialogOpen.value = true
}

async function createKey() {
  creatingKey.value = true
  try {
    const created = await api.post(`/api/apps/${id.value}/keys`, { name: keyName.value.trim() || 'default' })
    keyDialogOpen.value = false
    revealedKey.value = created.key
    revealOpen.value = true
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    creatingKey.value = false
  }
}

async function revokeKey(row) {
  try {
    await ElMessageBox.confirm('吊销后使用该密钥的接入方会立即认证失败。', '吊销密钥', {
      type: 'warning',
      confirmButtonText: '吊销',
      cancelButtonText: '取消',
    })
    await api.del(`/api/apps/${id.value}/keys/${row.id}`)
    ElMessage.success('密钥已吊销')
    await load()
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

function openProbeCreate() {
  editingProbe.value = null
  probeDialogOpen.value = true
}

function openProbeEdit(row) {
  editingProbe.value = row
  probeDialogOpen.value = true
}

async function checkProbe(row) {
  try {
    const data = await api.post(`/api/probes/${row.id}/check`)
    const outcome = data.outcome || {}
    if (outcome.ok) ElMessage.success(`检查成功 · ${outcome.latencyMs || 0} ms`)
    else ElMessage.error(`检查失败：${outcome.error || '未知错误'}`)
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function deleteProbe(row) {
  try {
    await ElMessageBox.confirm('探针及其历史检查结果会被删除。', '删除探针', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await api.del(`/api/probes/${row.id}`)
    ElMessage.success('探针已删除')
    await load()
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function deleteBackup(row) {
  try {
    await ElMessageBox.confirm('该操作会同时删除元数据与备份文件，且不可恢复。', '删除备份', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await api.del(`/api/backups/${row.id}`)
    ElMessage.success('备份已删除')
    await load()
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}
</script>
