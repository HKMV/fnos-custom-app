// 管理界面只有三个视图：列表 / 新增 / 编辑。自己实现一个极简 history 路由，
// 基路径是 /app/customIcon/admin/，刷新和前进后退都不会掉回门户。
import { ref } from 'vue'
import { ADMIN_BASE, BASE } from '../shared/base'

function parse(pathname) {
  let p = pathname.startsWith(ADMIN_BASE) ? pathname.slice(ADMIN_BASE.length) : ''
  p = p.replace(/^\/+|\/+$/g, '')
  if (p === 'add') return { name: 'add' }
  const m = p.match(/^edit\/(\d+)$/)
  if (m) return { name: 'edit', id: m[1] }
  return { name: 'list' }
}

// 网关可能以 /?admin=1 打开（历史入口），统一改写成 /admin/ 基路径再解析
function normalizeEntry() {
  if (location.pathname.startsWith(ADMIN_BASE)) return
  let rest = location.pathname.startsWith(BASE) ? location.pathname.slice(BASE.length) : ''
  rest = rest.replace(/^admin\/?/, '')
  history.replaceState(null, '', ADMIN_BASE + rest + location.hash)
}

normalizeEntry()

export const route = ref(parse(location.pathname))

export function navigate(path, { replace = false } = {}) {
  const url = ADMIN_BASE + String(path).replace(/^\/+/, '')
  if (replace) history.replaceState({}, '', url)
  else history.pushState({}, '', url)
  route.value = parse(location.pathname)
  window.scrollTo(0, 0)
}

window.addEventListener('popstate', () => {
  route.value = parse(location.pathname)
})
