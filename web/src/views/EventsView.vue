<template>
  <div class="page">
    <div class="page-toolbar">
      <el-form :inline="true" class="filter-form" @submit.prevent="applyFilters">
        <el-form-item label="级别">
          <el-select v-model="filters.severity" placeholder="全部级别" clearable style="width: 130px">
            <el-option label="信息" value="info" />
            <el-option label="警告" value="warning" />
            <el-option label="严重" value="critical" />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.acknowledged" placeholder="全部状态" clearable style="width: 130px">
            <el-option label="待确认" value="false" />
            <el-option label="已确认" value="true" />
          </el-select>
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="filters.kind" placeholder="全部类型" clearable style="width: 150px">
            <el-option v-for="(label, value) in EVENT_KIND_LABEL" :key="value" :label="label" :value="value" />
          </el-select>
        </el-form-item>
        <el-form-item label="应用">
          <el-select v-model="filters.appId" placeholder="全部应用" clearable style="width: 160px">
            <el-option v-for="app in apps" :key="app.id" :label="app.name" :value="String(app.id)" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" native-type="submit">筛选</el-button>
          <el-button @click="resetFilters">重置</el-button>
        </el-form-item>
      </el-form>
      <el-button :icon="Check" :loading="ackingAll" @click="ackAll">全部确认</el-button>
    </div>

    <el-card shadow="never" class="panel-card">
      <el-table v-loading="loading" :data="rows" empty-text="没有匹配的事件。">
        <el-table-column label="时间" width="180">
          <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
        </el-table-column>
        <el-table-column label="级别" width="90">
          <template #default="{ row }"><SeverityTag :severity="row.severity" /></template>
        </el-table-column>
        <el-table-column label="内容" min-width="320">
          <template #default="{ row }">
            <div>{{ row.title }}</div>
            <div class="muted small">{{ row.message || '' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="120">
          <template #default="{ row }">
            <el-tag type="info" effect="plain" round>{{ eventKindLabel(row.kind) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="应用" min-width="130">
          <template #default="{ row }">
            <router-link v-if="row.appId" :to="`/apps/${row.appId}`" class="strong-link">{{ appName(row.appId) }}</router-link>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <span v-if="row.acknowledged" class="muted small">已确认</span>
            <el-tag v-else type="warning" effect="light" round>待确认</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button v-if="!row.acknowledged" link type="primary" @click="ack(row)">确认</el-button>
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
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Check } from '@element-plus/icons-vue'
import { api } from '../api'
import SeverityTag from '../components/SeverityTag.vue'
import { appName, appsCache } from '../store'
import { EVENT_KIND_LABEL, eventKindLabel, fmtTime, num } from '../utils'

const route = useRoute()
const router = useRouter()

const apps = ref([])
const rows = ref([])
const total = ref(0)
const page = ref(num(route.query.page, 1))
const per = ref(num(route.query.per, 20))
const loading = ref(false)
const ackingAll = ref(false)

const filters = reactive({
  severity: route.query.severity ? String(route.query.severity) : '',
  acknowledged: route.query.acknowledged ? String(route.query.acknowledged) : '',
  kind: route.query.kind ? String(route.query.kind) : '',
  appId: route.query.appId ? String(route.query.appId) : '',
})

async function load() {
  loading.value = true
  try {
    apps.value = await appsCache()
    const qs = new URLSearchParams({ page: String(page.value), per: String(per.value) })
    for (const key of ['severity', 'acknowledged', 'kind', 'appId']) {
      if (filters[key]) qs.set(key, filters[key])
    }
    const data = await api.get(`/api/events?${qs.toString()}`)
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
  for (const key of ['severity', 'acknowledged', 'kind', 'appId']) {
    if (filters[key]) query[key] = filters[key]
  }
  router.replace({ path: '/events', query })
}

function applyFilters() {
  page.value = 1
  pushQuery()
}

function resetFilters() {
  Object.assign(filters, { severity: '', acknowledged: '', kind: '', appId: '' })
  page.value = 1
  router.replace({ path: '/events' })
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
    filters.severity = query.severity ? String(query.severity) : ''
    filters.acknowledged = query.acknowledged ? String(query.acknowledged) : ''
    filters.kind = query.kind ? String(query.kind) : ''
    filters.appId = query.appId ? String(query.appId) : ''
    load()
  },
)

onMounted(load)

async function ack(row) {
  try {
    await api.post(`/api/events/${row.id}/ack`)
    ElMessage.success('已确认')
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function ackAll() {
  try {
    await ElMessageBox.confirm('确认所有待确认事件？', '全部确认', {
      type: 'warning',
      confirmButtonText: '全部确认',
      cancelButtonText: '取消',
    })
    ackingAll.value = true
    const result = await api.post('/api/events/ack-all')
    ElMessage.success(`已确认 ${result.updated || 0} 条事件`)
    await load()
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    ackingAll.value = false
  }
}
</script>
