<template>
  <div class="page">
    <div class="toolbar">
      <el-select v-model="status" clearable placeholder="状态" style="width: 120px" @change="load">
        <el-option label="在线" value="online" />
        <el-option label="掉线" value="offline" />
        <el-option label="未知" value="unknown" />
      </el-select>
      <el-input
        v-model="query"
        placeholder="搜索名称 / 主机名 / IP"
        clearable
        style="width: 240px"
        @keyup.enter="load"
        @clear="load"
      />
      <el-button type="primary" @click="createOpen = true">新建服务器</el-button>
    </div>

    <el-table v-loading="loading" :data="items" @row-click="(row) => goDetail(row)">
      <el-table-column label="名称" min-width="160">
        <template #default="{ row }">
          <strong>{{ row.name || row.hostname }}</strong>
          <div v-if="row.hostname" class="cell-sub">{{ row.hostname }}</div>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="statusTone(row.status)" size="small">{{ statusLabel(row.status) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="系统" min-width="140">
        <template #default="{ row }">
          {{ osLabel(row) }}
          <div class="cell-sub">{{ row.arch }}</div>
        </template>
      </el-table-column>
      <el-table-column prop="publicIp" label="IP" width="130" />
      <el-table-column label="配置" min-width="120">
        <template #default="{ row }">
          <span v-if="row.cpuCores">{{ row.cpuCores }} 核 · {{ fmtSize(row.memTotal) }}</span>
          <span v-else>—</span>
        </template>
      </el-table-column>
      <el-table-column prop="agentVersion" label="Agent" width="90" />
      <el-table-column label="最近上报" width="140">
        <template #default="{ row }">{{ relTime(row.lastReportAt) }}</template>
      </el-table-column>
      <el-table-column label="标签" min-width="120">
        <template #default="{ row }">
          <el-tag v-for="t in row.tags" :key="t" size="small" class="tag-gap">{{ t }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="" width="150" align="right">
        <template #default="{ row }">
          <el-button text size="small" @click.stop="goDetail(row)">详情</el-button>
          <el-button v-if="row.enabled" text size="small" type="danger" @click.stop="archive(row)">停用</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination
      v-model:current-page="page"
      :page-size="per"
      :total="total"
      layout="total, prev, pager, next"
      class="pager"
      @current-change="load"
    />

    <el-dialog v-model="createOpen" title="新建服务器" width="480px">
      <el-form label-position="top">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="例如 web-1" />
        </el-form-item>
        <el-form-item label="标签">
          <el-input v-model="form.tags" placeholder="逗号分隔，例如 prod,internal" />
        </el-form-item>
        <el-form-item label="掉线判定秒数">
          <el-input-number v-model="form.offlineAfterSec" :min="30" :step="30" />
          <span class="form-hint">agent 超过该时间未上报即标记掉线</span>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.note" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="create">创建并生成密钥</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="keyOpen" title="Agent 密钥" width="560px">
      <template v-if="newKey">
        <el-alert type="warning" :closable="false" class="key-alert"
          title="密钥只显示这一次，请立即复制保存" />
        <el-input :model-value="newKey" readonly>
          <template #append>
            <el-button @click="copyText(newKey)">复制</el-button>
          </template>
        </el-input>
      </template>
      <el-table v-else :data="keys" size="small">
        <el-table-column prop="prefix" label="密钥" width="140" />
        <el-table-column label="最近使用">
          <template #default="{ row }">{{ relTime(row.lastUsedAt) }}</template>
        </el-table-column>
        <el-table-column label="创建时间">
          <template #default="{ row }">{{ fmtTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="" width="90" align="right">
          <template #default="{ row }">
            <el-button v-if="!row.revokedAt" text size="small" type="danger" @click="revoke(row)">吊销</el-button>
            <el-tag v-else size="small" type="info">已吊销</el-tag>
          </template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="keyOpen = false">关闭</el-button>
        <el-button type="primary" @click="genKey">生成新密钥</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import { copyText, fmtSize, fmtTime, relTime, statusLabel, statusTone } from '../utils'
import { ElMessage, ElMessageBox } from 'element-plus'

const router = useRouter()
const items = ref([])
const total = ref(0)
const page = ref(1)
const per = 20
const loading = ref(false)
const status = ref('')
const query = ref('')

const createOpen = ref(false)
const creating = ref(false)
const form = ref({ name: '', tags: '', offlineAfterSec: 120, note: '' })

const keyOpen = ref(false)
const keys = ref([])
const newKey = ref('')
const keyHost = ref(null)

async function load() {
  loading.value = true
  try {
    const params = new URLSearchParams({ page: String(page.value), per: String(per) })
    if (status.value) params.set('status', status.value)
    if (query.value) params.set('q', query.value)
    const data = await api.get('/api/hosts?' + params)
    items.value = data.items || []
    total.value = data.total || 0
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    loading.value = false
  }
}

function osLabel(row) {
  if (!row.os) return '—'
  const name = { windows: 'Windows', linux: 'Linux', darwin: 'macOS' }[row.os] || row.os
  return row.osVersion ? `${name} ${row.osVersion}` : name
}

function goDetail(row) {
  router.push('/hosts/' + row.id)
}

async function create() {
  if (!form.value.name.trim()) {
    ElMessage.warning('请填写名称')
    return
  }
  creating.value = true
  try {
    const tags = form.value.tags.split(',').map((t) => t.trim()).filter(Boolean)
    const created = await api.post('/api/hosts', {
      name: form.value.name.trim(),
      tags,
      offlineAfterSec: form.value.offlineAfterSec,
      note: form.value.note,
    })
    createOpen.value = false
    form.value = { name: '', tags: '', offlineAfterSec: 120, note: '' }
    await openKeys(created)
    load()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    creating.value = false
  }
}

async function archive(row) {
  await ElMessageBox.confirm(`停用「${row.name || row.hostname}」后其 agent 将无法上报，历史数据保留。`, '停用服务器')
  try {
    await api.del('/api/hosts/' + row.id)
    load()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function openKeys(host) {
  keyHost.value = host
  newKey.value = ''
  const data = await api.get(`/api/hosts/${host.id}/keys`)
  keys.value = data.items || []
  keyOpen.value = true
}

async function genKey() {
  try {
    const data = await api.post(`/api/hosts/${keyHost.value.id}/keys`)
    newKey.value = data.key
    keys.value = await api.get(`/api/hosts/${keyHost.value.id}/keys`).then((d) => d.items || [])
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function revoke(row) {
  await ElMessageBox.confirm('吊销后该 agent 将无法上报。', '吊销密钥')
  try {
    await api.del(`/api/hosts/${keyHost.value.id}/keys/${row.id}`)
    keys.value = await api.get(`/api/hosts/${keyHost.value.id}/keys`).then((d) => d.items || [])
  } catch (err) {
    ElMessage.error(err.message)
  }
}

onMounted(load)
</script>

<style scoped>
.toolbar { display: flex; gap: 12px; margin-bottom: 16px; }
.pager { margin-top: 16px; justify-content: flex-end; }
.cell-sub { font-size: 12px; color: var(--el-text-color-secondary); }
.tag-gap { margin-right: 4px; }
.key-alert { margin-bottom: 12px; }
.form-hint { margin-left: 8px; font-size: 12px; color: var(--el-text-color-secondary); }
</style>
