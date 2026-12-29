<template>
  <el-tag :type="statusTone(status)" effect="light" round>
    {{ statusLabel(status) }}
  </el-tag>
</template>

<script setup>
import { statusLabel, statusTone } from '../utils'

defineProps({
  status: { type: String, default: '' },
})
</script>
