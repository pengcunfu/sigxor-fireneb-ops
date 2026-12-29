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

    <div v-loading="loading" class="host-grid">
      <el-card
        v-for="row in items"
        :key="row.id"
        shadow="never"
        class="host-card"
        @click="goDetail(row)"
      >
        <div class="host-head">
          <div class="host-title">
            <strong>{{ row.name || row.hostname }}</strong>
            <span v-if="row.hostname" class="cell-sub">{{ row.hostname }}</span>
          </div>
          <el-tag :type="statusTone(row.status)" size="small">{{ statusLabel(row.status) }}</el-tag>
        </div>

        <div class="host-facts">
          <div><span class="fact-label">系统</span>{{ osLabel(row) }}<span class="fact-sub">{{ row.arch }}</span></div>
          <div><span class="fact-label">IP</span>{{ row.publicIp || '—' }}</div>
          <div>
            <span class="fact-label">配置</span>
            {{ row.cpuCores ? `${row.cpuCores} 核 · ${fmtSize(row.memTotal)}` : '—' }}
          </div>
          <div><span class="fact-label">Agent</span>{{ row.agentVersion || '—' }}</div>
          <div class="fact-wide"><span class="fact-label">最近上报</span>{{ relTime(row.lastReportAt) }}</div>
        </div>

        <div v-if="row.sshHost" class="host-ssh">
          SSH {{ row.sshUser }}@{{ row.sshHost }}:{{ row.sshPort }}
        </div>

        <div class="host-tags">
          <el-tag v-for="t in row.tags" :key="t" size="small" class="tag-gap">{{ t }}</el-tag>
        </div>

        <div class="host-actions" @click.stop>
          <el-button text size="small" @click="goDetail(row)">详情</el-button>
          <el-button v-if="row.sshHost" text size="small" @click="openTerminal(row)">终端</el-button>
          <el-button v-if="row.enabled" text size="small" type="danger" @click="archive(row)">停用</el-button>
        </div>
      </el-card>
      <el-empty v-if="!loading && items.length === 0" class="host-empty" description="还没有服务器" />
    </div>

    <el-pagination
      v-model:current-page="page"
      :page-size="per"
      :total="total"
      layout="total, prev, pager, next"
      class="pager"
      @current-change="load"
    />

    <el-dialog v-model="createOpen" title="新建服务器" width="520px">
      <el-form label-position="top">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="例如 web-1" />
        </el-form-item>
        <el-form-item label="标签">
          <el-input v-model="form.tags" placeholder="逗号分隔，例如 prod,internal" />
        </el-form-item>
        <el-form-item label="SSH 地址" required>
          <el-input v-model="form.sshHost" placeholder="例如 10.0.0.12 或 web-1.example.com" />
        </el-form-item>
        <el-form-item label="SSH 端口">
          <el-input-number v-model="form.sshPort" :min="1" :max="65535" />
        </el-form-item>
        <el-form-item label="SSH 用户名" required>
          <el-input v-model="form.sshUser" placeholder="例如 root" />
        </el-form-item>
        <el-form-item label="SSH 认证方式">
          <el-radio-group v-model="form.sshAuth">
            <el-radio value="password">密码</el-radio>
            <el-radio value="key">私钥</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item v-if="form.sshAuth === 'password'" label="SSH 密码" required>
          <el-input v-model="form.sshPassword" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-form-item v-else label="SSH 私钥" required>
          <el-input
            v-model="form.sshPrivateKey"
            type="textarea"
            :rows="5"
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
          />
        </el-form-item>
        <el-form-item label="掉线判定秒数">
          <el-input-number v-model="form.offlineAfterSec" :min="30" :step="30" />
          <span class="form-hint">agent 超过该时间未上报即标记掉线</span>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.note" type="textarea" :rows="2" />
        </el-form-item>
        <div class="form-hint">SSH 密码和私钥加密后保存，接口不会回传明文。</div>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="create">创建并生成密钥</el-button>
      </template>
    </el-dialog>

    <SshTerminal v-model="termOpen" :host="termHost" />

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
import SshTerminal from '../components/SshTerminal.vue'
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
const emptyForm = () => ({
  name: '',
  tags: '',
  offlineAfterSec: 120,
  note: '',
  sshHost: '',
  sshPort: 22,
  sshUser: '',
  sshAuth: 'password',
  sshPassword: '',
  sshPrivateKey: '',
})
const form = ref(emptyForm())

const termOpen = ref(false)
const termHost = ref(null)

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

function openTerminal(row) {
  termHost.value = row
  termOpen.value = true
}

async function create() {
  const f = form.value
  if (!f.name.trim()) {
    ElMessage.warning('请填写名称')
    return
  }
  if (!f.sshHost.trim()) {
    ElMessage.warning('请填写 SSH 地址')
    return
  }
  if (!f.sshUser.trim()) {
    ElMessage.warning('请填写 SSH 用户名')
    return
  }
  if (f.sshAuth === 'password' && !f.sshPassword) {
    ElMessage.warning('请填写 SSH 密码')
    return
  }
  if (f.sshAuth === 'key' && !f.sshPrivateKey.trim()) {
    ElMessage.warning('请填写 SSH 私钥')
    return
  }
  creating.value = true
  try {
    const tags = f.tags.split(',').map((t) => t.trim()).filter(Boolean)
    const created = await api.post('/api/hosts', {
      name: f.name.trim(),
      tags,
      offlineAfterSec: f.offlineAfterSec,
      note: f.note,
      sshHost: f.sshHost.trim(),
      sshPort: f.sshPort,
      sshUser: f.sshUser.trim(),
      sshPassword: f.sshAuth === 'password' ? f.sshPassword : '',
      sshPrivateKey: f.sshAuth === 'key' ? f.sshPrivateKey : '',
    })
    createOpen.value = false
    form.value = emptyForm()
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

.host-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(310px, 1fr));
  gap: 16px;
  min-height: 120px;
}
.host-card {
  cursor: pointer;
  border: 1px solid var(--db-border-soft);
  border-radius: 12px;
  transition: border-color 160ms ease, box-shadow 160ms ease;
}
.host-card:hover {
  border-color: #cbd5e1;
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.08);
}
.host-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.host-title { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.host-title strong { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.host-facts { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 16px; margin-top: 14px; font-size: 12.5px; }
.fact-wide { grid-column: 1 / -1; }
.fact-label { margin-right: 8px; color: var(--el-text-color-secondary); }
.fact-sub { margin-left: 6px; color: var(--el-text-color-secondary); font-size: 12px; }
.host-ssh {
  margin-top: 12px;
  padding: 6px 8px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.035);
  color: var(--el-text-color-secondary);
  font-family: var(--db-mono);
  font-size: 12px;
  word-break: break-all;
}
.host-tags { min-height: 22px; margin-top: 10px; }
.host-actions {
  display: flex;
  justify-content: flex-end;
  gap: 2px;
  margin-top: 8px;
  padding-top: 6px;
  border-top: 1px solid var(--db-border-soft);
}
.host-empty { grid-column: 1 / -1; }
.key-alert { margin-bottom: 12px; }
.form-hint { margin-left: 8px; font-size: 12px; color: var(--el-text-color-secondary); }
</style>
