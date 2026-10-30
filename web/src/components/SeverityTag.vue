<template>
  <el-tag :type="severityTone(severity)" effect="light" round>
    {{ SEVERITY_LABEL[severity] || severity }}
  </el-tag>
</template>

<script setup>
import { SEVERITY_LABEL, severityTone } from '../utils'

defineProps({
  severity: { type: String, default: 'info' },
})
</script>
