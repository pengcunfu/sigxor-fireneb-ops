<template>
  <div class="page">
    <div class="page-toolbar">
      <el-form :inline="true" class="filter-form" @submit.prevent="applyFilters">
        <el-form-item label="应用">
          <el-select v-model="filters.appId" placeholder="全部应用" clearable style="width: 180px">
            <el-option v-for="app in apps" :key="app.id" :label="app.name" :value="String(app.id)" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" native-type="submit">筛选</el-button>
          <el-button @click="resetFilters">重置</el-button>
        </el-form-item>
      </el-form>
      <el-button type="primary" :icon="Plus" @click="openCreate">新建探针</el-button>
    </div>

    <el-card shadow="never" class="panel-card">
      <el-table v-loading="loading" :data="rows" empty-text="还没有探针。">
        <el-table-column label="名称 / 目标" min-width="220">
          <template #default="{ row }">
            <div>{{ row.name }}</div>
            <div class="muted small mono">{{ row.kind }} · {{ row.target }}</div>
          </template>
        </el-table-column>
        <el-table-column label="应用" min-width="120">
          <template #default="{ row }">
            <router-link v-if="row.appId" :to="`/apps/${row.appId}`" class="strong-link">{{ appName(row.appId) }}</router-link>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="70">
          <template #default="{ row }">{{ row.kind }}</template>
        </el-table-column>
        <el-table-column label="状态" width="80">
          <template #default="{ row }"><StatusTag :status="row.enabled ? row.status : 'disabled'" /></template>
        </el-table-column>
        <el-table-column label="间隔" width="80">
          <template #default="{ row }">{{ row.intervalSec }} 秒</template>
        </el-table-column>
        <el-table-column label="失败" width="80">
          <template #default="{ row }">{{ row.consecutiveFailures }} / {{ row.failureThreshold }}</template>
        </el-table-column>
        <el-table-column label="最后检查" width="120">
          <template #default="{ row }">
            <span :title="fmtTime(row.lastCheckedAt)">{{ row.lastCheckedAt ? relTime(row.lastCheckedAt) : '未检查' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="延迟" width="80">
          <template #default="{ row }">{{ row.lastCheckedAt ? `${row.lastLatencyMs} ms` : '—' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="210" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="check(row)">检查</el-button>
            <el-button link type="primary" @click="router.push(`/probes/${row.id}`)">结果</el-button>
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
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

    <ProbeFormDialog v-model="dialogOpen" :probe="editing" @saved="load" />
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import { api } from '../api'
import ProbeFormDialog from '../components/ProbeFormDialog.vue'
import StatusTag from '../components/StatusTag.vue'
import { appName, appsCache } from '../store'
import { fmtTime, num, relTime } from '../utils'

const route = useRoute()
const router = useRouter()

const apps = ref([])
const rows = ref([])
const total = ref(0)
const page = ref(num(route.query.page, 1))
const per = ref(num(route.query.per, 20))
const loading = ref(false)
const dialogOpen = ref(false)
const editing = ref(null)
const filters = reactive({ appId: route.query.appId ? String(route.query.appId) : '' })

async function load() {
  loading.value = true
  try {
    apps.value = await appsCache()
    const qs = new URLSearchParams({ page: String(page.value), per: String(per.value) })
    if (filters.appId) qs.set('appId', filters.appId)
    const data = await api.get(`/api/probes?${qs.toString()}`)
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
  if (filters.appId) query.appId = filters.appId
  router.replace({ path: '/probes', query })
}

function applyFilters() {
  page.value = 1
  pushQuery()
}

function resetFilters() {
  filters.appId = ''
  page.value = 1
  router.replace({ path: '/probes' })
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
    filters.appId = query.appId ? String(query.appId) : ''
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

async function check(row) {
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

async function remove(row) {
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
</script>
