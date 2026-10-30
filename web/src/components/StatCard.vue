<template>
  <el-card shadow="never" class="stat-card" :class="`tone-${tone || 'info'}`">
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
  tone: { type: String, default: 'info' },
})
</script>

<style scoped>
.stat-card {
  border: 1px solid var(--db-border-soft);
  border-radius: 12px;
  position: relative;
  overflow: hidden;
}

.stat-card::before {
  content: '';
  position: absolute;
  inset: 0 auto auto 0;
  width: 100%;
  height: 2px;
  background: var(--tone-color, var(--el-color-primary));
  opacity: 0.75;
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

.tone-ok {
  --tone-color: #15803d;
}
.tone-warn {
  --tone-color: #b45309;
}
.tone-bad {
  --tone-color: #dc2626;
}
.tone-info {
  --tone-color: #2563eb;
}
.tone-muted {
  --tone-color: #94a3b8;
}
</style>
