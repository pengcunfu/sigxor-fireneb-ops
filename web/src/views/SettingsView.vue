<template>
  <div class="page">
    <div v-if="loading" class="loading-box"><el-skeleton :rows="8" animated /></div>
    <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" />

    <template v-else>
      <el-tabs v-model="activeTab" class="settings-tabs">
        <el-tab-pane label="基础设置" name="general">
      <el-form label-position="top" class="settings-form">
        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">站点</span></template>
          <el-form-item label="站点名称">
            <el-input v-model="settingsForm.site_name" maxlength="64" show-word-limit style="max-width: 380px" />
          </el-form-item>
        </el-card>

        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">通知</span></template>
          <el-row :gutter="16">
            <el-col :xs="24" :sm="8">
              <el-form-item label="启用通知">
                <el-switch v-model="settingsForm.notify_enabled" active-text="启用" inactive-text="关闭" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="8">
              <el-form-item label="最低级别">
                <el-select v-model="settingsForm.notify_min_severity" style="width: 100%">
                  <el-option label="信息" value="info" />
                  <el-option label="警告" value="warning" />
                  <el-option label="严重" value="critical" />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
          <el-form-item label="Webhook URL">
            <el-input v-model="settingsForm.webhook_url" placeholder="https://example.com/hooks/databak" />
          </el-form-item>
          <el-alert
            type="info"
            :closable="false"
            show-icon
            title="事件产生后异步 POST JSON 到该地址；4xx 视为拒收，5xx 与网络错误会自动重试。"
          />
          <div class="form-actions">
            <el-button :loading="testingWebhook" @click="testWebhook">发送测试通知</el-button>
          </div>
        </el-card>

        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">数据保留</span></template>
          <el-row :gutter="16">
            <el-col :xs="24" :sm="12">
              <el-form-item label="探针结果保留天数">
                <el-input-number v-model="settingsForm.probe_result_retention_days" :min="0" :max="3650" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="事件保留天数（仅清理已确认）">
                <el-input-number v-model="settingsForm.event_retention_days" :min="0" :max="3650" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="服务器快照保留天数">
                <el-input-number v-model="settingsForm.host_snapshot_retention_days" :min="0" :max="365" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="服务器进程样本保留天数">
                <el-input-number v-model="settingsForm.host_process_retention_days" :min="0" :max="365" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="服务器服务状态保留天数">
                <el-input-number v-model="settingsForm.host_service_retention_days" :min="0" :max="365" controls-position="right" />
              </el-form-item>
            </el-col>
          </el-row>
          <el-alert type="info" :closable="false" show-icon title="0 表示永久保留。备份文件的保留策略按应用单独配置。" />
        </el-card>

      </el-form>
      <div class="save-row">
        <el-button type="primary" :loading="savingSettings" @click="saveSettings">保存设置</el-button>
      </div>
        </el-tab-pane>

        <el-tab-pane label="应用与 Agent" name="apps">
      <el-form label-position="top" class="settings-form">
        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">上传限制</span></template>
          <el-form-item label="单文件上限（字节）">
            <el-input-number
              v-model="settingsForm.max_upload_bytes"
              :min="1"
              :max="1099511627776"
              :step="1048576"
              controls-position="right"
              style="width: 280px"
            />
          </el-form-item>
          <el-alert
            type="info"
            :closable="false"
            show-icon
            title="默认 2 GiB。修改后立即生效；本地后端的反向代理请求体限制也要同步放大。COS 直传单文件上限为 5 GiB。"
          />
        </el-card>

        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">Agent 安装包</span></template>
          <div class="form-hint" style="margin-bottom: 10px">
            供服务器详情页「通过 SSH 安装 Agent」使用。文件名格式：
            fireneb-ops-agent-&lt;版本&gt;-&lt;os&gt;-&lt;arch&gt;[.exe]。
          </div>
          <div class="form-actions" style="margin-top: 0">
            <el-upload
              ref="uploadRef"
              :auto-upload="false"
              :limit="1"
              :on-change="onAgentFileChange"
              :on-remove="() => (agentFile = null)"
            >
              <el-button>选择文件</el-button>
            </el-upload>
            <el-button type="primary" :loading="uploadingAgent" @click="uploadAgent">上传</el-button>
          </div>
          <el-table :data="agentUpdates" size="small" empty-text="还没有上传安装包">
            <el-table-column prop="filename" label="文件" min-width="260" />
            <el-table-column prop="version" label="版本" width="100" />
            <el-table-column label="平台" width="130">
              <template #default="{ row }">{{ row.os }}/{{ row.arch }}</template>
            </el-table-column>
            <el-table-column label="大小" width="100">
              <template #default="{ row }">{{ fmtSize(row.size) }}</template>
            </el-table-column>
            <el-table-column label="" width="80" align="right">
              <template #default="{ row }">
                <el-button text size="small" type="danger" @click="removeAgentUpdate(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>

        <el-card shadow="never" class="panel-card">
          <template #header><span class="panel-title">新建应用默认值</span></template>
          <el-row :gutter="16">
            <el-col :xs="24" :sm="8">
              <el-form-item label="保留份数">
                <el-input-number v-model="settingsForm.default_retention_count" :min="0" :max="10000" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="8">
              <el-form-item label="保留天数">
                <el-input-number v-model="settingsForm.default_retention_days" :min="0" :max="3650" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="8">
              <el-form-item label="心跳超时（秒）">
                <el-input-number v-model="settingsForm.default_heartbeat_timeout_sec" :min="0" :max="86400" controls-position="right" />
              </el-form-item>
            </el-col>
          </el-row>
          <el-alert type="info" :closable="false" show-icon title="这些只影响之后新建的应用，已有应用请在应用详情中修改。" />
        </el-card>
      </el-form>

      <div class="save-row">
        <el-button type="primary" :loading="savingSettings" @click="saveSettings">保存设置</el-button>
      </div>
        </el-tab-pane>

        <el-tab-pane label="备份存储" name="storage">
      <el-form label-position="top" class="settings-form">
        <el-card shadow="never" class="panel-card">
          <template #header>
            <div class="panel-head">
              <span class="panel-title">备份存储</span>
              <el-tag type="primary" effect="light" round>
                {{ storage.info?.kind === 'cos' ? '腾讯云 COS' : '本地文件系统' }}
              </el-tag>
            </div>
          </template>

          <el-alert
            v-if="storage.error"
            type="error"
            :closable="false"
            show-icon
            :title="`当前存储未就绪：${storage.error}`"
            class="block-alert"
          />

          <el-row :gutter="16">
            <el-col :xs="24" :sm="12">
              <el-form-item label="存储后端">
                <el-select v-model="storageForm.backend" style="width: 100%">
                  <el-option label="本地文件系统（开发 / 单机）" value="local" />
                  <el-option label="腾讯云 COS（推荐）" value="cos" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="12">
              <el-form-item label="下载预签名有效期（秒）">
                <el-input-number v-model="storageForm.presignTtlSeconds" :min="30" :max="3600" controls-position="right" style="width: 180px" />
              </el-form-item>
            </el-col>
          </el-row>

          <template v-if="storageForm.backend === 'local'">
            <el-form-item label="本地目录">
              <el-input v-model="storageForm.localDir" placeholder="./data/blobs" />
            </el-form-item>
            <el-alert type="info" :closable="false" show-icon title="本地模式下列表与下载都经过 Go 进程，适合开发或单机试用。" />
          </template>

          <template v-else>
            <el-row :gutter="16">
              <el-col :xs="24" :sm="12">
                <el-form-item label="SecretId">
                  <el-input v-model="storageForm.cos.secretId" autocomplete="off" />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="SecretKey">
                  <el-input
                    v-model="storageForm.cos.secretKey"
                    type="password"
                    show-password
                    autocomplete="new-password"
                    :placeholder="storage.cos?.secretKeySet ? '已保存，留空则不修改' : '请输入 SecretKey'"
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="存储桶">
                  <el-input v-model="storageForm.cos.bucket" placeholder="databak-1250000000" />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="地域">
                  <el-input v-model="storageForm.cos.region" placeholder="ap-guangzhou" />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="Endpoint（可选）">
                  <el-input v-model="storageForm.cos.endpoint" placeholder="cos.accelerate.myqcloud.com" />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="对象前缀">
                  <el-input v-model="storageForm.cos.prefix" placeholder="databak/" />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="服务端加密（可选）">
                  <el-select v-model="storageForm.cos.sse" style="width: 100%">
                    <el-option label="不加密" value="" />
                    <el-option label="AES256（COS 托管密钥）" value="AES256" />
                  </el-select>
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="12">
                <el-form-item label="存储类型（可选）">
                  <el-select v-model="storageForm.cos.storageClass" style="width: 100%">
                    <el-option label="标准（默认）" value="" />
                    <el-option v-for="v in ['STANDARD', 'STANDARD_IA', 'ARCHIVE', 'DEEP_ARCHIVE']" :key="v" :label="v" :value="v" />
                  </el-select>
                </el-form-item>
              </el-col>
            </el-row>
            <el-alert
              type="success"
              :closable="false"
              show-icon
              title="COS 后端使用直传：应用脚本和后台页面把文件直接写入存储桶，平台只保存元数据，不占用服务器带宽。"
            />
            <el-alert
              type="warning"
              :closable="false"
              show-icon
              class="block-alert"
              title="浏览器直传需要在桶上配置 CORS：允许本站点来源、方法 PUT、请求头 Content-Type（启用加密或存储类型时还需 x-cos-server-side-encryption、x-cos-storage-class）。"
            />
          </template>

          <el-descriptions :column="3" border class="storage-info">
            <el-descriptions-item label="当前生效">
              {{ storage.info?.kind === 'cos' ? '腾讯云 COS' : '本地文件系统' }}
            </el-descriptions-item>
            <el-descriptions-item label="位置">{{ storage.info?.location || '未就绪' }}</el-descriptions-item>
            <el-descriptions-item label="前缀">{{ storage.info?.prefix || '—' }}</el-descriptions-item>
            <el-descriptions-item label="下载预签名">
              {{ storage.info?.presigned ? `${storage.info.presignTtlSeconds} 秒` : '不适用' }}
            </el-descriptions-item>
            <el-descriptions-item label="上传方式">
              {{ storage.info?.directUpload ? '直传，不经过平台' : 'multipart，经平台中转' }}
            </el-descriptions-item>
            <el-descriptions-item label="切换限制">
              有备份或进行中的直传时拒绝
            </el-descriptions-item>
          </el-descriptions>

          <div class="form-actions">
            <el-button type="primary" :loading="savingStorage" @click="saveStorage">保存存储配置</el-button>
            <el-button :loading="testingStorage" @click="testStorage">测试存储读写</el-button>
          </div>
          <el-alert
            type="info"
            :closable="false"
            show-icon
            class="block-alert"
            title="已有备份时，切换后端 / 桶 / 地域 / 前缀会被拒绝，避免旧备份下载失效；仅更换密钥、加密方式、存储类型不受影响。"
          />
        </el-card>
      </el-form>
        </el-tab-pane>

        <el-tab-pane label="账号安全" name="security">
      <el-card shadow="never" class="panel-card">
        <template #header><span class="panel-title">修改密码</span></template>
        <el-form label-position="top">
          <el-row :gutter="16">
            <el-col :xs="24" :sm="8">
              <el-form-item label="当前密码">
                <el-input v-model="passwordForm.currentPassword" type="password" show-password autocomplete="current-password" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="8">
              <el-form-item label="新密码">
                <el-input v-model="passwordForm.newPassword" type="password" show-password autocomplete="new-password" />
              </el-form-item>
            </el-col>
            <el-col :xs="24" :sm="8">
              <el-form-item label="确认新密码">
                <el-input v-model="passwordForm.confirmPassword" type="password" show-password autocomplete="new-password" />
              </el-form-item>
            </el-col>
          </el-row>
          <el-button :loading="savingPassword" @click="changePassword">修改密码</el-button>
        </el-form>
      </el-card>
        </el-tab-pane>

        <el-tab-pane label="接口与文档" name="docs">
      <el-card shadow="never" class="panel-card">
        <template #header><span class="panel-title">接口与文档</span></template>
        <div class="doc-links">
          <a href="/docs/api" target="_blank" rel="noreferrer" class="doc-card">
            <span class="doc-title">API 文档</span>
            <span class="doc-desc">开放 API 与管理 API 的字段、错误码与示例</span>
          </a>
          <a href="/docs/deploy" target="_blank" rel="noreferrer" class="doc-card">
            <span class="doc-title">部署文档</span>
            <span class="doc-desc">systemd、Nginx、COS 权限与 CORS 配置</span>
          </a>
          <a href="/api/openapi.yaml" target="_blank" rel="noreferrer" class="doc-card">
            <span class="doc-title">OpenAPI 3</span>
            <span class="doc-desc">运行时可直接访问的 openapi.yaml</span>
          </a>
        </div>
        <div class="hint-line">
          开放 API 使用 <span class="mono">X-API-Key</span> 认证；管理 API 使用登录后的 JWT。
        </div>
      </el-card>
        </el-tab-pane>
      </el-tabs>
    </template>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api } from '../api'
import { applyTitle } from '../router'
import { refreshSettings, store } from '../store'
import { fmtSize } from '../utils'

const loading = ref(true)
const error = ref('')
const activeTab = ref('general')

const settingsForm = reactive({
  site_name: '炎序星图一体化运维中心',
  notify_enabled: true,
  notify_min_severity: 'warning',
  webhook_url: '',
  probe_result_retention_days: 7,
  event_retention_days: 90,
  host_snapshot_retention_days: 7,
  host_process_retention_days: 2,
  host_service_retention_days: 3,
  max_upload_bytes: 2147483648,
  default_retention_count: 20,
  default_retention_days: 30,
  default_heartbeat_timeout_sec: 180,
})

const storage = reactive({ backend: 'local', localDir: '', cos: {}, info: null, error: '' })
const storageForm = reactive({
  backend: 'local',
  localDir: '',
  presignTtlSeconds: 300,
  cos: {
    secretId: '',
    secretKey: '',
    bucket: '',
    region: 'ap-guangzhou',
    endpoint: '',
    prefix: 'databak/',
    sse: '',
    storageClass: '',
  },
})

const passwordForm = reactive({ currentPassword: '', newPassword: '', confirmPassword: '' })

const savingSettings = ref(false)
const savingStorage = ref(false)
const savingPassword = ref(false)
const testingWebhook = ref(false)
const testingStorage = ref(false)

const agentUpdates = ref([])
const agentFile = ref(null)
const uploadingAgent = ref(false)
const uploadRef = ref(null)

async function load() {
  loading.value = true
  try {
    const [s, cfg] = await Promise.all([api.get('/api/settings'), api.get('/api/storage/config')])
    Object.assign(settingsForm, {
      site_name: s.site_name || '炎序星图一体化运维中心',
      notify_enabled: s.notify_enabled !== 'false',
      notify_min_severity: s.notify_min_severity || 'warning',
      webhook_url: s.webhook_url || '',
      probe_result_retention_days: Number(s.probe_result_retention_days || 0),
      event_retention_days: Number(s.event_retention_days || 0),
      host_snapshot_retention_days: Number(s.host_snapshot_retention_days || 0),
      host_process_retention_days: Number(s.host_process_retention_days || 0),
      host_service_retention_days: Number(s.host_service_retention_days || 0),
      max_upload_bytes: Number(s.max_upload_bytes || 0),
      default_retention_count: Number(s.default_retention_count || 0),
      default_retention_days: Number(s.default_retention_days || 0),
      default_heartbeat_timeout_sec: Number(s.default_heartbeat_timeout_sec || 0),
    })

    Object.assign(storage, {
      backend: cfg.backend || 'local',
      localDir: cfg.localDir || '',
      cos: cfg.cos || {},
      info: cfg.info || null,
      error: cfg.error || '',
    })
    Object.assign(storageForm, {
      backend: cfg.backend || 'local',
      localDir: cfg.localDir || '',
      presignTtlSeconds: Number(cfg.cos?.presignTtlSeconds || 300),
      cos: {
        secretId: cfg.cos?.secretId || '',
        secretKey: '',
        bucket: cfg.cos?.bucket || '',
        region: cfg.cos?.region || 'ap-guangzhou',
        endpoint: cfg.cos?.endpoint || '',
        prefix: cfg.cos?.prefix || 'databak/',
        sse: cfg.cos?.sse || '',
        storageClass: cfg.cos?.storageClass || '',
      },
    })
    error.value = ''
  } catch (err) {
    if (err.message !== 'unauthorized') error.value = err.message
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  load()
  loadAgentUpdates()
})

async function loadAgentUpdates() {
  try {
    const data = await api.get('/api/updates')
    agentUpdates.value = data.items || []
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  }
}

function onAgentFileChange(file) {
  agentFile.value = file.raw
}

async function uploadAgent() {
  if (!agentFile.value) {
    ElMessage.warning('请选择安装包')
    return
  }
  const form = new FormData()
  form.append('file', agentFile.value)
  uploadingAgent.value = true
  try {
    const uploaded = await api.post('/api/updates', form)
    ElMessage.success(`已上传 ${uploaded.filename}`)
    agentFile.value = null
    uploadRef.value?.clearFiles()
    await loadAgentUpdates()
  } catch (err) {
    ElMessage.error(err.message)
  } finally {
    uploadingAgent.value = false
  }
}

async function removeAgentUpdate(row) {
  try {
    await ElMessageBox.confirm(`删除安装包 ${row.filename}？`, '删除安装包')
  } catch {
    return
  }
  try {
    await api.del('/api/updates/' + encodeURIComponent(row.filename))
    await loadAgentUpdates()
  } catch (err) {
    ElMessage.error(err.message)
  }
}

async function saveSettings() {
  savingSettings.value = true
  try {
    const payload = {
      site_name: settingsForm.site_name.trim() || '炎序星图一体化运维中心',
      notify_enabled: settingsForm.notify_enabled ? 'true' : 'false',
      notify_min_severity: settingsForm.notify_min_severity,
      webhook_url: settingsForm.webhook_url.trim(),
      probe_result_retention_days: String(settingsForm.probe_result_retention_days ?? 0),
      event_retention_days: String(settingsForm.event_retention_days ?? 0),
      host_snapshot_retention_days: String(settingsForm.host_snapshot_retention_days ?? 0),
      host_process_retention_days: String(settingsForm.host_process_retention_days ?? 0),
      host_service_retention_days: String(settingsForm.host_service_retention_days ?? 0),
      max_upload_bytes: String(settingsForm.max_upload_bytes ?? 0),
      default_retention_count: String(settingsForm.default_retention_count ?? 0),
      default_retention_days: String(settingsForm.default_retention_days ?? 0),
      default_heartbeat_timeout_sec: String(settingsForm.default_heartbeat_timeout_sec ?? 0),
    }
    await api.put('/api/settings', payload)
    await refreshSettings()
    store.siteName = payload.site_name
    applyTitle()
    ElMessage.success('设置已保存')
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    savingSettings.value = false
  }
}

async function testWebhook() {
  testingWebhook.value = true
  try {
    const result = await api.post('/api/settings/test-webhook')
    ElMessage.success(`webhook 返回 HTTP ${result.status}`)
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    testingWebhook.value = false
  }
}

async function saveStorage() {
  savingStorage.value = true
  try {
    const payload = {
      backend: storageForm.backend,
      localDir: storageForm.localDir.trim(),
      cos: {
        secretId: storageForm.cos.secretId.trim(),
        secretKey: storageForm.cos.secretKey,
        bucket: storageForm.cos.bucket.trim(),
        region: storageForm.cos.region.trim(),
        endpoint: storageForm.cos.endpoint.trim(),
        prefix: storageForm.cos.prefix.trim(),
        sse: storageForm.cos.sse,
        storageClass: storageForm.cos.storageClass,
        presignTtlSeconds: Number(storageForm.presignTtlSeconds || 300),
      },
    }
    await api.put('/api/storage/config', payload)
    ElMessage.success('存储配置已保存并立即生效')
    await load()
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    savingStorage.value = false
  }
}

async function testStorage() {
  testingStorage.value = true
  try {
    const result = await api.post('/api/storage/test')
    ElMessage.success(`存储读写正常 · ${result.backend} · ${result.size} B`)
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    testingStorage.value = false
  }
}

async function changePassword() {
  if (passwordForm.newPassword !== passwordForm.confirmPassword) {
    ElMessage.error('两次输入的新密码不一致')
    return
  }
  if (passwordForm.newPassword.length < 8) {
    ElMessage.error('新密码至少 8 位')
    return
  }
  savingPassword.value = true
  try {
    await api.patch('/api/me', {
      currentPassword: passwordForm.currentPassword,
      newPassword: passwordForm.newPassword,
    })
    Object.assign(passwordForm, { currentPassword: '', newPassword: '', confirmPassword: '' })
    ElMessage.success('密码已修改')
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    savingPassword.value = false
  }
}
</script>

<style scoped>
.settings-tabs :deep(.el-tabs__content) {
  overflow: visible;
}

.settings-form {
  max-width: 1080px;
}

.save-row {
  display: flex;
  justify-content: flex-end;
  margin-bottom: 20px;
}

.form-actions {
  display: flex;
  gap: 10px;
  margin-top: 14px;
}

.block-alert {
  margin-top: 12px;
}

.storage-info {
  margin-top: 18px;
}

.doc-links {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
}

.doc-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 14px 16px;
  border: 1px solid var(--db-border-soft);
  border-radius: 10px;
  color: var(--db-text);
  text-decoration: none;
  transition: border-color 120ms ease, box-shadow 120ms ease;
}

.doc-card:hover {
  border-color: var(--el-color-primary-light-5);
  box-shadow: 0 6px 18px rgba(15, 23, 42, 0.06);
  text-decoration: none;
}

.doc-title {
  font-weight: 650;
}

.doc-desc {
  color: var(--db-muted);
  font-size: 12px;
}

.hint-line {
  margin-top: 14px;
  color: var(--db-muted);
  font-size: 12px;
}
</style>
