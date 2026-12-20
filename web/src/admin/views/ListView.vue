<template>
  <div class="page">
    <div class="pagehead">
      <h1>扩展图标管理</h1>
      <div class="toolbar">
        <button type="button" class="btn btn-ghost" title="修改进入管理界面的密码" @click="pwOpen = true">改密码</button>
        <a class="btn btn-ghost" :href="BASE" title="回到应用入口" aria-label="回到应用入口">
          <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M14 6l-6 6 6 6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <span>返回入口</span>
        </a>
      </div>
    </div>

    <div class="card searchbar">
      <form class="searchform" @submit.prevent="onSearch">
        <div class="sfield">
          <span class="sfield-label">服务名称</span>
          <input v-model="f.service_name" class="input sfield-input" type="text" placeholder="请输入服务名称" autocomplete="off" />
        </div>
        <div class="sfield">
          <span class="sfield-label">图标名称</span>
          <input v-model="f.title" class="input sfield-input" type="text" placeholder="请输入图标名称" autocomplete="off" />
        </div>
        <div class="sbtns">
          <button type="submit" class="btn btn-primary">
            <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
              <circle cx="11" cy="11" r="7" fill="none" stroke="currentColor" stroke-width="2" />
              <path d="M16.5 16.5L21 21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
            </svg>
            <span>搜索</span>
          </button>
          <button type="button" class="btn btn-ghost" @click="onReset">
            <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
              <path d="M4 12a8 8 0 1 0 2.4-5.7M4 4v4h4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
            <span>重置</span>
          </button>
        </div>
      </form>
      <div class="sactions">
        <button type="button" class="btn btn-primary" @click="goAdd">
          <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M12 5v14M5 12h14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
          </svg>
          <span>新增图标</span>
        </button>
        <button type="button" class="btn btn-warn" @click="reloadOpen = true">
          <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M20 12a8 8 0 1 1-2.4-5.7M20 4v4h-4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <span>重载服务</span>
        </button>
      </div>
    </div>

    <div class="card list-card">
      <!-- 宽屏：表格 -->
      <div v-if="!isMobile" class="table-wrap">
        <table class="table">
          <thead>
            <tr>
              <th>图标名称</th>
              <th>服务名称</th>
              <th>图标预览</th>
              <th title="显示在 NAS 桌面 / 手机 App">系统图标</th>
              <th>打开方式</th>
              <th>端口号</th>
              <th>访问路径</th>
              <th>自定义URL</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in rows" :key="row.id">
              <td class="cell-title">{{ row.title }}</td>
              <td><span class="tag tag-plain">{{ shortService(row.service_name) }}</span></td>
              <td>
                <img v-if="iconSrc(row)" :src="iconSrc(row)" class="row-icon" alt="" />
                <span v-else class="row-icon row-icon-ph">{{ letterOf(row.title) }}</span>
              </td>
              <td>
                <span
                  v-if="installedKnown"
                  class="tag"
                  :class="isInstalled(row) ? 'tag-ok' : 'tag-plain'"
                  :title="isInstalled(row) ? '显示在 NAS 桌面 / 手机 App（已开启）' : '只在门户显示，不占系统桌面'"
                >{{ isInstalled(row) ? '显示' : '不显示' }}</span>
                <span v-else class="text-fg3" title="读取系统图标状态失败">—</span>
              </td>
              <td>{{ openModeText(row) }}</td>
              <td>
                <span v-if="portOf(row)" class="tag">{{ portOf(row) }}</span>
                <span v-else class="text-fg3">默认端口</span>
              </td>
              <td><span class="tag tag-plain">{{ pathOfRow(row) }}</span></td>
              <td class="cell-url">
                <span v-if="row.full_url" class="url-text" :title="row.full_url">{{ row.full_url }}</span>
                <span v-else class="text-fg3">—</span>
              </td>
              <td>
                <div class="row-actions">
                  <a
                    v-if="targetOf(row)"
                    class="btn btn-soft btn-sm"
                    :href="targetOf(row)"
                    :title="'在当前页打开：' + targetOf(row)"
                    rel="noreferrer"
                  >
                    <svg class="w-3.5 h-3.5" viewBox="0 0 24 24" aria-hidden="true">
                      <path
                        d="M14 4h6v6M20 4l-8.5 8.5M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="2"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      />
                    </svg>
                    <span>打开</span>
                  </a>
                  <span v-else class="btn btn-soft btn-sm is-disabled" aria-disabled="true">打开</span>
                  <button type="button" class="btn btn-ghost btn-sm" @click="goEdit(row)">编辑</button>
                  <button type="button" class="btn btn-danger-ghost btn-sm" @click="askDelete(row)">删除</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 窄屏：卡片 -->
      <div v-else class="list-cards">
        <div v-for="row in rows" :key="row.id" class="item-card">
          <div class="item-head">
            <img v-if="iconSrc(row)" :src="iconSrc(row)" class="item-icon" alt="" />
            <span v-else class="item-icon item-icon-ph">{{ letterOf(row.title) }}</span>
            <div class="min-w-0 flex-1">
              <div class="item-title">{{ row.title }}</div>
              <span class="tag tag-plain mt-1.5">{{ shortService(row.service_name) }}</span>
            </div>
          </div>
          <dl class="item-rows">
            <div class="item-row">
              <dt>系统图标</dt>
              <dd>
                <span v-if="installedKnown" class="tag" :class="isInstalled(row) ? 'tag-ok' : 'tag-plain'">
                  {{ isInstalled(row) ? '显示在 NAS 桌面 / 手机 App' : '仅门户显示' }}
                </span>
                <span v-else class="text-fg3">—</span>
              </dd>
            </div>
            <div class="item-row">
              <dt>打开方式</dt>
              <dd>{{ openModeText(row) }}</dd>
            </div>
            <div class="item-row">
              <dt>端口号</dt>
              <dd>
                <span v-if="portOf(row)" class="tag">{{ portOf(row) }}</span>
                <span v-else class="text-fg3">默认端口</span>
              </dd>
            </div>
            <div class="item-row">
              <dt>访问路径</dt>
              <dd><span class="tag tag-plain">{{ pathOfRow(row) }}</span></dd>
            </div>
            <div v-if="row.full_url" class="item-row">
              <dt>自定义URL</dt>
              <dd class="break-all">{{ row.full_url }}</dd>
            </div>
          </dl>
          <div class="item-actions">
            <a v-if="targetOf(row)" class="btn btn-primary" :href="targetOf(row)" :title="'在当前页打开：' + targetOf(row)" rel="noreferrer">打开</a>
            <span v-else class="btn btn-primary is-disabled" aria-disabled="true">打开</span>
            <button type="button" class="btn btn-ghost" @click="goEdit(row)">编辑</button>
            <button type="button" class="btn btn-danger-ghost" @click="askDelete(row)">删除</button>
          </div>
        </div>
      </div>

      <!-- 空态 -->
      <div v-if="loading && !rows.length" class="empty"><p>加载中…</p></div>
      <div v-else-if="!rows.length" class="empty">
        <template v-if="!emptyFromFilter">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <rect x="3.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
            <rect x="13.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
            <rect x="3.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
            <rect x="13.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8" />
          </svg>
          <p>{{ emptyMsg }}</p>
          <p class="hint">{{ emptyHint }}</p>
          <div class="flex justify-center flex-wrap gap-2.5 mt-4">
            <a class="btn btn-ghost" :href="BASE + '__portal/diag'" target="_blank" rel="noopener noreferrer">查看诊断</a>
            <button type="button" class="btn btn-primary" :disabled="restoring" @click="doRestore">{{ restoring ? '恢复中…' : '尝试恢复' }}</button>
          </div>
        </template>
        <template v-else>
          <p>暂无数据</p>
          <p class="hint">换个搜索条件，或者点「重置」</p>
        </template>
      </div>
    </div>

    <div v-if="total > 0" class="pager">
      <span>共 {{ total }} 条</span>
      <select class="select pager-size" :value="pageSize" aria-label="每页条数" @change="onPageSize">
        <option v-for="s in sizes" :key="s" :value="s">{{ s }}条/页</option>
      </select>
      <div class="pager-pages">
        <button type="button" class="btn btn-ghost btn-sm pager-nav" :disabled="page <= 1" aria-label="上一页" @click="goPage(page - 1)">‹</button>
        <template v-for="p in pages" :key="p">
          <span v-if="typeof p === 'string'" class="pager-gap">…</span>
          <button v-else type="button" class="btn btn-sm pager-num" :class="p === page ? 'is-active' : 'btn-ghost'" @click="goPage(p)">{{ p }}</button>
        </template>
        <button type="button" class="btn btn-ghost btn-sm pager-nav" :disabled="page >= pageCount" aria-label="下一页" @click="goPage(page + 1)">›</button>
      </div>
      <span class="pager-jump">前往 <input v-model="jump" class="input pager-input" type="number" min="1" :max="pageCount" inputmode="numeric" @keyup.enter="doJump" /> 页</span>
    </div>

    <AppFooter />

    <Modal :open="!!deleteRow" title="删除确认" width="380px" @close="deleteRow = null">
      <p class="dialog-tip">确定要删除「{{ deleteRow && deleteRow.title }}」这个图标吗？</p>
      <div class="flex justify-end gap-2.5 mt-4">
        <button type="button" class="btn btn-ghost" :disabled="deleting" @click="deleteRow = null">取消</button>
        <button type="button" class="btn btn-danger" :disabled="deleting" @click="doDelete">确定</button>
      </div>
    </Modal>

    <Modal :open="reloadOpen" title="重载服务" width="420px" @close="reloadOpen = false">
      <p class="dialog-tip">重载服务会让应用中心重新读取图标配置，期间图标可能短暂不可用，确定继续吗？</p>
      <div class="flex justify-end gap-2.5 mt-4">
        <button type="button" class="btn btn-ghost" :disabled="reloading" @click="reloadOpen = false">取消</button>
        <button type="button" class="btn btn-primary" :disabled="reloading" @click="doReload">确定</button>
      </div>
    </Modal>

    <PasswordDialog :open="pwOpen" mode="change" @close="pwOpen = false" @success="onPwChanged" />
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import { navigate } from '../router'
import { BASE } from '../../shared/base'
import { useMediaQuery } from '../../shared/media'
import { letterOf, parseUrl, pathOf, targetOf } from '../../shared/urls'
import { toast } from '../../shared/toast'
import AppFooter from '../../shared/components/AppFooter.vue'
import Modal from '../../shared/components/Modal.vue'
import PasswordDialog from '../../shared/components/PasswordDialog.vue'

const isMobile = useMediaQuery('(max-width: 860px)')

const rows = ref([])
const total = ref(0)
const loading = ref(true)
const page = ref(1)
const pageSize = ref(10)
const sizes = [10, 20, 30]
const jump = ref('')
const f = reactive({ service_name: '', title: '' })
const applied = reactive({ service_name: '', title: '' })

const deleteRow = ref(null)
const deleting = ref(false)
const reloadOpen = ref(false)
const reloading = ref(false)
const restoring = ref(false)
const emptyMsg = ref('暂无数据')
const emptyHint = ref('')

const pwOpen = ref(false)

// 哪些条目已经装进 trim_sac.entry（= 显示在 NAS 桌面 / 手机 App）：
// 和编辑页同一个来源 __portal/installed；读不到就显示「—」，不能假报成未开启
const installedNames = ref(new Set())
const installedKnown = ref(false)

function fullService(name) {
  const s = String(name || '')
  return s.startsWith('customIcon.') ? s : 'customIcon.' + s
}

function isInstalled(row) {
  return installedNames.value.has(fullService(row.service_name))
}

const pageCount = computed(() => Math.max(1, Math.ceil(total.value / pageSize.value)))
const emptyFromFilter = computed(() => !!(applied.service_name || applied.title))

const pages = computed(() => {
  const n = pageCount.value
  const cur = page.value
  if (n <= 7) return Array.from({ length: n }, (_, i) => i + 1)
  const set = new Set([1, n, cur, cur - 1, cur + 1])
  if (cur <= 3) {
    set.add(2)
    set.add(3)
    set.add(4)
  }
  if (cur >= n - 2) {
    set.add(n - 1)
    set.add(n - 2)
    set.add(n - 3)
  }
  const nums = [...set].filter((x) => x >= 1 && x <= n).sort((a, b) => a - b)
  const out = []
  let prev = 0
  for (const x of nums) {
    if (prev && x - prev > 1) out.push('…' + x)
    out.push(x)
    prev = x
  }
  return out
})

function shortService(name) {
  const s = String(name || '')
  return s.startsWith('customIcon.') ? s.slice('customIcon.'.length) : s
}

function iconSrc(row) {
  const s = row.iconBase64 || row.icon || ''
  if (!s) return ''
  if (/^(data:|https?:\/\/|\/)/i.test(s)) return s
  return BASE + s.replace(/^\.?\//, '')
}

function openModeText(row) {
  return row.type === 'iframe' ? '窗口' : '新标签页'
}

function portOf(row) {
  const p = parseUrl(row.url)
  return p ? p.port : ''
}

function pathOfRow(row) {
  const p = parseUrl(row.url)
  if (p) return p.path
  return String(row.url || '') || '—'
}

async function load() {
  loading.value = true
  try {
    const [j, ins] = await Promise.all([
      api.icons({
        page: page.value,
        pageSize: pageSize.value,
        service_name: applied.service_name,
        title: applied.title,
      }),
      api.installed().catch(() => null),
    ])
    if (ins && Array.isArray(ins.names)) {
      installedNames.value = new Set(ins.names)
      installedKnown.value = true
    } else {
      installedNames.value = new Set()
      installedKnown.value = false
    }
    rows.value = (j && j.data) || []
    total.value = Number((j && j.total) || 0)
    if (!rows.value.length && total.value > 0 && page.value > 1) {
      page.value = Math.max(1, Math.ceil(total.value / pageSize.value))
      return load()
    }
  } catch (e) {
    rows.value = []
    total.value = 0
    toast.error((e && e.message) || '网络错误或服务器异常')
  } finally {
    loading.value = false
  }
}

function onSearch() {
  applied.service_name = f.service_name.trim()
  applied.title = f.title.trim()
  page.value = 1
  load()
}

function onReset() {
  f.service_name = ''
  f.title = ''
  onSearch()
}

function onPageSize(e) {
  pageSize.value = Number(e.target.value) || 10
  page.value = 1
  load()
}

function goPage(p) {
  if (p < 1 || p > pageCount.value || p === page.value) return
  page.value = p
  jump.value = ''
  load()
}

function doJump() {
  const n = parseInt(jump.value, 10)
  if (!Number.isFinite(n)) return
  goPage(Math.min(Math.max(n, 1), pageCount.value))
}

function goAdd() {
  navigate('add')
}

function goEdit(row) {
  navigate('edit/' + row.id)
}

function askDelete(row) {
  deleteRow.value = row
}

async function doDelete() {
  const row = deleteRow.value
  if (!row || deleting.value) return
  deleting.value = true
  try {
    await api.remove(row.id)
    deleteRow.value = null
    toast.success('删除成功')
    await load()
  } catch (e) {
    toast.error((e && e.message) || '删除失败')
  } finally {
    deleting.value = false
  }
}

async function doReload() {
  if (reloading.value) return
  reloading.value = true
  try {
    await api.restart(0)
    reloadOpen.value = false
    toast.info('发送成功,请等待服务重载完成')
  } catch (e) {
    toast.error((e && e.message) || '重载失败')
  } finally {
    reloading.value = false
  }
}

async function doRestore() {
  if (restoring.value) return
  restoring.value = true
  try {
    const j = await api.restore()
    const probe = (j && j.probe) || {}
    const n = probe.rows == null ? '?' : probe.rows
    const out = (j && (j.out || j.error)) || ''
    if (j && j.ok) {
      emptyMsg.value = `恢复已执行，现在库里读到 ${n} 条。${out ? ' ' + out : ''}`
      emptyHint.value = ''
      if (Number(probe.rows) > 0) {
        window.setTimeout(() => load(), 1200)
      }
    } else {
      emptyMsg.value = '恢复失败：' + out
      emptyHint.value = ''
    }
  } catch (e) {
    emptyMsg.value = '恢复请求失败：' + ((e && e.message) || '网络错误')
    emptyHint.value = ''
  } finally {
    restoring.value = false
  }
}

function onPwChanged() {
  pwOpen.value = false
  toast.success('密码已更新')
}

onMounted(load)
</script>
