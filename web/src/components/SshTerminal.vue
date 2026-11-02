<template>
  <el-dialog
    v-model="visible"
    :title="`SSH 终端 · ${hostLabel}`"
    width="900px"
    top="6vh"
    destroy-on-close
    @opened="connect"
    @closed="disconnect"
  >
    <div ref="termEl" class="terminal-box" />
    <template #footer>
      <span class="terminal-hint">按 Ctrl+D 或关闭窗口结束会话</span>
      <el-button @click="visible = false">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  host: { type: Object, default: null },
})
const emit = defineEmits(['update:modelValue'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})
const hostLabel = computed(() => props.host?.name || props.host?.hostname || '')

const termEl = ref(null)
let term = null
let fit = null
let ws = null
let observer = null

function connect() {
  if (!termEl.value || !props.host?.id) return
  term = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    fontFamily: 'Consolas, "Cascadia Mono", Menlo, monospace',
    theme: {
      background: '#0f172a',
      foreground: '#e2e8f0',
      cursor: '#60a5fa',
      selectionBackground: '#334155',
    },
    scrollback: 5000,
  })
  fit = new FitAddon()
  term.loadAddon(fit)
  term.open(termEl.value)
  fit.fit()
  term.focus()

  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  const url = `${proto}://${location.host}/api/hosts/${props.host.id}/terminal?cols=${term.cols}&rows=${term.rows}`
  ws = new WebSocket(url)
  ws.binaryType = 'arraybuffer'

  ws.onopen = () => {
    term?.focus()
    sendResize()
  }
  ws.onmessage = (ev) => {
    if (!term) return
    if (ev.data instanceof ArrayBuffer) term.write(new Uint8Array(ev.data))
    else term.write(ev.data)
  }
  ws.onerror = () => {
    term?.write('\r\n[连接出错]\r\n')
  }
  ws.onclose = () => {
    term?.write('\r\n[连接已关闭]\r\n')
  }

  term.onData((data) => {
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(data)
  })
  term.onResize(() => sendResize())

  observer = new ResizeObserver(() => {
    if (!fit) return
    try {
      fit.fit()
    } catch {
      /* container may be hidden during close */
    }
  })
  observer.observe(termEl.value)
}

function sendResize() {
  if (!term || !ws || ws.readyState !== WebSocket.OPEN) return
  ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
}

function disconnect() {
  observer?.disconnect()
  observer = null
  try {
    ws?.close()
  } catch {
    /* already closed */
  }
  ws = null
  term?.dispose()
  term = null
  fit = null
}

onBeforeUnmount(disconnect)
</script>

<style scoped>
.terminal-box {
  height: 62vh;
  min-height: 360px;
  padding: 8px;
  background: #0f172a;
  border-radius: 10px;
  overflow: hidden;
  box-sizing: border-box;
}

.terminal-hint {
  float: left;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 32px;
}
</style>
