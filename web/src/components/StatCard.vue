<template>
  <el-card shadow="never" class="stat-card">
    <div class="stat-label">{{ label }}</div>
    <div class="stat-value">{{ value }}</div>
    <div class="stat-sub">{{ sub || ' ' }}</div>
  </el-card>
</template>

<script setup>
defineProps({
  label: { type: String, default: '' },
  value: { type: [String, Number], default: '0' },
  sub: { type: String, default: '' },
})
</script>

<style scoped>
.stat-card {
  border: 1px solid var(--db-border-soft);
  border-radius: 12px;
}

.stat-label {
  color: var(--db-muted);
  font-size: 12px;
  margin-bottom: 6px;
}

.stat-value {
  font-size: 24px;
  font-weight: 750;
  letter-spacing: -0.03em;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.stat-sub {
  color: var(--db-muted);
  font-size: 12px;
  margin-top: 4px;
}
</style>
