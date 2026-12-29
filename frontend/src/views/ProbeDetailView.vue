<template>
  <div class="page">
    <div v-if="loading" class="loading-box"><el-skeleton :rows="6" animated /></div>
    <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" />

    <template v-else-if="probe">
      <div class="page-toolbar detail-head">
        <div class="detail-title">
          <el-button text :icon="ArrowLeft" @click="router.push('/probes')">返回</el-button>
          <div>
            <div class="title-row">
              <h2>{{ probe.name }}</h2>
              <StatusTag :status="probe.enabled ? probe.status : 'disabled'" />
            </div>
            <div class="muted small">
              <router-link v-if="probe.appId" :to="`/apps/${probe.appId}`" class="strong-link">{{ appName(probe.appId) }}</router-link>
              <span v-else>未关联应用</span>
            </div>
          </div>
        </div>
        <div class="row-actions">
          <el-button type="primary" :icon="Refresh" @click="check">立即检查</el-button>
          <el-button :icon="Edit" @click="dialogOpen = true">编辑</el-button>
          <el-button type="danger" plain @click="remove">删除</el-button>
        </div>
      </div>

      <el-card shadow="never" class="panel-card">
        <template #header><span class="panel-title">探针信息</span></template>
        <el-descriptions :column="2" border>
          <el-descriptions-item label="类型">{{ probe.kind }} {{ probe.method || '' }}</el-descriptions-item>
          <el-descriptions-item label="目标"><span class="mono">{{ probe.target }}</span></el-descriptions-item>
          <el-descriptions-item label="期望状态码">{{ probe.expectedStatus || '2xx / 3xx' }}</el-descriptions-item>
          <el-descriptions-item label="检查间隔">{{ probe.intervalSec }} 秒</el-descriptions-item>
          <el-descriptions-item label="超时">{{ probe.timeoutMs }} ms</el-descriptions-item>
          <el-descriptions-item label="失败阈值">{{ probe.failureThreshold }} 次</el-descriptions-item>
          <el-descriptions-item label="最近延迟">{{ probe.lastCheckedAt ? `${probe.lastLatencyMs} ms` : '—' }}</el-descriptions-item>
          <el-descriptions-item label="最近成功">{{ probe.lastOkAt ? fmtTime(probe.lastOkAt) : '—' }}</el-descriptions-item>
        </el-descriptions>
        <el-alert
          v-if="probe.lastError"
          class="probe-error"
          type="error"
          :closable="false"
          show-icon
          :title="`最近错误：${probe.lastError}`"
        />
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header><span class="panel-title">检查记录</span></template>
        <el-table :data="results" empty-text="还没有检查记录。">
          <el-table-column label="时间" width="180">
            <template #default="{ row }"><span class="muted small">{{ fmtTime(row.checkedAt) }}</span></template>
          </el-table-column>
          <el-table-column label="结果" width="90">
            <template #default="{ row }">
              <el-tag :type="row.ok ? 'success' : 'danger'" effect="light" round>{{ row.ok ? '成功' : '失败' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="状态码" width="90">
            <template #default="{ row }">{{ row.statusCode || '—' }}</template>
          </el-table-column>
          <el-table-column label="延迟" width="100">
            <template #default="{ row }">{{ row.latencyMs }} ms</template>
          </el-table-column>
          <el-table-column label="错误" min-width="240">
            <template #default="{ row }"><span class="muted small">{{ row.error || '—' }}</span></template>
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

      <ProbeFormDialog v-model="dialogOpen" :probe="probe" @saved="load" />
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft, Edit, Refresh } from '@element-plus/icons-vue'
import { api } from '../api'
import ProbeFormDialog from '../components/ProbeFormDialog.vue'
import StatusTag from '../components/StatusTag.vue'
import { appName, appsCache } from '../store'
import { fmtTime, num } from '../utils'

const route = useRoute()
const router = useRouter()
const id = computed(() => Number(route.params.id))

const probe = ref(null)
const results = ref([])
const total = ref(0)
const page = ref(num(route.query.page, 1))
const per = ref(num(route.query.per, 20))
const loading = ref(true)
const error = ref('')
const dialogOpen = ref(false)

async function load() {
  loading.value = true
  try {
    await appsCache()
    const [probeData, resultData] = await Promise.all([
      api.get(`/api/probes/${id.value}`),
      api.get(`/api/probes/${id.value}/results?page=${page.value}&per=${per.value}`),
    ])
    probe.value = probeData
    results.value = resultData.items
    total.value = resultData.total
    error.value = ''
  } catch (err) {
    if (err.message !== 'unauthorized') error.value = err.message
  } finally {
    loading.value = false
  }
}

function goPage(p) {
  page.value = p
  router.replace({ path: `/probes/${id.value}`, query: { page: String(p), per: String(per.value) } })
}

watch(
  () => route.query.page,
  (value) => {
    page.value = num(value, 1)
    load()
  },
)

onMounted(load)
watch(id, load)

async function check() {
  try {
    const data = await api.post(`/api/probes/${id.value}/check`)
    const outcome = data.outcome || {}
    if (outcome.ok) ElMessage.success(`检查成功 · ${outcome.latencyMs || 0} ms`)
    else ElMessage.error(`检查失败：${outcome.error || '未知错误'}`)
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function remove() {
  try {
    await ElMessageBox.confirm('探针及其历史检查结果会被删除。', '删除探针', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
    await api.del(`/api/probes/${id.value}`)
    ElMessage.success('探针已删除')
    router.push('/probes')
  } catch (err) {
    if (err !== 'cancel' && err !== 'close' && err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}
</script>

<style scoped>
.probe-error {
  margin-top: 14px;
}
</style>
