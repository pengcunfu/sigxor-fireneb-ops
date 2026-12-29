<template>
  <div class="page">
    <div class="toolbar">
      <span class="muted">指标告警在服务端评估：连续 N 个周期越限才触发，恢复后自动产生恢复事件，均走 Webhook 通知。</span>
      <el-button type="primary" @click="openCreate">新建规则</el-button>
    </div>

    <el-table v-loading="loading" :data="items">
      <el-table-column prop="name" label="名称" min-width="150" />
      <el-table-column label="范围" width="120">
        <template #default="{ row }">{{ row.hostName || '全部服务器' }}</template>
      </el-table-column>
      <el-table-column label="条件" min-width="200">
        <template #default="{ row }">
          {{ metricLabel(row.metric, row.target) }} {{ opLabel(row.operator) }} {{ row.threshold }}
        </template>
      </el-table-column>
      <el-table-column label="持续周期" width="90">
        <template #default="{ row }">{{ row.durationTicks }}</template>
      </el-table-column>
      <el-table-column label="级别" width="90">
        <template #default="{ row }">
          <el-tag :type="severityTone(row.severity)" size="small">{{ SEVERITY_LABEL[row.severity] || row.severity }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="90">
        <template #default="{ row }">
          <el-tag :type="row.enabled ? 'success' : 'info'" size="small">{{ row.enabled ? '启用' : '停用' }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="" width="180" align="right">
        <template #default="{ row }">
          <el-button text size="small" @click="toggle(row)">{{ row.enabled ? '停用' : '启用' }}</el-button>
          <el-button text size="small" @click="openEdit(row)">编辑</el-button>
          <el-button text size="small" type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogOpen" :title="form.id ? '编辑规则' : '新建规则'" width="520px">
      <el-form label-position="top">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="例如 CPU 过高" />
        </el-form-item>
        <el-form-item label="范围">
          <el-select v-model="form.hostId" clearable placeholder="全部服务器" style="width: 100%">
            <el-option v-for="h in hosts" :key="h.id" :label="h.name || h.hostname" :value="h.id" />
          </el-select>
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="指标" required>
              <el-select v-model="form.metric" style="width: 100%" @change="form.target = ''">
                <el-option v-for="m in METRICS" :key="m.value" :label="m.label" :value="m.value" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item v-if="form.metric === 'disk_used_percent'" label="挂载点（空=全部）">
              <el-input v-model="form.target" placeholder="例如 C:\ 或 /" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="8">
            <el-form-item label="比较" required>
              <el-select v-model="form.operator" style="width: 100%">
                <el-option label=">" value="gt" /><el-option label="≥" value="ge" />
                <el-option label="<" value="lt" /><el-option label="≤" value="le" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="阈值" required>
              <el-input-number v-model="form.threshold" :step="1" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="持续周期">
              <el-input-number v-model="form.durationTicks" :min="1" :max="120" controls-position="right" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="级别">
          <el-select v-model="form.severity" style="width: 100%">
            <el-option label="信息" value="info" /><el-option label="警告" value="warning" /><el-option label="严重" value="critical" />
          </el-select>
        </el-form-item>
        <el-form-item label="恢复时通知">
          <el-switch v-model="form.notifyOnResolve" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { api } from '../api'
import { SEVERITY_LABEL, severityTone } from '../utils'
import { ElMessage, ElMessageBox } from 'element-plus'

const METRICS = [
  { value: 'cpu_usage', label: 'CPU 使用率 (%)' },
  { value: 'mem_usage', label: '内存使用率 (%)' },
  { value: 'load1', label: '负载 load1' },
  { value: 'load5', label: '负载 load5' },
  { value: 'load15', label: '负载 load15' },
  { value: 'net_rx_bps', label: '下行流量 (B/s)' },
  { value: 'net_tx_bps', label: '上行流量 (B/s)' },
  { value: 'disk_used_percent', label: '磁盘使用率 (%)' },
]

const items = ref([])
const hosts = ref([])
const loading = ref(false)
const dialogOpen = ref(false)
const saving = ref(false)
const form = ref(defaultForm())

function defaultForm() {
  return {
    id: null, name: '', hostId: null, metric: 'cpu_usage', target: '',
    operator: 'gt', threshold: 90, durationTicks: 3,
    severity: 'warning', notifyOnResolve: true, enabled: true,
  }
}

function metricLabel(metric, target) {
  const m = METRICS.find((x) => x.value === metric)
  return (m ? m.label : metric) + (metric === 'disk_used_percent' && target ? ` ${target}` : '')
}

function opLabel(op) {
  return { gt: '>', ge: '≥', lt: '<', le: '≤' }[op] || op
}

async function load() {
  loading.value = true
  try {
    const [rules, hostList] = await Promise.all([
      api.get('/api/metric-rules'),
      api.get('/api/hosts?per=100'),
    ])
    items.value = rules.items || []
    hosts.value = hostList.items || []
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    loading.value = false
  }
}

function openCreate() {
  form.value = defaultForm()
  dialogOpen.value = true
}

function openEdit(row) {
  form.value = { ...row }
  dialogOpen.value = true
}

async function save() {
  if (!form.value.name.trim()) {
    ElMessage.warning('请填写名称')
    return
  }
  saving.value = true
  try {
    if (form.value.id) {
      await api.put('/api/metric-rules/' + form.value.id, form.value)
    } else {
      await api.post('/api/metric-rules', form.value)
    }
    dialogOpen.value = false
    load()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    saving.value = false
  }
}

async function toggle(row) {
  try {
    await api.put('/api/metric-rules/' + row.id, { ...row, enabled: !row.enabled })
    load()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function remove(row) {
  await ElMessageBox.confirm(`删除规则「${row.name}」？`, '删除规则')
  try {
    await api.del('/api/metric-rules/' + row.id)
    load()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

onMounted(load)
</script>

<style scoped>
.toolbar { display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; }
</style>
