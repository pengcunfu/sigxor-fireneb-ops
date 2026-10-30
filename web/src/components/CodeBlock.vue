<template>
  <div class="code-block">
    <div class="code-head">
      <span>{{ title }}</span>
      <el-button size="small" text @click="doCopy">
        <el-icon><CopyDocument /></el-icon>
        复制
      </el-button>
    </div>
    <pre><code>{{ code }}</code></pre>
  </div>
</template>

<script setup>
import { ElMessage } from 'element-plus'
import { CopyDocument } from '@element-plus/icons-vue'
import { copyText } from '../utils'

const props = defineProps({
  title: { type: String, default: '' },
  code: { type: String, default: '' },
})

async function doCopy() {
  const ok = await copyText(props.code)
  ElMessage[ok ? 'success' : 'error'](ok ? '已复制' : '复制失败')
}
</script>

<style scoped>
.code-block {
  border: 1px solid var(--db-border-soft);
  border-radius: 10px;
  overflow: hidden;
  background: #f8fafc;
  margin-bottom: 14px;
}

.code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 10px 6px 14px;
  border-bottom: 1px solid var(--db-border-soft);
  color: var(--db-muted);
  font-size: 12px;
  background: #fff;
}

.code-block pre {
  margin: 0;
  padding: 14px;
  overflow-x: auto;
  font-family: var(--db-mono);
  font-size: 12.5px;
  line-height: 1.6;
  color: #0f172a;
}
</style>
