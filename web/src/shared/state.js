// 门户/管理共用的网关状态（版本号、是否已设密码、当前访问方式）。
import { ref } from 'vue'
import { BASE } from './base'
import { isLan } from './urls'

export const portalState = ref({
  configured: false,
  authed: false,
  min_password: 6,
  version: '',
  mode: '',
})

let pending = null

export function loadPortalState(force = false) {
  if (pending && !force) return pending
  pending = fetch(BASE + '__portal/state', { credentials: 'same-origin' })
    .then((r) => r.json())
    .then((j) => {
      portalState.value = { ...portalState.value, ...(j || {}) }
      return portalState.value
    })
    .catch(() => portalState.value)
  return pending
}

export function versionLabel() {
  const v = String(portalState.value.version || '')
  return v ? 'v' + v.replace(/-gateway$/, '') : ''
}

// 优先用网关给的 mode（和页脚口径一致），老网关没这个字段就按主机名猜
export function modeLabel() {
  const m = portalState.value.mode
  if (m === 'lan') return '内网直连'
  if (m === 'wan') return '外网中继'
  return isLan() ? '内网直连' : '外网中继'
}
