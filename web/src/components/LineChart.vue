<template>
  <div ref="el" class="line-chart" :style="{ height: height + 'px' }" />
</template>

<script setup>
import * as echarts from 'echarts'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps({
  // series: [{ name, points: [{ ts, value }] }]
  series: { type: Array, default: () => [] },
  height: { type: Number, default: 240 },
  yFormatter: { type: Function, default: null },
})

const el = ref(null)
let chart = null
let resizeObs = null

function fmtTs(v) {
  const d = new Date(v)
  const p = (n) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

function render() {
  if (!chart) return
  chart.setOption({
    animation: false,
    tooltip: {
      trigger: 'axis',
      valueFormatter: props.yFormatter ? (v) => props.yFormatter(v) : (v) => v,
    },
    legend: { top: 0, type: 'scroll' },
    grid: { left: 48, right: 16, top: 32, bottom: 24 },
    xAxis: {
      type: 'category',
      min: 'dataMin',
      max: 'dataMax',
      axisLabel: { formatter: fmtTs },
    },
    yAxis: { type: 'value', axisLabel: { formatter: props.yFormatter || undefined } },
    series: props.series.map((s) => ({
      name: s.name,
      type: 'line',
      showSymbol: false,
      data: (s.points || []).map((p) => [fmtTs(p.ts), p.value]),
    })),
  })
}

onMounted(() => {
  chart = echarts.init(el.value)
  render()
  resizeObs = new ResizeObserver(() => chart && chart.resize())
  resizeObs.observe(el.value)
})

watch(() => props.series, render, { deep: true })

onBeforeUnmount(() => {
  if (resizeObs) resizeObs.disconnect()
  if (chart) chart.dispose()
  chart = null
})
</script>
