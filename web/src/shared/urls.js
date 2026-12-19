// 地址相关的纯函数：判定内外网、拆端口与访问路径、拼「打开」的目标地址。
// 规则与网关（internal/portal/page.go 的 AccessModeLabel、internal/iconurl）保持一致。

import { PREFIX } from './base'

// 当前是怎么访问到 NAS 的：内网 IP / .local 直连，还是 FN Connect 中继域名
export function isLan() {
  const h = (location.hostname || '').toLowerCase()
  if (!h || h === 'localhost' || h === '::1' || /^127\./.test(h) || /\.local$/.test(h)) return true
  if (/^\[?(f[cd]|fe80)/i.test(h)) return true
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(h)) {
    return /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(h)
  }
  return false
}

// 从存下来的 url 里拆出端口和访问路径，跟网关 iconurl 的解析口径一致
export function parseUrl(raw) {
  const t = String(raw || '').trim()
  let m = t.match(/^https?:\/\/[^\/:]+:(\d+)(\/.*)?$/)
  if (m) return { port: m[1], path: m[2] || '/' }
  m = t.match(/^:?\/{0,2}.*\/p\/(\d+)(\/.*)?$/)
  if (m) return { port: m[1], path: m[2] || '/' }
  return null
}

// 一条记录的「打开」地址：
//   内网直连 -> 直接连 NAS 端口；外网/中继 -> 走 /app/customIcon/p/<端口><路径>
// 没有端口时：完整外链原样打开，否则退回 full_url。
export function targetOf(row) {
  if (!row) return ''
  const raw = String(row.url || '').trim()
  const p = parseUrl(raw)
  if (p) {
    const tail = p.path && p.path !== '/' ? p.path : '/'
    if (isLan()) return location.protocol + '//' + location.hostname + ':' + p.port + tail
    const rel = row.full_url || `${PREFIX}/p/${p.port}${tail}`
    try {
      return new URL(rel, location.origin).href
    } catch (e) {
      return ''
    }
  }
  if (/^https?:\/\//i.test(raw)) return raw
  if (row.full_url) {
    try {
      return new URL(row.full_url, location.origin).href
    } catch (e) {
      return ''
    }
  }
  return ''
}

// 从 url 里取出访问路径（批量填端口时要原样带回去）
export function pathOf(u) {
  const s = String(u || '')
  const m = s.match(/^https?:\/\/[^\/:]+:\d+(\/.*)?$/)
  if (m) return m[1] || '/'
  if (s.charAt(0) === '/') return s
  return '/'
}

// 图标名首字母占位
export function letterOf(title) {
  return String(title || '?').trim().charAt(0).toUpperCase() || '?'
}
