<template>
  <div class="page">
    <div class="page-toolbar">
      <el-form :inline="true" class="filter-form" @submit.prevent="applyFilters">
        <el-form-item label="应用">
          <el-select v-model="filters.appId" placeholder="全部应用" clearable style="width: 170px">
            <el-option v-for="app in apps" :key="app.id" :label="app.name" :value="String(app.id)" />
          </el-select>
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="filters.kind" placeholder="全部类型" clearable style="width: 150px">
            <el-option v-for="(label, value) in KIND_LABEL" :key="value" :label="label" :value="value" />
          </el-select>
        </el-form-item>
        <el-form-item label="搜索">
          <el-input v-model="filters.q" placeholder="文件名 / 备注 / 来源" clearable style="width: 210px" />
        </el-form-item>
        <el-form-item label="开始日期">
          <el-date-picker v-model="filters.from" type="date" value-format="YYYY-MM-DD" placeholder="YYYY-MM-DD" style="width: 150px" />
        </el-form-item>
        <el-form-item label="结束日期">
          <el-date-picker v-model="filters.to" type="date" value-format="YYYY-MM-DD" placeholder="YYYY-MM-DD" style="width: 150px" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" native-type="submit">筛选</el-button>
          <el-button @click="resetFilters">重置</el-button>
        </el-form-item>
      </el-form>
      <el-button type="primary" :icon="Upload" @click="uploadOpen = true">上传备份</el-button>
    </div>

    <el-card shadow="never" class="panel-card">
      <el-table v-loading="loading" :data="rows" empty-text="没有匹配的备份。">
        <el-table-column label="文件" min-width="260">
          <template #default="{ row }">
            <div><span class="mono muted small">#{{ row.id }}</span> {{ row.filename }}</div>
            <div class="muted small">{{ row.note || '' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="应用" min-width="130">
          <template #default="{ row }">
            <router-link :to="`/apps/${row.appId}`" class="strong-link">{{ appName(row.appId) }}</router-link>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="130">
          <template #default="{ row }"><KindTag :kind="row.kind" /></template>
        </el-table-column>
        <el-table-column label="大小" width="110">
          <template #default="{ row }">{{ fmtSize(row.size) }}</template>
        </el-table-column>
        <el-table-column label="SHA-256" width="140">
          <template #default="{ row }">
            <el-tooltip :content="row.sha256 || '未上报'" placement="top">
              <span class="mono small muted">{{ row.sha256 ? `${row.sha256.slice(0, 12)}…` : '—' }}</span>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="来源" min-width="120">
          <template #default="{ row }">{{ row.source || '—' }}</template>
        </el-table-column>
        <el-table-column label="时间" width="180">
          <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-link :href="row.downloadUrl" type="primary">下载</el-link>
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

    <UploadBackupDialog v-model="uploadOpen" :preset-app-id="filters.appId || ''" @saved="load" />
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Upload } from '@element-plus/icons-vue'
import { api } from '../api'
import KindTag from '../components/KindTag.vue'
import UploadBackupDialog from '../components/UploadBackupDialog.vue'
import { appName, appsCache } from '../store'
import { fmtSize, fmtTime, KIND_LABEL, num } from '../utils'

const route = useRoute()
const router = useRouter()

const apps = ref([])
const rows = ref([])
const total = ref(0)
const page = ref(num(route.query.page, 1))
const per = ref(num(route.query.per, 20))
const loading = ref(false)
const uploadOpen = ref(false)

const filters = reactive({
  appId: route.query.appId ? String(route.query.appId) : '',
  kind: route.query.kind ? String(route.query.kind) : '',
  q: String(route.query.q || ''),
  from: String(route.query.from || ''),
  to: String(route.query.to || ''),
})

async function load() {
  loading.value = true
  try {
    apps.value = await appsCache()
    const qs = new URLSearchParams({ page: String(page.value), per: String(per.value) })
    for (const key of ['appId', 'kind', 'q', 'from', 'to']) {
      if (filters[key]) qs.set(key, filters[key])
    }
    const data = await api.get(`/api/backups?${qs.toString()}`)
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
  for (const key of ['appId', 'kind', 'q', 'from', 'to']) {
    if (filters[key]) query[key] = filters[key]
  }
  router.replace({ path: '/backups', query })
}

function applyFilters() {
  page.value = 1
  pushQuery()
}

function resetFilters() {
  Object.assign(filters, { appId: '', kind: '', q: '', from: '', to: '' })
  page.value = 1
  router.replace({ path: '/backups' })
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
    filters.kind = query.kind ? String(query.kind) : ''
    filters.q = String(query.q || '')
    filters.from = String(query.from || '')
    filters.to = String(query.to || '')
    load()
  },
)

onMounted(load)

async function remove(row) {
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
