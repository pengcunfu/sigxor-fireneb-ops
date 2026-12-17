<template>
  <div v-if="host" class="page">
    <div class="detail-head">
      <div>
        <h2 class="detail-title">
          {{ host.name || host.hostname }}
          <el-tag :type="statusTone(host.status)" size="small">{{ statusLabel(host.status) }}</el-tag>
        </h2>
        <div class="detail-meta">
          {{ osLabel }} · {{ host.arch }} · {{ host.publicIp || 'IP 未知' }}
          · {{ host.cpuCores }} 核 · {{ fmtSize(host.memTotal) }}
          · Agent {{ host.agentVersion || '—' }}
          · 最近上报 {{ relTime(host.lastReportAt) }}
          <template v-if="host.sshHost">
            · SSH {{ host.sshUser }}@{{ host.sshHost }}:{{ host.sshPort }}
            （{{ host.hasSshPassword ? '密码' : '私钥' }}）
          </template>
          <template v-if="host.sshHost && host.tunnelState">
            · 回连隧道 {{ tunnelStateLabel }}
          </template>
        </div>
      </div>
      <div class="detail-actions">
        <el-button @click="refreshAll">刷新</el-button>
        <el-button v-if="host.sshHost" @click="termOpen = true">SSH 终端</el-button>
        <el-button v-if="host.sshHost" type="primary" :loading="installing" @click="installAgent">
          通过 SSH 安装 Agent
        </el-button>
        <el-button @click="keysOpen = true">Agent 密钥</el-button>
      </div>
    </div>

    <el-alert
      v-if="host.sshHost && host.tunnelState && host.tunnelState !== 'ready'"
      class="block"
      :type="host.tunnelState === 'error' ? 'error' : 'warning'"
      :closable="false"
      show-icon
      :title="tunnelNotice"
    />

    <el-tabs v-model="activeTab" class="host-tabs" @tab-change="onTabChange">
      <el-tab-pane label="概览" name="overview">
        <div class="overview-toolbar">
          <span class="overview-title">资源趋势</span>
          <el-select v-model="rangeHours" style="width: 120px" @change="loadHistory">
            <el-option label="最近 1 小时" :value="1" />
            <el-option label="最近 6 小时" :value="6" />
            <el-option label="最近 24 小时" :value="24" />
            <el-option label="最近 7 天" :value="168" />
          </el-select>
        </div>

        <el-row :gutter="16" class="charts">
          <el-col :span="8">
            <el-card shadow="never">
              <template #header>CPU 使用率 (%)</template>
              <LineChart :series="cpuSeries" :height="200" />
            </el-card>
          </el-col>
          <el-col :span="8">
            <el-card shadow="never">
              <template #header>内存使用率 (%)</template>
              <LineChart :series="memSeries" :height="200" />
            </el-card>
          </el-col>
          <el-col :span="8">
            <el-card shadow="never">
              <template #header>网络 (Mbps)</template>
              <LineChart :series="netSeries" :height="200" :y-formatter="bpsFmt" />
            </el-card>
          </el-col>
        </el-row>

        <el-card shadow="never" class="block">
          <template #header>磁盘</template>
          <el-table :data="disks" size="small">
            <el-table-column prop="mount" label="挂载点" min-width="140" />
            <el-table-column label="容量" width="110">
              <template #default="{ row }">{{ fmtSize(row.total) }}</template>
            </el-table-column>
            <el-table-column label="已用" width="110">
              <template #default="{ row }">{{ fmtSize(row.used) }}</template>
            </el-table-column>
            <el-table-column label="使用率" min-width="200">
              <template #default="{ row }">
                <el-progress :percentage="Math.min(100, Math.round(row.usedPct))"
                  :status="row.usedPct >= 90 ? 'exception' : row.usedPct >= 75 ? 'warning' : 'success'" />
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane :label="`进程 (${processes.length})`" name="processes">
        <el-card shadow="never" class="block">
          <div class="tab-toolbar">
            <span class="tab-hint">最近一次采集的 Top 进程</span>
            <el-button size="small" @click="loadSamples">刷新样本</el-button>
          </div>
          <el-table :data="processes" size="small" max-height="560">
            <el-table-column prop="pid" label="PID" width="90" />
            <el-table-column prop="name" label="名称" min-width="160" />
            <el-table-column prop="user" label="用户" width="130" />
            <el-table-column label="CPU%" width="90" sortable :sort-by="'cpuPercent'">
              <template #default="{ row }">{{ row.cpuPercent.toFixed(1) }}</template>
            </el-table-column>
            <el-table-column label="内存%" width="90">
              <template #default="{ row }">{{ row.memPercent.toFixed(1) }}</template>
            </el-table-column>
            <el-table-column label="RSS" width="110">
              <template #default="{ row }">{{ fmtSize(row.memRss) }}</template>
            </el-table-column>
            <el-table-column prop="cmdline" label="命令行" min-width="220" show-overflow-tooltip />
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane :label="`服务 (${activeServiceCount} 运行中)`" name="services">
        <el-card shadow="never" class="block">
          <div class="tab-toolbar">
            <el-input v-model="serviceFilter" placeholder="筛选服务名" clearable style="width: 240px" />
            <el-button size="small" @click="loadSamples">刷新样本</el-button>
          </div>
          <el-table :data="filteredServices" size="small" max-height="560">
            <el-table-column prop="name" label="名称" min-width="200" />
            <el-table-column prop="description" label="描述" min-width="200" show-overflow-tooltip />
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag :type="row.isActive ? 'success' : 'info'" size="small">
                  {{ row.isActive ? '运行中' : '已停止' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column label="自启" width="80">
              <template #default="{ row }">{{ row.enabled ? '是' : '否' }}</template>
            </el-table-column>
            <el-table-column prop="mainPid" label="PID" width="90" />
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="keysOpen" title="Agent 密钥" width="560px">
      <template v-if="newKey">
        <el-alert type="warning" :closable="false" class="key-alert" title="密钥只显示这一次，请立即复制保存" />
        <el-input :model-value="newKey" readonly>
          <template #append><el-button @click="copyText(newKey)">复制</el-button></template>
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
        <el-button @click="keysOpen = false">关闭</el-button>
        <el-button type="primary" @click="genKey">生成新密钥</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="installOpen" title="远程安装 Agent" width="640px">
      <el-alert
        v-if="installError"
        type="error"
        :closable="false"
        :title="installError"
        class="key-alert"
      />
      <el-alert
        v-else-if="installOk"
        type="success"
        :closable="false"
        :title="`已安装 ${installResult.version || ''} 并启动 ${installResult.service || 'fireneb-ops-agent'}`"
        class="key-alert"
      />
      <el-table v-loading="installing" :data="installSteps" size="small" max-height="360">
        <el-table-column prop="step" label="步骤" width="150" />
        <el-table-column label="结果" width="80">
          <template #default="{ row }">
            <el-tag :type="row.ok ? 'success' : 'danger'" size="small">{{ row.ok ? '成功' : '失败' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="detail" label="说明" />
      </el-table>
      <template #footer>
        <el-button @click="installOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <SshTerminal v-model="termOpen" :host="host" />
  </div>
  <div v-else class="page"><el-skeleton :rows="6" animated /></div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api'
import LineChart from '../components/LineChart.vue'
import SshTerminal from '../components/SshTerminal.vue'
import { copyText, fmtSize, fmtTime, relTime, statusLabel, statusTone } from '../utils'
import { ElMessage, ElMessageBox } from 'element-plus'

const route = useRoute()
const id = route.params.id

const host = ref(null)
const rangeHours = ref(24)
const cpuSeries = ref([])
const memSeries = ref([])
const netSeries = ref([])
const processes = ref([])
const services = ref([])
const serviceFilter = ref('')
const activeTab = ref('overview')
const disks = ref([])

const keysOpen = ref(false)
const keys = ref([])
const newKey = ref('')

const termOpen = ref(false)
const installOpen = ref(false)
const installing = ref(false)
const installOk = ref(false)
const installError = ref('')
const installSteps = ref([])
const installResult = ref({})

let timer = null

const osLabel = computed(() => {
  if (!host.value?.os) return '—'
  const name = { windows: 'Windows', linux: 'Linux', darwin: 'macOS' }[host.value.os] || host.value.os
  return host.value.osVersion ? `${name} ${host.value.osVersion}` : name
})
const activeServiceCount = computed(() => services.value.filter((s) => s.isActive).length)
const tunnelStateLabel = computed(
  () =>
    ({ ready: '已连接', connecting: '连接中', error: '连接失败', idle: '未启用' })[
      host.value?.tunnelState
    ] || host.value?.tunnelState,
)
const tunnelNotice = computed(() => {
  if (host.value?.tunnelState === 'error') {
    return `桌面版到该服务器的 SSH 回连隧道连接失败：${host.value.tunnelError || '未知原因'}`
  }
  return '桌面版正在建立到该服务器的 SSH 回连隧道，就绪后 agent 才能上报数据。'
})
const filteredServices = computed(() => {
  const q = serviceFilter.value.trim().toLowerCase()
  if (!q) return services.value
  return services.value.filter((s) => s.name.toLowerCase().includes(q))
})
const bpsFmt = (v) => {
  const n = Number(v) || 0
  if (n >= 1e6) return (n / 1e6).toFixed(1) + ' M'
  if (n >= 1e3) return (n / 1e3).toFixed(1) + ' K'
  return n.toFixed(0)
}

function fromISO() {
  return new Date(Date.now() - rangeHours.value * 3600 * 1000).toISOString()
}

async function loadHost() {
  try {
    const data = await api.get('/api/hosts/' + id)
    host.value = data
    disks.value = (data.latestSnapshot && data.latestSnapshot.disks) || []
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function loadHistory() {
  const from = fromISO()
  const fetchMetric = (metric, target = '') =>
    api.get(`/api/hosts/${id}/metrics/history?metric=${metric}&target=${encodeURIComponent(target)}&from=${from}`)
  try {
    const [cpu, mem, rx, tx] = await Promise.all([
      fetchMetric('cpu_usage'),
      fetchMetric('mem_usage'),
      fetchMetric('net_rx_bps'),
      fetchMetric('net_tx_bps'),
    ])
    const toMbps = (pts) => (pts || []).map((p) => ({ ts: p.ts, value: (p.value * 8) / 1e6 }))
    cpuSeries.value = [{ name: 'CPU %', points: cpu.points }]
    memSeries.value = [{ name: '内存 %', points: mem.points }]
    netSeries.value = [
      { name: '下行 Mbps', points: toMbps(rx.points) },
      { name: '上行 Mbps', points: toMbps(tx.points) },
    ]
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function loadSamples() {
  try {
    const [p, s] = await Promise.all([
      api.get(`/api/hosts/${id}/processes`),
      api.get(`/api/hosts/${id}/services`),
    ])
    processes.value = p.items || []
    services.value = s.items || []
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

async function refreshAll() {
  await Promise.all([loadHost(), loadHistory(), loadSamples()])
}

function onTabChange(name) {
  // Refresh the slower process/service samples when their tab is opened.
  if (name === 'processes' || name === 'services') loadSamples()
}

async function genKey() {
  try {
    const data = await api.post(`/api/hosts/${id}/keys`)
    newKey.value = data.key
    keys.value = await api.get(`/api/hosts/${id}/keys`).then((d) => d.items || [])
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function revoke(row) {
  await ElMessageBox.confirm('吊销后该 agent 将无法上报。', '吊销密钥')
  try {
    await api.del(`/api/hosts/${id}/keys/${row.id}`)
    keys.value = await api.get(`/api/hosts/${id}/keys`).then((d) => d.items || [])
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function installAgent() {
  let serverUrl = ''
  try {
    const runtime = await api.get('/api/runtime')
    if (runtime.desktop) {
      // Remote agents cannot reach a desktop behind NAT; they report to a
      // loopback port that the desktop forwards back over its SSH session.
      await loadHost()
      serverUrl = host.value?.agentServerUrl || ''
      if (!serverUrl) {
        ElMessage.error('该服务器的 SSH 回连隧道尚未就绪，请等待隧道连接成功后重试')
        return
      }
      await ElMessageBox.confirm(
        `将通过已登记的 SSH 信息上传并安装 fireneb-ops-agent。Agent 会通过 SSH 回连隧道上报到桌面版（${serverUrl}）。`,
        '远程安装 Agent',
        {
          type: 'warning',
          confirmButtonText: '开始安装',
          cancelButtonText: '取消',
        },
      )
    } else {
      const { value } = await ElMessageBox.prompt(
        '将通过已登记的 SSH 信息上传并安装 fireneb-ops-agent，覆盖同名二进制并重启服务。请确认远程 agent 回连本平台的地址：',
        '远程安装 Agent',
        {
          inputValue: runtime.agentServerUrl || window.location.origin,
          inputPattern: /^https?:\/\/.+/,
          inputErrorMessage: '请输入 http 或 https 地址',
          type: 'warning',
          confirmButtonText: '开始安装',
          cancelButtonText: '取消',
        },
      )
      serverUrl = value
    }
  } catch {
    return
  }
  installOpen.value = true
  installing.value = true
  installOk.value = false
  installError.value = ''
  installSteps.value = []
  installResult.value = {}
  try {
    const res = await api.post(`/api/hosts/${id}/install-agent`, { serverUrl })
    installSteps.value = res.steps || []
    installOk.value = !!res.ok
    installResult.value = res
    if (res.ok) {
      ElMessage.success('Agent 已安装并启动')
      setTimeout(refreshAll, 5000)
    } else {
      installError.value = res.error || '安装失败'
    }
  } catch (err) {
    installError.value = err.message
  } finally {
    installing.value = false
  }
}

onMounted(() => {
  refreshAll()
  timer = setInterval(loadHost, 30_000)
})
onBeforeUnmount(() => timer && clearInterval(timer))
</script>

<style scoped>
.detail-head { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 16px; }
.detail-title { margin: 0 0 6px; display: flex; align-items: center; gap: 8px; }
.detail-meta { color: var(--el-text-color-secondary); font-size: 13px; }
.detail-actions { display: flex; gap: 8px; }
.charts { margin-bottom: 16px; }
.block { margin-bottom: 16px; }
.key-alert { margin-bottom: 12px; }

.host-tabs :deep(.el-tabs__content) {
  overflow: visible;
}

.overview-toolbar,
.tab-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}

.overview-title {
  font-weight: 650;
  font-size: 14px;
}

.tab-hint {
  color: var(--db-muted);
  font-size: 12px;
}
</style>
