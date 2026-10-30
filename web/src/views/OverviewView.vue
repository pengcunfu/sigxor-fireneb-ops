<template>
  <div class="page">
    <div v-if="loading" class="loading-box"><el-skeleton :rows="6" animated /></div>
    <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" />

    <template v-else-if="data">
      <div class="stat-grid">
        <StatCard label="应用" :value="data.apps.total" :sub="`${data.apps.enabled} 个启用`" tone="info" />
        <StatCard
          label="服务器在线"
          :value="hosts.online"
          :sub="hosts.offline > 0 ? `${hosts.offline} 台掉线` : `共 ${hostsTotal} 台`"
          :tone="hostsTotal === 0 ? 'muted' : hosts.offline > 0 ? 'bad' : 'ok'"
        />
        <StatCard
          label="在线实例"
          :value="hb.ok"
          :sub="`共 ${hbTotal} 个实例`"
          :tone="hbTotal === 0 ? 'muted' : hb.ok > 0 ? 'ok' : 'warn'"
        />
        <StatCard label="探针异常" :value="pr.down" :sub="`共 ${prTotal} 个探针`" :tone="pr.down > 0 ? 'bad' : 'ok'" />
        <StatCard label="备份文件" :value="data.backups.total" :sub="fmtSize(data.backups.size)" tone="info" />
        <StatCard label="近 24h 备份" :value="data.backups.last24h" :sub="fmtSize(data.backups.sizeLast24h)" tone="ok" />
        <StatCard
          label="未确认事件"
          :value="data.events.unacked"
          sub="需要处理"
          :tone="data.events.unacked > 0 ? 'warn' : 'muted'"
        />
      </div>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">应用健康总览</span>
            <router-link to="/apps" class="panel-link">管理应用</router-link>
          </div>
        </template>
        <el-table :data="data.appSummaries" empty-text="还没有应用，先去“应用”页创建一个。">
          <el-table-column label="应用" min-width="180">
            <template #default="{ row }">
              <router-link :to="`/apps/${row.app.id}`" class="strong-link">{{ row.app.name }}</router-link>
              <div class="mono muted small">{{ row.app.slug }}</div>
            </template>
          </el-table-column>
          <el-table-column label="服务器" min-width="120">
            <template #default="{ row }">{{ row.app.server || '—' }}</template>
          </el-table-column>
          <el-table-column label="探针" min-width="130">
            <template #default="{ row }">
              <span>{{ row.probes?.up || 0 }} 正常 / </span>
              <span :class="{ muted: !row.probes?.down }">{{ row.probes?.down || 0 }} 异常</span>
            </template>
          </el-table-column>
          <el-table-column label="实例（正常/超时/异常）" min-width="170">
            <template #default="{ row }">
              {{ row.heartbeats?.ok || 0 }} / {{ row.heartbeats?.stale || 0 }} / {{ row.heartbeats?.error || 0 }}
            </template>
          </el-table-column>
          <el-table-column label="最近备份" min-width="160">
            <template #default="{ row }">
              <template v-if="row.latestBackup">
                <div>{{ fmtTime(row.latestBackup.createdAt) }}</div>
                <div class="muted small">{{ fmtSize(row.latestBackup.size) }}</div>
              </template>
              <span v-else class="muted">暂无</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" min-width="200">
            <template #default="{ row }">
              <div class="tag-list">
                <el-tag v-if="row.probes?.down" type="danger" effect="light" round>{{ row.probes.down }} 探针异常</el-tag>
                <el-tag v-if="row.heartbeats?.stale" type="warning" effect="light" round>{{ row.heartbeats.stale }} 心跳超时</el-tag>
                <el-tag v-if="row.heartbeats?.error" type="danger" effect="light" round>{{ row.heartbeats.error }} 实例异常</el-tag>
                <el-tag v-if="row.backupOverdue" type="warning" effect="light" round>备份逾期</el-tag>
                <el-tag v-if="!row.app.enabled" type="info" effect="light" round>已停用</el-tag>
                <el-tag
                  v-if="!row.probes?.down && !row.heartbeats?.stale && !row.heartbeats?.error && !row.backupOverdue && row.app.enabled"
                  type="success"
                  effect="light"
                  round
                >正常</el-tag>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

      <el-card shadow="never" class="panel-card">
        <template #header>
          <div class="panel-head">
            <span class="panel-title">最近事件</span>
            <router-link to="/events" class="panel-link">全部事件</router-link>
          </div>
        </template>
        <el-table :data="data.recentEvents" empty-text="暂无事件。">
          <el-table-column label="时间" width="180">
            <template #default="{ row }"><span class="muted small">{{ fmtTime(row.createdAt) }}</span></template>
          </el-table-column>
          <el-table-column label="级别" width="90">
            <template #default="{ row }"><SeverityTag :severity="row.severity" /></template>
          </el-table-column>
          <el-table-column label="内容" min-width="320">
            <template #default="{ row }">
              <div>{{ row.title }}</div>
              <div class="muted small">{{ row.message || '' }}</div>
            </template>
          </el-table-column>
          <el-table-column label="应用" min-width="130">
            <template #default="{ row }">{{ appLabel(row.appId) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <span v-if="row.acknowledged" class="muted small">已确认</span>
              <el-tag v-else type="warning" effect="light" round>待确认</el-tag>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api } from '../api'
import StatCard from '../components/StatCard.vue'
import SeverityTag from '../components/SeverityTag.vue'
import { fmtSize, fmtTime } from '../utils'

const data = ref(null)
const loading = ref(true)
const error = ref('')
let timer = null

const hb = computed(() => data.value?.heartbeats || { ok: 0, error: 0, stale: 0 })
const hosts = computed(() => data.value?.hosts || { online: 0, offline: 0, unknown: 0 })
const hostsTotal = computed(() => hosts.value.online + hosts.value.offline + hosts.value.unknown)
const pr = computed(() => data.value?.probes || { up: 0, down: 0, unknown: 0 })
const hbTotal = computed(() => hb.value.ok + hb.value.error + hb.value.stale)
const prTotal = computed(() => pr.value.up + pr.value.down + pr.value.unknown)

const appNames = computed(() => {
  const map = new Map()
  for (const item of data.value?.appSummaries || []) map.set(item.app.id, item.app.name)
  return map
})

function appLabel(id) {
  return appNames.value.get(id) || '—'
}

async function load() {
  try {
    data.value = await api.get('/api/overview')
    error.value = ''
  } catch (err) {
    if (err.message !== 'unauthorized') error.value = err.message
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  load()
  timer = setInterval(load, 60000)
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})
</script>

<style scoped>
.loading-box {
  background: #fff;
  border: 1px solid var(--db-border-soft);
  border-radius: 12px;
  padding: 24px;
}
</style>
