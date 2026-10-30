<template>
  <div class="openapi-page">
    <div class="openapi-head">
      <div>
        <h1>OpenAPI 3</h1>
        <p>运行时定义文件，可直接导入 Postman、Apifox 或其他 OpenAPI 工具。</p>
      </div>
      <div class="row-actions">
        <el-button tag="a" href="/api/openapi.yaml" target="_blank" rel="noreferrer">打开原始文件</el-button>
        <el-button tag="a" href="/api/openapi.yaml" download="openapi.yaml" type="primary">下载</el-button>
      </div>
    </div>

    <el-card v-if="paths.length" shadow="never" class="panel-card">
      <template #header><span class="panel-title">接口清单</span></template>
      <el-table :data="paths" size="small" max-height="360">
        <el-table-column prop="method" label="方法" width="100">
          <template #default="{ row }">
            <el-tag :type="methodTone(row.method)" effect="light" round>{{ row.method }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="path" label="路径">
          <template #default="{ row }"><span class="mono">{{ row.path }}</span></template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" class="panel-card">
      <template #header><span class="panel-title">openapi.yaml</span></template>
      <div v-if="loading"><el-skeleton :rows="8" animated /></div>
      <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" />
      <CodeBlock v-else title="YAML" :code="text" />
    </el-card>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import CodeBlock from '../components/CodeBlock.vue'

const text = ref('')
const paths = ref([])
const loading = ref(true)
const error = ref('')

function methodTone(method) {
  if (method === 'GET') return 'success'
  if (method === 'POST') return 'primary'
  if (method === 'DELETE') return 'danger'
  return 'warning'
}

function parsePaths(yaml) {
  const out = []
  let current = ''
  for (const line of yaml.split('\n')) {
    const pathMatch = line.match(/^ {2}(\/[^:]+):\s*$/)
    if (pathMatch) {
      current = pathMatch[1]
      continue
    }
    const methodMatch = line.match(/^ {4}(get|post|put|patch|delete):\s*$/)
    if (methodMatch && current) out.push({ path: current, method: methodMatch[1].toUpperCase() })
  }
  return out
}

onMounted(async () => {
  try {
    const res = await fetch('/api/openapi.yaml')
    if (!res.ok) throw new Error(`加载失败（HTTP ${res.status}）`)
    text.value = await res.text()
    paths.value = parsePaths(text.value)
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.openapi-page {
  max-width: 1080px;
  margin: 0 auto;
  padding: 28px 24px 20px;
}

.openapi-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 18px;
}

.openapi-head h1 {
  margin: 0 0 4px;
  font-size: 26px;
  letter-spacing: -0.03em;
}

.openapi-head p {
  margin: 0;
  color: var(--db-muted);
}

@media (max-width: 720px) {
  .openapi-page {
    padding: 20px 14px;
  }
  .openapi-head {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
