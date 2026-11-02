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

    <div v-loading="loading" class="app-grid">
      <el-card
        v-for="row in rows"
        :key="row.id"
        shadow="never"
        class="app-card"
        @click="router.push(`/apps/${row.id}`)"
      >
        <div class="app-head">
          <div class="app-title">
            <strong>{{ row.name }}</strong>
            <span class="app-slug">{{ row.slug }}</span>
          </div>
          <el-tag :type="row.enabled ? 'success' : 'info'" effect="light" round>
            {{ row.enabled ? '启用' : '停用' }}
          </el-tag>
        </div>

        <div class="app-facts">
          <div><span class="fact-label">服务器</span>{{ row.server || '—' }}</div>
          <div>
            <span class="fact-label">心跳超时</span>
            {{ row.heartbeatTimeoutSec ? `${row.heartbeatTimeoutSec} 秒` : '不检测' }}
          </div>
          <div>
            <span class="fact-label">保留策略</span>
            {{ row.retentionMaxCount || 0 }} 份 / {{ row.retentionMaxAgeDays || 0 }} 天
          </div>
          <div>
            <span class="fact-label">备份预期</span>
            {{ row.expectedBackupHours ? `${row.expectedBackupHours} 小时` : '不检测' }}
          </div>
          <div class="fact-wide">
            <span class="fact-label">创建时间</span>{{ fmtTime(row.createdAt) }}
          </div>
        </div>

        <div class="app-tags">
          <el-tag v-for="t in row.tags" :key="t" size="small" class="tag-gap">{{ t }}</el-tag>
        </div>

        <div class="app-actions" @click.stop>
          <el-button text size="small" @click="router.push(`/apps/${row.id}`)">查看</el-button>
          <el-button text size="small" @click="openEdit(row)">编辑</el-button>
          <el-button v-if="row.enabled" text size="small" type="danger" @click="archive(row)">停用</el-button>
          <el-button v-else text size="small" type="success" @click="enable(row)">启用</el-button>
        </div>
      </el-card>
      <el-empty v-if="!loading && rows.length === 0" class="app-empty" description="还没有应用" />
    </div>

    <div class="pager-row">
      <el-pagination
        v-model:current-page="page"
        :page-size="per"
        :total="total"
        layout="total, prev, pager, next"
        @current-change="goPage"
      />
    </div>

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

<style scoped>
.app-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(310px, 1fr));
  gap: 16px;
  min-height: 120px;
}
.app-card {
  cursor: pointer;
  border: 1px solid var(--db-border-soft);
  border-radius: 12px;
  transition: border-color 160ms ease, box-shadow 160ms ease;
}
.app-card:hover {
  border-color: #cbd5e1;
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.08);
}
.app-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.app-title { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.app-title strong { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.app-slug {
  color: var(--el-text-color-secondary);
  font-family: var(--db-mono);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.app-facts { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 16px; margin-top: 14px; font-size: 12.5px; }
.fact-wide { grid-column: 1 / -1; }
.fact-label { margin-right: 8px; color: var(--el-text-color-secondary); }
.app-tags { min-height: 22px; margin-top: 10px; }
.tag-gap { margin-right: 4px; }
.app-actions {
  display: flex;
  justify-content: flex-end;
  gap: 2px;
  margin-top: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--db-border-soft);
}
.app-empty { grid-column: 1 / -1; }
</style>
