#!/usr/bin/env node
// 假 index.cgi：只用来做门户层端到端验证（真机上是编译好的二进制）。
// gateway 通过 PATH_INFO 告诉我们请求路径，CGI 协议要求把响应头写进 stdout。
const P = process.env.PATH_INFO || '/';
const METHOD = process.env.REQUEST_METHOD || 'GET';

const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
const ICON = 'data:image/png;base64,' + PNG;

const ICONS = {
  data: [
    {
      id: 1,
      title: 'Jellyfin',
      url: 'http://192.168.10.10:8096/web/index.html',
      full_url: '/app/customIcon/p/8096/web/index.html',
      iconBase64: ICON,
      if_admin: 'f',
      permission: 'all',
    },
    {
      id: 2,
      title: '外部站点',
      url: 'https://example.com/x',
      full_url: '',
      iconBase64: ICON,
      if_admin: 'f',
      permission: 'all',
    },
    {
      id: 3,
      title: '仅管理员可见',
      url: 'http://192.168.10.10:9091/',
      full_url: '/app/customIcon/p/9091/',
      iconBase64: ICON,
      if_admin: 't',
      permission: 'all',
    },
  ],
  total: 3,
};

function out(type, body) {
  process.stdout.write('Content-Type: ' + type + '\r\nCache-Control: no-store\r\n\r\n' + body);
}

if (P.startsWith('/api/icons')) {
  out('application/json; charset=utf-8', JSON.stringify(ICONS));
} else if (P.startsWith('/api/')) {
  if (METHOD === 'GET') {
    out('application/json; charset=utf-8', JSON.stringify({ ok: true, path: P }));
  } else {
    out('application/json; charset=utf-8', JSON.stringify({ ok: true, wrote: true, path: P }));
  }
} else {
  out(
    'text/html; charset=utf-8',
    '<!doctype html><html><head><meta charset="utf-8"><title>ADMIN</title></head>' +
      '<body><h1 id="admin-spa">ADMIN SPA</h1><div class="copyright-container">upstream footer</div>' +
      '<script>window.__adminLoaded=true;</script></body></html>'
  );
}
