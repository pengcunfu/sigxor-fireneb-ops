<template>
  <div class="page">
    <div class="stat-grid">
      <StatCard label="总数" :value="stats.total" tone="info" />
      <StatCard label="有效" :value="stats.active" tone="ok" />
      <StatCard label="即将过期" :value="stats.expiring" :tone="stats.expiring > 0 ? 'warn' : 'muted'" sub="30 天内" />
      <StatCard label="已过期" :value="stats.expired" :tone="stats.expired > 0 ? 'bad' : 'muted'" />
      <StatCard label="已禁用" :value="stats.inactive" tone="muted" />
    </div>

    <div class="toolbar">
      <el-select v-model="status" clearable placeholder="状态" style="width: 130px" @change="load">
        <el-option label="有效" value="active" />
        <el-option label="即将过期" value="expiring" />
        <el-option label="已过期" value="expired" />
        <el-option label="已禁用" value="inactive" />
      </el-select>
      <el-input v-model="query" placeholder="搜索机器码 / 备注" clearable style="width: 240px"
        @keyup.enter="load" @clear="load" />
      <el-button type="primary" @click="createOpen = true">发放授权</el-button>
      <el-button @click="openAudits">审计日志</el-button>
    </div>

    <el-table v-loading="loading" :data="items">
      <el-table-column label="机器码" min-width="170" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="mono">{{ row.machineCode }}</span>
          <div v-if="row.name" class="cell-sub">{{ row.name }}</div>
        </template>
      </el-table-column>
      <el-table-column label="授权码" min-width="140" show-overflow-tooltip>
        <template #default="{ row }"><span class="mono">{{ row.licenseKey }}</span></template>
      </el-table-column>
      <el-table-column label="有效期至" width="110">
        <template #default="{ row }">{{ fmtDate(row.validUntil) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="rowTag(row)" size="small">{{ rowLabel(row) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="最近验证" width="120">
        <template #default="{ row }">{{ relTime(row.lastVerifiedAt) }}</template>
      </el-table-column>
      <el-table-column label="" width="220" align="right">
        <template #default="{ row }">
          <el-button text size="small" @click="openExtend(row)">延期</el-button>
          <el-button v-if="row.isActive" text size="small" type="warning" @click="setActive(row, false)">禁用</el-button>
          <el-button v-else text size="small" type="success" @click="setActive(row, true)">恢复</el-button>
          <el-button text size="small" type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination v-model:current-page="page" :page-size="per" :total="total"
      layout="total, prev, pager, next" class="pager" @current-change="load" />

    <el-dialog v-model="createOpen" title="发放授权" width="480px">
      <el-form label-position="top">
        <el-form-item label="机器码" required>
          <el-input v-model="form.machine_code" placeholder="客户端上报的 machine_code" />
        </el-form-item>
        <el-form-item label="备注名">
          <el-input v-model="form.name" placeholder="例如 客户A-设计部" />
        </el-form-item>
        <el-form-item label="有效天数">
          <el-input-number v-model="form.days" :min="1" :max="3650" controls-position="right" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="create">发放</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="extendOpen" title="延长有效期" width="440px">
      <el-form label-position="top">
        <el-form-item label="延长天数（从当前到期日起累计）">
          <el-input-number v-model="extendForm.days" :min="1" :max="3650" controls-position="right" />
        </el-form-item>
        <el-form-item label="或直接指定到期日">
          <el-date-picker v-model="extendForm.date" type="date" value-format="YYYY-MM-DD" placeholder="留空则按天数延长" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="extendOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="extend">确定</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="auditOpen" title="授权操作日志" width="640px">
      <el-table :data="audits" size="small" max-height="420">
        <el-table-column label="时间" width="160">
          <template #default="{ row }">{{ fmtTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column prop="username" label="操作人" width="140" />
        <el-table-column prop="action" label="动作" width="90" />
        <el-table-column prop="machineCode" label="机器码" min-width="140" show-overflow-tooltip />
        <el-table-column prop="detail" label="详情" min-width="160" show-overflow-tooltip />
      </el-table>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { fmtDate, fmtTime, relTime } from '../utils'
import StatCard from '../components/StatCard.vue'
import { ElMessage, ElMessageBox } from 'element-plus'

const items = ref([])
const total = ref(0)
const page = ref(1)
const per = 20
const loading = ref(false)
const status = ref('')
const query = ref('')
const stats = ref({ total: 0, active: 0, expiring: 0, expired: 0, inactive: 0 })

const createOpen = ref(false)
const extendOpen = ref(false)
const auditOpen = ref(false)
const audits = ref([])
const saving = ref(false)
const form = ref({ machine_code: '', name: '', days: 365 })
const extendForm = ref({ id: null, days: 30, date: '' })

function rowTag(row) {
  if (!row.isActive) return 'info'
  if (new Date(row.validUntil) < new Date()) return 'danger'
  if (new Date(row.validUntil) < new Date(Date.now() + 30 * 864e5)) return 'warning'
  return 'success'
}

function rowLabel(row) {
  if (!row.isActive) return '已禁用'
  if (new Date(row.validUntil) < new Date()) return '已过期'
  if (new Date(row.validUntil) < new Date(Date.now() + 30 * 864e5)) return '即将过期'
  return '有效'
}

async function load() {
  loading.value = true
  try {
    const params = new URLSearchParams({ page: String(page.value), per: String(per) })
    if (status.value) params.set('status', status.value)
    if (query.value) params.set('q', query.value)
    const [list, st] = await Promise.all([
      api.get('/api/licenses?' + params),
      api.get('/api/licenses/stats'),
    ])
    items.value = list.items || []
    total.value = list.total || 0
    stats.value = st
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    loading.value = false
  }
}

async function create() {
  if (!form.value.machine_code.trim()) {
    ElMessage.warning('请填写机器码')
    return
  }
  saving.value = true
  try {
    await api.post('/api/licenses', form.value)
    createOpen.value = false
    form.value = { machine_code: '', name: '', days: 365 }
    load()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    saving.value = false
  }
}

function openExtend(row) {
  extendForm.value = { id: row.id, days: 30, date: '' }
  extendOpen.value = true
}

async function extend() {
  saving.value = true
  try {
    const body = extendForm.value.date ? { valid_until: extendForm.value.date } : { days: extendForm.value.days }
    await api.post(`/api/licenses/${extendForm.value.id}/extend`, body)
    extendOpen.value = false
    load()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    saving.value = false
  }
}

async function setActive(row, active) {
  await ElMessageBox.confirm(active ? '恢复该授权？' : '禁用后客户端验证将返回授权无效。', active ? '恢复授权' : '禁用授权')
  try {
    await api.post(`/api/licenses/${row.id}/${active ? 'restore' : 'revoke'}`)
    load()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function remove(row) {
  await ElMessageBox.confirm(`删除「${row.machineCode}」的授权？该操作不可恢复。`, '删除授权', { type: 'warning' })
  try {
    await api.del('/api/licenses/' + row.id)
    load()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function openAudits() {
  try {
    const data = await api.get('/api/license-audits?limit=200')
    audits.value = data.items || []
    auditOpen.value = true
  } catch (err) {
    ElMessage.error(err.message)
  }
}

onMounted(load)
</script>

<style scoped>
.toolbar { display: flex; gap: 12px; margin: 16px 0; align-items: center; }
.pager { margin-top: 16px; justify-content: flex-end; }
.cell-sub { font-size: 12px; color: var(--el-text-color-secondary); }
.mono { font-family: var(--el-font-family-mono, monospace); font-size: 12px; }
</style>
