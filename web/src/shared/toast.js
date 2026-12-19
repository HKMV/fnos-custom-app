// 极简全局 toast：顶部居中，自动消失。成功/错误/普通三种。
import { reactive } from 'vue'

export const toasts = reactive([])

let seq = 0

function push(type, msg, ms) {
  const id = ++seq
  const text = String(msg == null ? '' : msg)
  toasts.push({ id, type, msg: text })
  if (toasts.length > 3) toasts.shift()
  window.setTimeout(() => remove(id), ms)
  return id
}

export function remove(id) {
  const i = toasts.findIndex((t) => t.id === id)
  if (i >= 0) toasts.splice(i, 1)
}

export const toast = {
  success: (msg) => push('success', msg, 2400),
  error: (msg) => push('error', msg, 4200),
  info: (msg) => push('info', msg, 3000),
}
