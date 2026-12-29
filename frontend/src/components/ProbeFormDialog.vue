<template>
  <el-dialog
    v-model="visible"
    :title="isEdit ? '编辑探针' : '新建探针'"
    width="640px"
    destroy-on-close
    @open="resetForm"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-row :gutter="16">
        <el-col :xs="24" :sm="12">
          <el-form-item label="应用" prop="appId">
            <el-select v-model="form.appId" placeholder="选择应用" style="width: 100%">
              <el-option v-for="app in apps" :key="app.id" :label="app.name" :value="app.id" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="名称" prop="name">
            <el-input v-model="form.name" placeholder="首页健康检查" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="类型">
            <el-radio-group v-model="form.kind">
              <el-radio-button value="http">HTTP</el-radio-button>
              <el-radio-button value="tcp">TCP</el-radio-button>
            </el-radio-group>
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="目标" prop="target">
            <el-input
              v-model="form.target"
              :placeholder="form.kind === 'tcp' ? '127.0.0.1:5432' : 'https://example.com/health'"
            />
          </el-form-item>
        </el-col>
        <el-col v-if="form.kind === 'http'" :xs="24" :sm="12">
          <el-form-item label="期望状态码（0 接受 2xx/3xx）">
            <el-input-number v-model="form.expectedStatus" :min="0" :max="599" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="超时（毫秒）">
            <el-input-number v-model="form.timeoutMs" :min="500" :max="60000" :step="500" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="检查间隔（秒）">
            <el-input-number v-model="form.intervalSec" :min="5" :max="86400" controls-position="right" />
          </el-form-item>
        </el-col>
        <el-col :xs="24" :sm="12">
          <el-form-item label="失败阈值">
            <el-input-number v-model="form.failureThreshold" :min="1" :max="20" controls-position="right" />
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
        title="连续失败达到阈值才会判定异常；HTTP 探针可访问内网地址，但云元数据地址会被拒绝。"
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
import { appsCache } from '../store'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  probe: { type: Object, default: null },
  presetAppId: { type: [Number, String], default: '' },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})
const isEdit = computed(() => !!props.probe)
const formRef = ref()
const saving = ref(false)
const apps = ref([])

const form = reactive({
  appId: '',
  name: '',
  kind: 'http',
  target: '',
  expectedStatus: 0,
  timeoutMs: 5000,
  intervalSec: 60,
  failureThreshold: 3,
  enabled: true,
})

const rules = {
  appId: [{ required: true, message: '请选择应用', trigger: 'change' }],
  name: [{ required: true, message: '请输入名称', trigger: 'blur' }],
  target: [{ required: true, message: '请输入目标地址', trigger: 'blur' }],
}

async function resetForm() {
  apps.value = await appsCache()
  const p = props.probe
  const preset = props.presetAppId !== '' && props.presetAppId != null ? props.presetAppId : apps.value[0]?.id
  Object.assign(form, {
    appId: p?.appId ?? preset ?? '',
    name: p?.name || '',
    kind: p?.kind || 'http',
    target: p?.target || '',
    expectedStatus: p?.expectedStatus || 0,
    timeoutMs: p?.timeoutMs || 5000,
    intervalSec: p?.intervalSec || 60,
    failureThreshold: p?.failureThreshold || 3,
    enabled: p ? p.enabled : true,
  })
  formRef.value?.clearValidate()
}

async function submit() {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  const payload = {
    appId: Number(form.appId),
    name: form.name.trim(),
    kind: form.kind,
    target: form.target.trim(),
    method: 'GET',
    expectedStatus: form.kind === 'http' ? form.expectedStatus : 0,
    timeoutMs: form.timeoutMs,
    intervalSec: form.intervalSec,
    failureThreshold: form.failureThreshold,
    enabled: form.enabled,
  }
  saving.value = true
  try {
    if (isEdit.value) await api.patch(`/api/probes/${props.probe.id}`, payload)
    else await api.post('/api/probes', payload)
    ElMessage.success(isEdit.value ? '探针已更新' : '探针已创建')
    visible.value = false
    emit('saved')
  } catch (err) {
    if (err.message !== 'unauthorized') ElMessage.error(err.message)
  } finally {
    saving.value = false
  }
}
</script>
