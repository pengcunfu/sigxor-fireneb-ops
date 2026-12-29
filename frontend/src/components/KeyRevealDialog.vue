<template>
  <el-dialog v-model="visible" title="API 密钥已创建" width="820px" @open="load">
    <el-alert
      type="warning"
      :closable="false"
      show-icon
      title="请立即复制并妥善保存，关闭后将无法再次查看完整密钥。"
      class="key-alert"
    />
    <CodeBlock title="API Key" :code="apiKey" />
    <CodeBlock v-if="snippet" title="上传备份示例" :code="snippet" />
    <template #footer>
      <el-button type="primary" @click="visible = false">我已保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref } from 'vue'
import { api } from '../api'
import CodeBlock from './CodeBlock.vue'
import { uploadSnippet } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  apiKey: { type: String, default: '' },
})
const emit = defineEmits(['update:modelValue'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})
const snippet = ref('')

async function load() {
  let direct = false
  try {
    direct = !!(await api.get('/api/storage')).directUpload
  } catch {
    direct = false
  }
  snippet.value = uploadSnippet(window.location.origin, props.apiKey, direct)
}
</script>

<style scoped>
.key-alert {
  margin-bottom: 16px;
}
</style>
