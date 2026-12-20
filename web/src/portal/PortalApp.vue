<template>
  <div class="app-shell">
    <header class="portal-head">
      <div class="portal-brand">
        <h1>应用入口</h1>
        <span class="portal-count">{{ countText }}</span>
      </div>
      <button type="button" class="btn btn-primary" @click="onAdmin">{{ authed ? '进入管理' : '管理' }}</button>
    </header>

    <div v-if="showSearch" class="portal-search">
      <svg class="portal-search-icon" viewBox="0 0 24 24" aria-hidden="true">
        <circle cx="11" cy="11" r="7" fill="none" stroke="currentColor" stroke-width="2" />
        <path d="M16.5 16.5L21 21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
      </svg>
      <input v-model="q" type="search" class="input portal-search-input" placeholder="搜索图标" aria-label="搜索图标" autocomplete="off" />
    </div>

    <main class="portal-main">
      <div v-if="shown.length" class="tiles">
        <a
          v-for="t in shown"
          :key="t.key"
          class="tile"
          :href="t.href"
          :title="t.href"
          rel="noreferrer"
        >
          <img v-if="t.icon && !t.broken" :src="t.icon" alt="" class="tile-icon" loading="lazy" @error="t.broken = true" />
          <div v-else class="tile-ph">{{ t.letter }}</div>
          <span class="tile-title">{{ t.title }}</span>
        </a>
      </div>

      <div v-else class="empty">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <rect x="3.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
          <rect x="13.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
          <rect x="3.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
          <rect x="13.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
        </svg>
        <p>{{ emptyMain }}</p>
        <p class="hint">{{ emptyHint }}</p>
      </div>
    </main>

    <AppFooter />

    <PasswordDialog :open="dlgOpen" :mode="dlgMode" @close="dlgOpen = false" @success="onAuthed" />
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import AppFooter from '../shared/components/AppFooter.vue'
import PasswordDialog from '../shared/components/PasswordDialog.vue'
import { ADMIN_BASE, request } from '../shared/base'
import { loadPortalState, portalState } from '../shared/state'
import { letterOf, targetOf } from '../shared/urls'

const rows = ref([])
const loaded = ref(false)
const failed = ref(false)
const q = ref('')
const dlgOpen = ref(false)
const dlgMode = ref('login')

const authed = computed(() => !!portalState.value.authed)

// 图标全部一次性拉回前端过滤：图标多时顶部才出搜索框
const showSearch = computed(() => rows.value.length >= 9)

const tiles = computed(() => {
  const out = []
  for (const r of rows.value) {
    if (!r || !r.title) continue
    // 应用入口（门户）不归管理登录管：不管有没有管理员会话、也不看「仅管理员可见」，
    // 所有图标都列出来（这个开关只影响 fnOS 自己桌面/应用中心的口径）
    const href = targetOf(r)
    if (!href) continue
    out.push({
      key: r.id != null ? String(r.id) : String(r.service_name || r.title),
      title: String(r.title),
      href,
      icon: r.iconBase64 || r.icon || '',
      broken: false,
      letter: letterOf(r.title),
    })
  }
  return out
})

const shown = computed(() => {
  const v = q.value.trim().toLowerCase()
  if (!v) return tiles.value
  return tiles.value.filter((t) => t.title.toLowerCase().includes(v))
})

const countText = computed(() => (tiles.value.length ? tiles.value.length + ' 个图标' : ''))

const emptyMain = computed(() => {
  if (failed.value) return '读取图标列表失败'
  if (q.value.trim()) return '没有匹配的图标'
  return '还没有添加任何图标'
})

const emptyHint = computed(() => {
  if (failed.value) return '稍后重试，或进「管理」查看服务状态'
  if (q.value.trim()) return '换个关键词试试'
  return '进入「管理」新增后，这里会列出来'
})

function onAdmin() {
  if (authed.value) {
    location.href = ADMIN_BASE
    return
  }
  dlgMode.value = portalState.value.configured ? 'login' : 'setup'
  dlgOpen.value = true
}

function onAuthed() {
  dlgOpen.value = false
  portalState.value = { ...portalState.value, authed: true, configured: true }
  location.href = ADMIN_BASE
}

onMounted(async () => {
  await loadPortalState()
  try {
    const j = await request('api/icons?page=1&pageSize=500')
    rows.value = (j && j.data) || []
  } catch (e) {
    failed.value = true
    rows.value = []
  } finally {
    loaded.value = true
  }
})
</script>
