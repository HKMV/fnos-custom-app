// 管理界面用到的接口：业务接口走网关原生图标接口（api/*），门户接口走网关 __portal/*。
import { request } from '../shared/base'

export const api = {
  icons(params = {}) {
    const q = new URLSearchParams()
    Object.entries(params).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') q.set(k, v)
    })
    const qs = q.toString()
    return request('api/icons' + (qs ? '?' + qs : ''))
  },
  service(id) {
    return request('api/services/' + encodeURIComponent(id))
  },
  create(body) {
    return request('api/services', { method: 'POST', body })
  },
  update(id, body) {
    return request('api/services/' + encodeURIComponent(id), { method: 'PUT', body })
  },
  remove(id) {
    return request('api/services/' + encodeURIComponent(id), { method: 'DELETE' })
  },
  check(name) {
    return request('api/check/' + encodeURIComponent(name))
  },
  restart(id = 0) {
    return request('api/restartService/' + id)
  },
  installed() {
    return request('__portal/installed')
  },
  restore() {
    return request('__portal/restore', { method: 'POST' })
  },
}
