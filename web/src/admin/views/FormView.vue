<template>
  <div class="page">
    <div class="pagehead">
      <h1>{{ isEdit ? '编辑图标' : '新增图标' }}</h1>
      <div class="toolbar">
        <a class="btn btn-ghost" :href="ADMIN_BASE" title="返回图标列表" @click.prevent="backToList">
          <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M14 6l-6 6 6 6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <span>返回列表</span>
        </a>
      </div>
    </div>

    <div class="card form-card">
      <div v-if="loading" class="empty"><p>加载中…</p></div>

      <form v-else class="form" novalidate @submit.prevent="submit">
        <!-- 服务名称 -->
        <div class="field">
          <label class="field-label req" for="f-service">服务名称</label>
          <div class="field-control">
            <input
              id="f-service"
              v-model.trim="form.service_name"
              class="input"
              type="text"
              :readonly="isEdit"
              :disabled="isEdit"
              placeholder="请输入服务名称"
              autocomplete="off"
              @input="syncInstall"
            />
            <div v-if="errors.service_name" class="field-err">{{ errors.service_name }}</div>
          </div>
        </div>

        <!-- 图标显示名称 -->
        <div class="field">
          <label class="field-label req" for="f-title">图标显示名称</label>
          <div class="field-control">
            <input id="f-title" v-model.trim="form.title" class="input" type="text" placeholder="请输入图标显示名称" autocomplete="off" />
            <div v-if="errors.title" class="field-err">{{ errors.title }}</div>
          </div>
        </div>

        <!-- 图标上传 -->
        <div class="field">
          <span class="field-label">图标上传</span>
          <div class="field-control">
            <div class="upload-row">
              <div v-if="form.iconBase64" class="upload-preview">
                <img :src="form.iconBase64" alt="图标预览" />
              </div>
              <div class="upload-btns">
                <div class="flex items-center flex-wrap gap-2">
                  <label class="btn btn-soft upload-btn">
                    <input ref="fileEl" type="file" accept="image/*" class="sr-only" @change="onPick" />
                    <span>{{ form.iconBase64 ? '重新上传' : '选择图片' }}</span>
                  </label>
                  <button v-if="form.iconBase64" type="button" class="btn btn-ghost" @click="clearIcon">删除</button>
                  <span class="hint">推荐PNG含有透明通道格式，建议尺寸 256×256，1:1 比例</span>
                </div>
              </div>
            </div>
            <div class="notice icon-hint">
              <b>没选图片也能有图标</b>：保存后会按「访问端口 + 访问路径」自动去目标站点取 favicon（先看页面里的 apple-touch-icon / link
              rel=icon，再试 /favicon.ico）。想看取到的结果，保存后回列表即可。
            </div>
          </div>
        </div>

        <!-- 访问权限 -->
        <div class="field">
          <span class="field-label">访问权限</span>
          <div class="field-control">
            <div class="seg seg-fill" role="radiogroup" aria-label="访问权限">
              <button type="button" role="radio" :aria-checked="form.if_admin === 'f'" :class="{ 'is-active': form.if_admin === 'f' }" @click="form.if_admin = 'f'">
                设备内所有用户
              </button>
              <button type="button" role="radio" :aria-checked="form.if_admin === 't'" :class="{ 'is-active': form.if_admin === 't' }" @click="form.if_admin = 't'">
                仅管理员可见
              </button>
            </div>
          </div>
        </div>

        <!-- URL类型 -->
        <div class="field">
          <span class="field-label">URL类型</span>
          <div class="field-control">
            <div class="seg seg-fill" role="radiogroup" aria-label="URL类型">
              <button type="button" role="radio" :aria-checked="form.url_type === '1'" :class="{ 'is-active': form.url_type === '1' }" @click="setUrlType('1')">
                <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
                  <path d="M4 7h16M4 12h16M4 17h10" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
                </svg>
                <span>NAS内部</span>
              </button>
              <button type="button" role="radio" :aria-checked="form.url_type === '2'" :class="{ 'is-active': form.url_type === '2' }" @click="setUrlType('2')">
                <span>外部链接</span>
                <svg class="w-4 h-4" viewBox="0 0 24 24" aria-hidden="true">
                  <path
                    d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2"
                    stroke-linecap="round"
                  />
                </svg>
              </button>
            </div>
          </div>
        </div>

        <!-- 打开方式 -->
        <div class="field">
          <label class="field-label req" for="f-type">打开方式</label>
          <div class="field-control">
            <select id="f-type" v-model="form.type" class="select" :disabled="external">
              <option value="iframe">窗口模式(仅支持NAS内http协议及应用中心cgi页面)</option>
              <option value="url">浏览器新标签页</option>
            </select>
          </div>
        </div>

        <!-- 访问端口 -->
        <div class="field">
          <label class="field-label" for="f-port">访问端口</label>
          <div class="field-control">
            <input
              id="f-port"
              v-model.trim="form.port"
              class="input"
              type="text"
              inputmode="numeric"
              placeholder="不填写即为NAS默认端口, 或输入应用端口号"
              autocomplete="off"
              :disabled="external"
            />
          </div>
        </div>

        <!-- 访问路径 -->
        <div class="field">
          <label class="field-label req" for="f-url">访问路径</label>
          <div class="field-control">
            <input
              id="f-url"
              v-model.trim="form.url"
              class="input"
              type="text"
              :placeholder="external ? '外部链接填完整URL，如 https://example.com/' : '内部服务端口对应的路径，如 / 或 /panel'"
              autocomplete="off"
            />
            <div v-if="errors.url" class="field-err">{{ errors.url }}</div>
          </div>
        </div>

        <!-- 自定义URL（只读预览） -->
        <div class="field">
          <label class="field-label" for="f-full">自定义URL</label>
          <div class="field-control">
            <input id="f-full" class="input" :value="fullUrl" readonly tabindex="-1" placeholder="自动生成，不用填" />
            <div class="hint">自定义URL 自动生成（/app/customIcon/p/端口+路径），FN Connect 中继与外网访问都走这个地址，不用手填。</div>
          </div>
        </div>

        <!-- 系统图标开关 -->
        <div class="field">
          <span class="field-label">系统图标</span>
          <div class="field-control">
            <label class="switch" for="f-sysicon">
              <input id="f-sysicon" v-model="installSystem" type="checkbox" />
              <span class="switch-track"></span>
              <span>显示在 NAS 桌面 / 手机 App</span>
            </label>
            <div class="hint">关掉就只在本应用的门户里显示，不占系统桌面。</div>
            <div v-if="installErrShort" class="form-err" :title="installErrFull">{{ installErrShort }}</div>
          </div>
        </div>

        <div class="form-actions">
          <button type="submit" class="btn btn-primary btn-lg" :disabled="saving">{{ isEdit ? '更新' : '保存' }}</button>
          <button type="button" class="btn btn-ghost btn-lg" :disabled="saving" @click="backToList">取消</button>
        </div>
      </form>
    </div>

    <AppFooter />
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import { navigate } from '../router'
import { ADMIN_BASE, PREFIX } from '../../shared/base'
import { toast } from '../../shared/toast'
import AppFooter from '../../shared/components/AppFooter.vue'

const props = defineProps({
  id: { type: String, default: '' },
  isEdit: { type: Boolean, default: false },
})

const loading = ref(true)
const saving = ref(false)
const rowRaw = ref(null)
const fileEl = ref(null)
const installSystem = ref(false)
const installed = reactive({ names: [], last: null, err: '' })

const form = reactive({
  service_name: '',
  title: '',
  iconBase64: '',
  type: 'url',
  url: '',
  port: '',
  if_admin: 't',
  url_type: '1',
})

const errors = reactive({ service_name: '', title: '', url: '' })

const external = computed(() => form.url_type === '2')

// 只读预览：和网关 iconurl.CanonicalURLs 同口径
const fullUrl = computed(() => {
  if (form.url_type === '2') return form.url || ''
  const path = form.url ? (form.url.startsWith('/') ? form.url : '/' + form.url) : ''
  const port = String(form.port || '').trim()
  if (!path || !/^\d{1,5}$/.test(port)) return ''
  return `${PREFIX}/p/${port}${path}`
})

const installErrFull = computed(() => {
  if (installed.err) return '读系统图标状态失败：' + installed.err
  const l = installed.last
  if (l && l.ok === false && l.msg) {
    return '上次' + (l.install ? '安装' : '移除') + '没成功（' + l.name + '）：' + l.msg
  }
  return ''
})
const installErrShort = computed(() => installErrFull.value.split('\n')[0].replace(/\s+DETAIL:.*$/, ''))

function splitEndpoint(row) {
  const t = String(row.url || '').trim()
  let m = t.match(/^https?:\/\/[^\/:]+:(\d+)(\/.*)?$/)
  if (m) return { port: m[1], path: m[2] || '/' }
  m = t.match(/^:?\/{0,2}.*\/p\/(\d+)(\/.*)?$/)
  if (m) return { port: m[1], path: m[2] || '/' }
  if (/^https?:\/\//i.test(t)) return { port: '', path: '/' }
  const fm = String(row.full_url || '').match(/\/p\/(\d+)(\/.*)?$/)
  if (fm && t.startsWith('/')) return { port: fm[1], path: t }
  return { port: String(row.port || ''), path: t || '/' }
}

function fillForm(row) {
  form.service_name = String(row.service_name || '')
  form.title = String(row.title || '')
  form.iconBase64 = String(row.iconBase64 || '')
  form.if_admin = String(row.if_admin) === 'f' ? 'f' : 't'
  const isExt = String(row.url_type || '1') === '2'
  form.url_type = isExt ? '2' : '1'
  if (isExt) {
    form.type = 'url'
    form.url = String(row.url || '')
    form.port = ''
  } else {
    form.type = row.type === 'iframe' ? 'iframe' : 'url'
    const ep = splitEndpoint(row)
    form.port = ep.port
    form.url = ep.path
  }
}

function setUrlType(v) {
  if (form.url_type === v) return
  form.url_type = v
  if (v === '2') {
    form.type = 'url'
    form.port = ''
  } else if (/^https?:\/\//i.test(form.url.trim())) {
    form.url = '/'
  }
}

function syncInstall() {
  const name = form.service_name.trim()
  if (!name) {
    installSystem.value = false
    return
  }
  // 表单里的服务名是不带前缀的短名（详情接口回填的就是短名），
  // 而 __portal/installed 给的是库里的全名 customIcon.<name>，两边要对上
  const full = /^customIcon\./.test(name) ? name : 'customIcon.' + name
  installSystem.value = installed.names.includes(full)
}

async function refreshInstalled() {
  try {
    const j = await api.installed()
    if (j && j.ok === false) {
      installed.err = j.error || '读取失败'
      installed.names = (j && j.names) || []
      installed.last = (j && j.last) || null
    } else {
      installed.err = ''
      installed.names = (j && j.names) || []
      installed.last = (j && j.last) || null
    }
  } catch (e) {
    installed.err = (e && e.message) || '网络错误'
  }
  syncInstall()
}

function onPick(e) {
  const input = e.target
  const file = input.files && input.files[0]
  input.value = ''
  if (!file) return
  if (!/^image\//.test(file.type)) {
    toast.error('请选择图片文件')
    return
  }
  if (file.size > 8 * 1024 * 1024) {
    toast.error('图片太大（最大 8MB）')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    const img = new Image()
    img.onload = () => {
      try {
        form.iconBase64 = cropSquare(img)
      } catch (err) {
        toast.error('图片处理失败')
      }
    }
    img.onerror = () => toast.error('图片解析失败')
    img.src = String(reader.result || '')
  }
  reader.onerror = () => toast.error('读取图片失败')
  reader.readAsDataURL(file)
}

// 居中裁成正方形再缩到 256×256，统一存成 PNG（保留透明通道）
function cropSquare(img) {
  const size = 256
  const w = img.naturalWidth || img.width
  const h = img.naturalHeight || img.height
  const side = Math.min(w, h)
  const canvas = document.createElement('canvas')
  canvas.width = size
  canvas.height = size
  const ctx = canvas.getContext('2d')
  ctx.imageSmoothingEnabled = true
  ctx.imageSmoothingQuality = 'high'
  ctx.drawImage(img, (w - side) / 2, (h - side) / 2, side, side, 0, 0, size, size)
  return canvas.toDataURL('image/png')
}

function clearIcon() {
  form.iconBase64 = ''
  if (fileEl.value) fileEl.value.value = ''
}

function validate() {
  errors.service_name = ''
  errors.title = ''
  errors.url = ''
  const name = form.service_name.trim()
  if (!name) errors.service_name = '请输入服务名称'
  else if (!/^[A-Za-z0-9_-]+$/.test(name)) errors.service_name = '服务名称仅支持字母、数字、下划线、连字符组合'
  if (!form.title.trim()) errors.title = '请输入图标显示名称'
  const url = form.url.trim()
  if (!url) errors.url = '请输入访问路径'
  else if (!/^(\/.*|https?:\/\/.*)$/.test(url)) errors.url = '访问路径格式不正确（相对路径以 / 开头，或填写完整 URL）'
  else if (form.url_type === '1' && /^https?:/i.test(url)) errors.url = 'NAS内部链接需要在访问路径中设置应为相对路径！'
  return !errors.service_name && !errors.title && !errors.url
}

async function submit() {
  if (saving.value) return
  if (!validate()) {
    toast.error('请检查表单填写是否正确')
    return
  }
  saving.value = true
  try {
    const name = form.service_name.trim()
    const path = form.url_type === '1' ? (form.url.startsWith('/') ? form.url : '/' + form.url) : form.url
    const payload = {
      ...(rowRaw.value || {}),
      service_name: name,
      title: form.title.trim(),
      iconBase64: form.iconBase64 || '',
      type: form.url_type === '2' ? 'url' : form.type,
      url: path,
      port: form.url_type === '2' ? '' : String(form.port || '').trim(),
      if_admin: form.if_admin,
      url_type: form.url_type,
      full_url: fullUrl.value,
      default_url: fullUrl.value,
      ci_install_system: !!installSystem.value,
    }
    if (props.isEdit) {
      await api.update(props.id, payload)
      toast.success('更新成功')
    } else {
      const chk = await api.check('customIcon.' + name)
      if (chk && Number(chk.count || 0) > 0) {
        toast.error('服务名称已存在')
        return
      }
      await api.create(payload)
      toast.success('新增成功')
    }
    navigate('')
  } catch (e) {
    toast.error((e && e.message) || (props.isEdit ? '更新失败' : '新增失败'))
  } finally {
    saving.value = false
  }
}

function backToList() {
  navigate('')
}

onMounted(async () => {
  if (props.isEdit) {
    try {
      const row = await api.service(props.id)
      rowRaw.value = row || {}
      fillForm(rowRaw.value)
    } catch (e) {
      toast.error((e && e.message) || '加载失败')
    } finally {
      loading.value = false
    }
  } else {
    loading.value = false
  }
  await refreshInstalled()
})
</script>
