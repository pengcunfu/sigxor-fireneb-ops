<template>
  <div class="docs-page">
    <div v-if="loading" class="docs-loading">
      <el-skeleton :rows="8" animated />
    </div>
    <el-alert v-else-if="error" type="error" :closable="false" show-icon :title="error" class="docs-error" />

    <template v-else>
      <div class="docs-intro">
        <div>
          <h1>{{ pageTitle }}</h1>
          <p>{{ pageDesc }}</p>
        </div>
        <el-button v-if="page === 'API.md'" tag="a" href="/docs/openapi" plain>
          查看 OpenAPI 3
        </el-button>
      </div>

      <div class="docs-layout">
        <article class="docs-content" @click="onDocClick">
          <div ref="contentRef" class="markdown-body" v-html="html" />
        </article>

        <aside v-if="toc.length" class="docs-toc">
          <div class="toc-title">本页目录</div>
          <a
            v-for="item in toc"
            :key="item.id"
            :class="{ active: activeId === item.id, sub: item.level === 3 }"
            :href="`#${item.id}`"
            @click.prevent="scrollTo(item.id)"
          >{{ item.text }}</a>
        </aside>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import DOMPurify from 'dompurify'
import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import http from 'highlight.js/lib/languages/http'
import ini from 'highlight.js/lib/languages/ini'
import json from 'highlight.js/lib/languages/json'
import nginx from 'highlight.js/lib/languages/nginx'
import plaintext from 'highlight.js/lib/languages/plaintext'
import yaml from 'highlight.js/lib/languages/yaml'
import { Marked } from 'marked'
import { gfmHeadingId } from 'marked-gfm-heading-id'
import { markedHighlight } from 'marked-highlight'
import { copyText } from '../utils'

hljs.registerLanguage('bash', bash)
hljs.registerLanguage('http', http)
hljs.registerLanguage('ini', ini)
hljs.registerLanguage('json', json)
hljs.registerLanguage('nginx', nginx)
hljs.registerLanguage('plaintext', plaintext)
hljs.registerLanguage('yaml', yaml)

const route = useRoute()
const contentRef = ref()
const html = ref('')
const loading = ref(true)
const error = ref('')
const toc = ref([])
const activeId = ref('')
let observer = null

const marked = new Marked(
  gfmHeadingId(),
  markedHighlight({
    emptyLangClass: 'hljs',
    langPrefix: 'hljs language-',
    highlight(code, lang) {
      const language = lang && hljs.getLanguage(lang) ? lang : 'plaintext'
      return hljs.highlight(code, { language }).value
    },
  }),
)

const page = computed(() => route.meta.page || 'README.md')
const pageTitle = computed(() => {
  if (page.value === 'API.md') return 'API 文档'
  if (page.value === 'DEPLOY.md') return '部署文档'
  return '炎序星图一体化运维中心 文档'
})
const pageDesc = computed(() => {
  if (page.value === 'API.md') return '开放 API 与管理 API 的字段、错误码与接入示例。'
  if (page.value === 'DEPLOY.md') return 'systemd、反向代理、COS 权限与 CORS 配置。'
  return '备份与探活平台的接入、部署与运维说明。'
})

function rewriteLinks(root) {
  root.querySelectorAll('a').forEach((a) => {
    const href = a.getAttribute('href') || ''
    if (!href || href.startsWith('#')) return
    if (/^https?:\/\//i.test(href)) {
      a.target = '_blank'
      a.rel = 'noreferrer'
      return
    }
    if (href.endsWith('openapi.yaml')) {
      a.href = '/api/openapi.yaml'
      a.target = '_blank'
      a.rel = 'noreferrer'
      return
    }
    if (href.endsWith('API.md')) {
      a.href = '/docs/api'
      return
    }
    if (href.endsWith('DEPLOY.md')) {
      a.href = '/docs/deploy'
      return
    }
    if (href.startsWith('/')) return
    a.dataset.repoLink = href
    a.href = '#'
    a.classList.add('doc-repo-link')
    a.title = `该链接指向代码仓库：${href}`
  })
}

function enhance() {
  const root = contentRef.value
  if (!root) return
  root.querySelectorAll('table').forEach((table) => {
    if (table.parentElement?.classList.contains('doc-table')) return
    const wrap = document.createElement('div')
    wrap.className = 'doc-table'
    table.parentNode.insertBefore(wrap, table)
    wrap.appendChild(table)
  })

  root.querySelectorAll('pre').forEach((pre) => {
    if (pre.parentElement?.classList.contains('doc-code')) return
    const wrap = document.createElement('div')
    wrap.className = 'doc-code'
    pre.parentNode.insertBefore(wrap, pre)
    wrap.appendChild(pre)
    const btn = document.createElement('button')
    btn.type = 'button'
    btn.className = 'doc-copy-btn'
    btn.textContent = '复制'
    btn.addEventListener('click', async () => {
      const ok = await copyText(pre.innerText)
      if (ok) {
        btn.textContent = '已复制'
        setTimeout(() => {
          btn.textContent = '复制'
        }, 1500)
      } else {
        ElMessage.error('复制失败')
      }
    })
    wrap.appendChild(btn)
  })

  toc.value = Array.from(root.querySelectorAll('h2, h3')).map((h) => ({
    id: h.id,
    text: h.textContent,
    level: Number(h.tagName.slice(1)),
  }))
  observeHeadings(root)
}

function observeHeadings(root) {
  observer?.disconnect()
  observer = new IntersectionObserver(
    (entries) => {
      const visible = entries
        .filter((e) => e.isIntersecting)
        .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (visible[0]) activeId.value = visible[0].target.id
    },
    { rootMargin: '-80px 0px -65% 0px', threshold: [0, 1] },
  )
  root.querySelectorAll('h2, h3').forEach((h) => observer.observe(h))
}

function scrollTo(id) {
  const el = document.getElementById(id)
  if (el) {
    activeId.value = id
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
}

function onDocClick(event) {
  const link = event.target.closest('a.doc-repo-link')
  if (!link) return
  event.preventDefault()
  ElMessage.info(`请查看代码仓库中的 ${link.dataset.repoLink}`)
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await fetch(`/api/docs/${page.value}`)
    if (!res.ok) throw new Error(`文档加载失败（HTTP ${res.status}）`)
    const md = await res.text()
    const raw = marked.parse(md)
    const clean = DOMPurify.sanitize(raw, { ADD_ATTR: ['target'] })
    html.value = clean
    loading.value = false
    await nextTick()
    const root = contentRef.value
    if (root) {
      rewriteLinks(root)
      enhance()
    }
    window.scrollTo({ top: 0 })
  } catch (err) {
    error.value = err.message
    loading.value = false
  }
}

watch(
  () => route.fullPath,
  () => {
    toc.value = []
    activeId.value = ''
    load()
  },
  { immediate: true },
)

onBeforeUnmount(() => observer?.disconnect())
</script>

<style scoped>
.docs-page {
  max-width: 1280px;
  margin: 0 auto;
  padding: 28px 24px 10px;
}

.docs-loading,
.docs-error {
  max-width: 900px;
  margin: 0 auto;
}

.docs-intro {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 18px;
  max-width: 1120px;
  margin: 0 auto 18px;
}

.docs-intro h1 {
  margin: 0 0 4px;
  font-size: 26px;
  letter-spacing: -0.03em;
}

.docs-intro p {
  margin: 0;
  color: var(--db-muted);
}

.docs-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 210px;
  gap: 44px;
  max-width: 1120px;
  margin: 0 auto;
  align-items: start;
}

.docs-content {
  min-width: 0;
}

.docs-toc {
  position: sticky;
  top: 86px;
  max-height: calc(100vh - 110px);
  overflow-y: auto;
  border-left: 1px solid var(--db-border-soft);
  padding-left: 16px;
  font-size: 12.5px;
}

.toc-title {
  color: var(--db-muted);
  font-weight: 650;
  margin-bottom: 8px;
}

.docs-toc a {
  display: block;
  padding: 4px 0;
  color: var(--db-muted);
  text-decoration: none;
  line-height: 1.45;
}

.docs-toc a:hover {
  color: var(--db-text);
}

.docs-toc a.active {
  color: var(--el-color-primary);
  font-weight: 600;
}

.docs-toc a.sub {
  padding-left: 12px;
  font-size: 12px;
}

@media (max-width: 1000px) {
  .docs-layout {
    grid-template-columns: minmax(0, 1fr);
  }
  .docs-toc {
    display: none;
  }
  .docs-page {
    padding: 20px 14px 10px;
  }
}
</style>
