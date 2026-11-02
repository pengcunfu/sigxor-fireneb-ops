<template>
  <el-dialog
    v-model="visible"
    :title="isEdit ? '编辑应用' : '新建应用'"
    width="680px"
    destroy-on-close
    @open="resetForm"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-row :gutter="16">
        <el-col :xs="24" :sm="12">
          <el-form-item label="Slug" prop="slug">
            <el-input v-model="form.slug" placeholder="my-app" :disabled="isEdit" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="名称" prop="name">
            <el-input v-model="form.name" placeholder="订单服务" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="服务器" prop="server">
            <el-select
              v-model="form.server"
              filterable
              clearable
              :loading="hostsLoading"
              placeholder="选择服务器"
              no-data-text="还没有服务器，请先在「服务器」页新建"
              style="width: 100%"
            >
              <el-option v-for="h in serverOptions" :key="h.id" :label="h.label" :value="h.label" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="标签（逗号分隔）">
            <el-input v-model="form.tags" placeholder="生产, 核心" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item label="描述">
        <el-input v-model="form.description" type="textarea" :rows="2" />
      </el-form-item>

      <el-row :gutter="16">
        <el-col :xs="24" :sm="8">
          <el-form-item label="心跳超时（秒）">
            <el-input-number v-model="form.heartbeatTimeoutSec" :min="0" :max="86400" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="8">
          <el-form-item label="保留份数">
            <el-input-number v-model="form.retentionMaxCount" :min="0" :max="10000" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="8">
          <el-form-item label="保留天数">
            <el-input-number v-model="form.retentionMaxAgeDays" :min="0" :max="3650" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="备份预期间隔（小时，0 不检测）">
            <el-input-number v-model="form.expectedBackupHours" :min="0" :max="8760" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="状态">
            <el-switch v-model="form.enabled" active-text="启用" inactive-text="停用" />
          </el-form-item>
        </el-col>
      </el-row>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        title="保留份数 / 天数为 0 表示不限制；心跳超时或备份预期为 0 表示不检测。"
      />
    </el-form>

    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">
        {{ isEdit ? '保存' : '创建' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api } from '../api'
import { invalidateApps, store } from '../store'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  app: { type: Object, default: null },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})
const isEdit = computed(() => !!props.app)
const formRef = ref()
const saving = ref(false)

const form = reactive({
  slug: '',
  name: '',
  server: '',
  description: '',
  tags: '',
  heartbeatTimeoutSec: 180,
  retentionMaxCount: 20,
  retentionMaxAgeDays: 30,
  expectedBackupHours: 0,
  enabled: true,
})

const hosts = ref([])
const hostsLoading = ref(false)

const hostLabel = (h) => h.name || h.hostname || h.publicIp || `#${h.id}`

const serverOptions = computed(() => {
  const opts = hosts.value.map((h) => ({ id: 'host-' + h.id, label: hostLabel(h) }))
  if (form.server && !opts.some((o) => o.label === form.server)) {
    // Keep legacy free-text values selectable when editing old apps.
    opts.unshift({ id: 'legacy', label: form.server })
  }
  return opts
})

const rules = computed(() => ({
  slug: [
    { required: true, message: '请输入 Slug', trigger: 'blur' },
    { pattern: /^[a-z0-9][a-z0-9-]{1,62}$/, message: '只能使用小写字母、数字和短横线，2 到 63 位', trigger: 'blur' },
  ],
  name: [{ required: true, message: '请输入名称', trigger: 'blur' }],
  server: isEdit.value ? [] : [{ required: true, message: '请选择服务器', trigger: 'change' }],
}))

async function loadHosts() {
  hostsLoading.value = true
  try {
    const data = await api.get('/api/hosts?per=100')
    hosts.value = data.items || []
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    hostsLoading.value = false
  }
}

function resetForm() {
  const app = props.app
  const defaults = store.settings || {}
  Object.assign(form, {
    slug: app?.slug || '',
    name: app?.name || '',
    server: app?.server || '',
    description: app?.description || '',
    tags: (app?.tags || []).join(', '),
    heartbeatTimeoutSec: app ? app.heartbeatTimeoutSec : Number(defaults.default_heartbeat_timeout_sec ?? 180),
    retentionMaxCount: app ? app.retentionMaxCount : Number(defaults.default_retention_count ?? 20),
    retentionMaxAgeDays: app ? app.retentionMaxAgeDays : Number(defaults.default_retention_days ?? 30),
    expectedBackupHours: app ? app.expectedBackupHours : 0,
    enabled: app ? app.enabled : true,
  })
  formRef.value?.clearValidate()
  loadHosts()
}

async function submit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  const payload = {
    slug: form.slug.trim(),
    name: form.name.trim(),
    server: form.server.trim(),
    description: form.description,
    tags: form.tags
      .split(/[,，]/)
      .map((x) => x.trim())
      .filter(Boolean),
    heartbeatTimeoutSec: form.heartbeatTimeoutSec ?? 0,
    retentionMaxCount: form.retentionMaxCount ?? 0,
    retentionMaxAgeDays: form.retentionMaxAgeDays ?? 0,
    expectedBackupHours: form.expectedBackupHours ?? 0,
    enabled: form.enabled,
  }
  saving.value = true
  try {
    if (isEdit.value) await api.patch(`/api/apps/${props.app.id}`, payload)
    else await api.post('/api/apps', payload)
    invalidateApps()
    ElMessage.success(isEdit.value ? '应用已更新' : '应用已创建')
    visible.value = false
    emit('saved')
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    saving.value = false
  }
}
</script>
