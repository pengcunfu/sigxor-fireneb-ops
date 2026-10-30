<template>
  <el-dialog
    v-model="visible"
    title="上传备份"
    width="680px"
    destroy-on-close
    :close-on-click-modal="!uploading"
    @open="reset"
  >
    <el-form label-position="top">
      <el-row :gutter="16">
        <el-col :xs="24" :sm="12">
          <el-form-item label="应用" required>
            <el-select v-model="appId" placeholder="选择应用" style="width: 100%">
              <el-option v-for="app in apps" :key="app.id" :label="app.name" :value="app.id" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="类型">
            <el-select v-model="kind" style="width: 100%">
              <el-option v-for="(label, value) in KIND_LABEL" :key="value" :label="label" :value="value" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item label="文件" required>
        <el-upload
          ref="uploadRef"
          class="upload-box"
          drag
          :auto-upload="false"
          :limit="1"
          v-model:file-list="fileList"
          :on-change="onFileChange"
          :on-remove="onFileRemove"
          :on-exceed="onExceed"
          :disabled="uploading"
        >
          <el-icon class="upload-icon"><UploadFilled /></el-icon>
          <div class="el-upload__text">
            拖拽文件到此处，或 <em>点击选择</em>
          </div>
          <template #tip>
            <div class="el-upload__tip">
              <template v-if="file">已选择：{{ file.name }} · {{ fmtSize(file.size) }}</template>
              <template v-else>单文件上传，上传后可在备份库中下载或删除。</template>
            </div>
          </template>
        </el-upload>
      </el-form-item>

      <el-row :gutter="16">
        <el-col :xs="24" :sm="12">
          <el-form-item label="来源">
            <el-input v-model="source" placeholder="srv-1 / web-1" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="备注">
            <el-input v-model="note" placeholder="可选说明" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item label="元数据（JSON 对象，可选）">
        <el-input
          v-model="metadata"
          type="textarea"
          :rows="2"
          placeholder='{"db":"demo","env":"prod"}'
        />
      </el-form-item>

      <el-alert
        :type="direct ? 'success' : 'info'"
        :closable="false"
        show-icon
        :title="direct
          ? '对象存储直传：文件由浏览器直接写入存储桶，不经过平台。大文件不计算 SHA-256；若上传失败，请确认桶已配置 CORS。'
          : '本地后端：文件会流式写入服务器并计算 SHA-256。'"
      />

      <div v-if="uploading" class="upload-progress">
        <el-progress :percentage="percent" :status="percent >= 100 ? 'success' : undefined" />
        <div class="progress-text">
          {{ percent >= 100 ? '写入完成，正在登记备份…' : `正在上传 ${fmtSize(file?.size || 0)}` }}
        </div>
      </div>

      <el-alert
        v-if="error"
        class="upload-error"
        type="error"
        :closable="false"
        show-icon
        :title="error"
      />
    </el-form>

    <template #footer>
      <el-button :disabled="uploading" @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="uploading" @click="submit">上传</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { UploadFilled } from '@element-plus/icons-vue'
import { api, request } from '../api'
import { appsCache, invalidateApps } from '../store'
import { fileSha256, fmtSize, KIND_LABEL } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  presetAppId: { type: [Number, String], default: '' },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})

const uploadRef = ref()
const apps = ref([])
const direct = ref(false)
const appId = ref('')
const kind = ref('file')
const source = ref('')
const note = ref('')
const metadata = ref('')
const file = ref(null)
const fileList = ref([])
const uploading = ref(false)
const percent = ref(0)
const error = ref('')

async function reset() {
  uploading.value = false
  percent.value = 0
  error.value = ''
  file.value = null
  fileList.value = []
  source.value = ''
  note.value = ''
  metadata.value = ''
  kind.value = 'file'
  uploadRef.value?.clearFiles()
  apps.value = await appsCache()
  appId.value = props.presetAppId || apps.value[0]?.id || ''
  try {
    direct.value = !!(await api.get('/api/storage')).directUpload
  } catch {
    direct.value = false
  }
}

function onFileChange(uploadFile) {
  file.value = uploadFile.raw || null
  error.value = ''
}

function onFileRemove() {
  file.value = null
}

function onExceed() {
  ElMessage.warning('只能选择一个文件，请先移除已选文件')
}

function parseMetadata() {
  const raw = metadata.value.trim()
  if (!raw) return {}
  let parsed
  try {
    parsed = JSON.parse(raw)
  } catch {
    throw new Error('元数据必须是合法的 JSON 对象')
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('元数据必须是 JSON 对象')
  }
  return parsed
}

function putWithProgress(url, headers, blob, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('PUT', url)
    Object.entries(headers || {}).forEach(([key, value]) => xhr.setRequestHeader(key, value))
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100))
    }
    xhr.onload = () => resolve({ ok: xhr.status >= 200 && xhr.status < 300, status: xhr.status })
    xhr.onerror = () => reject(new Error('直传对象存储失败，请检查存储桶 CORS 与网络'))
    xhr.onabort = () => reject(new Error('上传已取消'))
    xhr.send(blob)
  })
}

async function submit() {
  error.value = ''
  if (!appId.value) {
    error.value = '请选择应用'
    return
  }
  if (!file.value || !file.value.name) {
    error.value = '请选择要上传的文件'
    return
  }
  if (!file.value.size) {
    error.value = '不能上传空文件'
    return
  }
  let meta
  try {
    meta = parseMetadata()
  } catch (err) {
    error.value = err.message
    return
  }

  uploading.value = true
  percent.value = 0
  try {
    const app = String(appId.value)
    if (direct.value) {
      const sha256 = await fileSha256(file.value)
      const session = await api.post(`/api/backups/presign?appId=${encodeURIComponent(app)}`, {
        filename: file.value.name,
        kind: kind.value,
        size: file.value.size,
        sha256,
        source: source.value.trim(),
        note: note.value.trim(),
        metadata: meta,
      })
      const res = await putWithProgress(
        session.url,
        session.headers,
        file.value,
        (p) => {
          percent.value = p
        },
      )
      if (!res.ok) throw new Error(`写入对象存储失败 (HTTP ${res.status})`)
      percent.value = 100
      await api.post(`/api/backups/complete?appId=${encodeURIComponent(app)}`, { key: session.key })
    } else {
      const data = new FormData()
      data.append('kind', kind.value)
      data.append('source', source.value.trim())
      data.append('note', note.value.trim())
      data.append('metadata', metadata.value.trim() ? JSON.stringify(meta) : '')
      data.append('file', file.value, file.value.name)
      await request('POST', `/api/backups?appId=${encodeURIComponent(app)}`, data)
      percent.value = 100
    }
    ElMessage.success(`备份已上传（${fmtSize(file.value.size)}）`)
    invalidateApps()
    visible.value = false
    emit('saved')
  } catch (err) {
    if (err.message !== 'unauthorized') {
      error.value = err.message
      ElMessage.error(err.message)
    }
  } finally {
    uploading.value = false
  }
}
</script>

<style scoped>
.upload-box {
  width: 100%;
}

.upload-icon {
  font-size: 42px;
  color: #94a3b8;
  margin-bottom: 6px;
}

.upload-progress {
  margin-top: 14px;
}

.progress-text {
  margin-top: 6px;
  color: var(--db-muted);
  font-size: 12px;
}

.upload-error {
  margin-top: 12px;
}
</style>
