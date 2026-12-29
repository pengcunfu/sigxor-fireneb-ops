<template>
  <el-tag type="primary" effect="plain" round>{{ KIND_LABEL[kind] || kind }}</el-tag>
</template>

<script setup>
import { KIND_LABEL } from '../utils'

defineProps({
  kind: { type: String, default: '' },
})
</script>
