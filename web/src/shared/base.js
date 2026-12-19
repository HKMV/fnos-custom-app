// 网关挂载前缀：/app/customIcon/（Vite 的 base 与网关的 --prefix 一致）
export const BASE = import.meta.env.BASE_URL || '/app/customIcon/'
export const PREFIX = BASE.replace(/\/$/, '')
export const ADMIN_BASE = BASE + 'admin/'

export class ApiError extends Error {
  constructor(message, status = 0, data = null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.data = data
  }
}

// 统一请求：所有接口都挂在 BASE 下面，出参一律 JSON。
// 失败时抛 ApiError：message 优先取网关给的 error / message / msg，
// 拿不到就给一句人话，前端 toast 直接显示 e.message。
export async function request(path, { method = 'GET', body } = {}) {
  const init = { method, credentials: 'same-origin', headers: {} }
  if (body !== undefined) {
    init.headers['Content-Type'] = 'application/json'
    init.body = typeof body === 'string' ? body : JSON.stringify(body)
  }
  let res
  try {
    res = await fetch(BASE + path, init)
  } catch (e) {
    throw new ApiError('网络错误或服务器异常')
  }
  const text = await res.text()
  let json = null
  if (text) {
    try {
      json = JSON.parse(text)
    } catch (e) {
      json = null
    }
  }
  if (!res.ok) {
    // 会话过期：网关在 401 里带了 portal 地址，直接回门户重新登录
    if (res.status === 401 && json && json.portal) {
      location.href = json.portal
      throw new ApiError(json.error || '需要管理密码', 401, json)
    }
    const msg = (json && (json.error || json.message || json.msg)) || `操作失败（HTTP ${res.status}）`
    throw new ApiError(msg, res.status, json)
  }
  // 写接口（POST/PUT/DELETE）成功时回 2xx + 空 body，按成功处理
  if (!text.trim()) return {}
  if (json === null) throw new ApiError('响应格式不对', res.status)
  return json
}

export function absoluteUrl(rel) {
  if (!rel) return ''
  try {
    return new URL(rel, location.origin).href
  } catch (e) {
    return ''
  }
}
