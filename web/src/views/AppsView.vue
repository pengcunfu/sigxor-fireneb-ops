<template>
  <div class="page">
    <div class="page-toolbar">
      <el-form :inline="true" class="filter-form" @submit.prevent="applyFilters">
        <el-form-item label="搜索">
          <el-input v-model="filters.q" placeholder="名称 / slug / 服务器" clearable style="width: 220px" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.enabled" placeholder="全部" clearable style="width: 120px">
            <el-option label="启用" value="true" />
            <el-option label="停用" value="false" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" native-type="submit">筛选</el-button>
          <el-button @click="resetFilters">重置</el-button>
        </el-form-item>
      </el-form>
      <el-button type="primary" :icon="Plus" @click="openCreate">新建应用</el-button>
    </div>

    <el-card shadow="never" class="panel-card">
      <el-table v-loading="loading" :data="rows" empty-text="还没有应用。">
        <el-table-column label="应用" min-width="200">
          <template #default="{ row }">
            <router-link :to="`/apps/${row.id}`" class="strong-link">{{ row.name }}</router-link>
            <div class="mono muted small">{{ row.slug }}</div>
          </template>
        </el-table-column>
        <el-table-column label="服务器" min-width="120">
          <template #default="{ row }">{{ row.server || '—' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" effect="light" round>
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="心跳超时" width="110">
          <template #default="{ row }">{{ row.heartbeatTimeoutSec ? `${row.heartbeatTimeoutSec} 秒` : '不检测' }}</template>
        </el-table-column>
        <el-table-column label="保留策略" width="130">
          <template #default="{ row }">{{ row.retentionMaxCount || 0 }} 份 / {{ row.retentionMaxAgeDays || 0 }} 天</template>
        </el-table-column>
        <el-table-column label="备份预期" width="110">
          <template #default="{ row }">{{ row.expectedBackupHours ? `${row.expectedBackupHours} 小时` : '不检测' }}</template>
        </el-table-column>
        <el-table-column label="创建时间" width="180">
          <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
        </el-table-column>
        <el-table-column label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="router.push(`/apps/${row.id}`)">查看</el-button>
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button v-if="row.enabled" link type="danger" @click="archive(row)">停用</el-button>
            <el-button v-else link type="success" @click="enable(row)">启用</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager-row">
        <el-pagination
          v-model:current-page="page"
          :page-size="per"
          :total="total"
          layout="total, prev, pager, next"
          @current-change="goPage"
        />
      </div>
    </el-card>

    <AppFormDialog v-model="dialogOpen" :app="editing" @saved="onSaved" />
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import { api } from '../api'
import AppFormDialog from '../components/AppFormDialog.vue'
import { invalidateApps } from '../store'
import { fmtTime, num } from '../utils'

const route = useRoute()
const router = useRouter()

const rows = ref([])
const total = ref(0)
const page = ref(num(route.query.page, 1))
const per = ref(num(route.query.per, 20))
const loading = ref(false)
const filters = reactive({
  q: String(route.query.q || ''),
  enabled: route.query.enabled ? String(route.query.enabled) : '',
})

const dialogOpen = ref(false)
const editing = ref(null)

async function load() {
  loading.value = true
  try {
    const qs = new URLSearchParams({ page: String(page.value), per: String(per.value) })
    if (filters.q) qs.set('q', filters.q)
    if (filters.enabled) qs.set('enabled', filters.enabled)
    const data = await api.get(`/api/apps?${qs.toString()}`)
    rows.value = data.items
    total.value = data.total
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    loading.value = false
  }
}

function pushQuery() {
  const query = { page: String(page.value), per: String(per.value) }
  if (filters.q) query.q = filters.q
  if (filters.enabled) query.enabled = filters.enabled
  router.replace({ path: '/apps', query })
}

function applyFilters() {
  page.value = 1
  pushQuery()
}

function resetFilters() {
  filters.q = ''
  filters.enabled = ''
  page.value = 1
  router.replace({ path: '/apps' })
}

function goPage(p) {
  page.value = p
  pushQuery()
}

watch(
  () => route.query,
  (query) => {
    page.value = num(query.page, 1)
    per.value = num(query.per, 20)
    filters.q = String(query.q || '')
    filters.enabled = query.enabled ? String(query.enabled) : ''
    load()
  },
)

onMounted(load)

function openCreate() {
  editing.value = null
  dialogOpen.value = true
}

function openEdit(row) {
  editing.value = row
  dialogOpen.value = true
}

async function onSaved() {
  invalidateApps()
  await load()
}

async function archive(row) {
  try {
    await ElMessageBox.confirm(
      '停用后该应用的 API Key 会立即失效，探针也会停止；历史备份会保留。',
      '停用应用',
      { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' },
    )
    await api.del(`/api/apps/${row.id}`)
    invalidateApps()
    ElMessage.success('应用已停用')
    await load()
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function enable(row) {
  try {
    await api.patch(`/api/apps/${row.id}`, { enabled: true })
    invalidateApps()
    ElMessage.success('应用已启用')
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}
</script>
