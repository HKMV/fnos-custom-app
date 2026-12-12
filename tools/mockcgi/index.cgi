#!/usr/bin/env node
// 假 index.cgi：只用来做门户层、「自动取图标」与「保存后列表回读」的端到端验证（真机上是编译好的二进制）。
// gateway 通过 PATH_INFO 告诉我们请求路径，CGI 协议要求把响应头写进 stdout。
const P = process.env.PATH_INFO || '/';
const METHOD = process.env.REQUEST_METHOD || 'GET';

const PNG =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
const ICON = 'data:image/png;base64,' + PNG;

// 有状态：PUT/POST 写进来的值，后续 GET /api/icons 与 GET /api/services/<id> 都回最新的，
// 这样才能复现「保存后列表显示旧值」到底出在哪一层。
const state = {
  data: [
    {
      id: 1,
      service_name: 'customIcon.jellyfin',
      title: 'Jellyfin',
      url: 'http://192.168.10.10:8096/web/index.html',
      full_url: '/app/customIcon/p/8096/web/index.html',
      iconBase64: ICON,
      if_admin: 'f',
      permission: 'all',
    },
    {
      id: 2,
      service_name: 'customIcon.external',
      title: '外部站点',
      url: 'https://example.com/x',
      full_url: '',
      iconBase64: ICON,
      if_admin: 'f',
      permission: 'all',
    },
    {
      id: 3,
      service_name: 'customIcon.adminonly',
      title: '仅管理员可见',
      url: 'http://192.168.10.10:9091/',
      full_url: '/app/customIcon/p/9091/',
      iconBase64: ICON,
      if_admin: 't',
      permission: 'all',
    },
    // 下面是库里的两种坏形态，用来验证「读侧兜底」：
    // 4 = url 只剩路径（编辑页端口丢了）；5 = url 被写成中继地址（路径串了）
    {
      id: 4,
      service_name: 'customIcon.portlost',
      title: '端口丢失样本',
      url: '/web/index.html',
      full_url: '/app/customIcon/p/8096/web/index.html',
      iconBase64: ICON,
      if_admin: 't',
      permission: 'all',
    },
    {
      id: 5,
      service_name: 'customIcon.polluted',
      title: '路径串了样本',
      url: '/app/customIcon/p/9091/admin',
      full_url: '/app/customIcon/p/9091/admin',
      iconBase64: ICON,
      if_admin: 't',
      permission: 'all',
    },
    // 6 = 2.4.x 把中继地址写进访问路径（?toURL= 形态），编辑页会显示串味的地址
    {
      id: 6,
      service_name: 'customIcon.legacytourl',
      title: '老形态样本',
      url: '/app/customIcon/?toURL=http://${host}:3430/',
      full_url: '',
      iconBase64: ICON,
      if_admin: 't',
      permission: 'all',
    },
  ],
};

function out(type, body) {
  process.stdout.write('Content-Type: ' + type + '\r\nCache-Control: no-store\r\n\r\n' + body);
}

// CGI 是「每次请求一个进程」，内存里的改动活不过一次请求，所以落盘共享。
const fs = require('fs');
const STATE_FILE = process.env.MOCK_STATE || '/tmp/mockcgi-state.json';

function loadState() {
  try {
    const raw = fs.readFileSync(STATE_FILE, 'utf8');
    const j = JSON.parse(raw);
    if (j && Array.isArray(j.data)) return j;
  } catch (e) { /* 首次没有这个文件 */ }
  return null;
}

function saveState() {
  try {
    fs.writeFileSync(STATE_FILE, JSON.stringify(state));
  } catch (e) { /* 只读环境就算了，验证脚本会看出来 */ }
}

const persisted = loadState();
if (persisted) state.data = persisted.data;

function handle(raw) {
  // 给「从访问地址取图标」当一个真实图标源
  if (P.startsWith('/favicon')) {
    process.stdout.write('Content-Type: image/png\r\nCache-Control: no-store\r\n\r\n');
    process.stdout.write(Buffer.from(PNG, 'base64'));
    return;
  }

  // 单条详情：编辑页用它回填表单
  const mDetail = P.match(/^\/api\/services\/(\d+)$/);
  if (mDetail) {
    const id = Number(mDetail[1]);
    if (METHOD === 'GET') {
      const row = state.data.find((x) => x.id === id) || {};
      out('application/json; charset=utf-8', JSON.stringify(row));
      return;
    }
    if (METHOD === 'PUT' || METHOD === 'PATCH') {
      let j = {};
      try { j = JSON.parse(raw || '{}'); } catch (e) { j = {}; }
      const i = state.data.findIndex((x) => x.id === id);
      if (i >= 0) state.data[i] = Object.assign({}, state.data[i], j);
      saveState();
      out('application/json; charset=utf-8',
        JSON.stringify({ ok: true, saved: true, id, updated: i >= 0, stored: state.data[i] || null }));
      return;
    }
    if (METHOD === 'DELETE') {
      const i = state.data.findIndex((x) => x.id === id);
      const gone = i >= 0 ? state.data.splice(i, 1)[0] : null;
      saveState();
      out('application/json; charset=utf-8', JSON.stringify({ ok: true, deleted: !!gone }));
      return;
    }
  }

  if (P.startsWith('/api/icons')) {
    out('application/json; charset=utf-8', JSON.stringify({ data: state.data, total: state.data.length }));
    return;
  }
  if (P.startsWith('/api/services')) {
    // 新建 + 回显收到的请求体，用来断言网关有没有把图标补进 body
    let keys = [];
    let iconBase64Len = 0;
    if (raw) {
      try {
        const j = JSON.parse(raw);
        keys = Object.keys(j);
        iconBase64Len = String(j.iconBase64 || '').length;
        if (METHOD === 'POST') {
          const id = Math.max(0, ...state.data.map((x) => x.id)) + 1;
          state.data.push(Object.assign({ if_admin: 't', permission: 'all' }, j, { id }));
          saveState();
        }
      } catch (e) {
        keys = ['<不是 JSON>'];
      }
    }
    out(
      'application/json; charset=utf-8',
      JSON.stringify({ ok: true, saved: true, receivedBytes: raw.length, keys, iconBase64Len })
    );
    return;
  }
  if (P.startsWith('/api/')) {
    if (METHOD === 'GET') {
      out('application/json; charset=utf-8', JSON.stringify({ ok: true, path: P }));
    } else {
      out('application/json; charset=utf-8', JSON.stringify({ ok: true, wrote: true, path: P }));
    }
    return;
  }
  // 页面请求：真机上是 index.cgi 自己吐 dist/index.html，这里照做，方便端到端跑真 SPA
  const fs = require('fs');
  const distCandidates = [process.env.MOCK_DIST, '/w/app/dist/index.html', '../dist/index.html']
    .filter(Boolean);
  for (const f of distCandidates) {
    try {
      const html = fs.readFileSync(f, 'utf8');
      if (html) {
        out('text/html; charset=utf-8', html);
        return;
      }
    } catch (e) { /* 继续找下一个 */ }
  }
  out(
    'text/html; charset=utf-8',
    '<!doctype html><html><head><meta charset="utf-8"><title>ADMIN</title></head>' +
      '<body><h1 id="admin-spa">ADMIN SPA</h1><div class="copyright-container">upstream footer</div>' +
      '<script>window.__adminLoaded=true;</script></body></html>'
  );
}

const chunks = [];
process.stdin.on('data', (c) => chunks.push(c));
process.stdin.on('end', () => handle(Buffer.concat(chunks).toString('utf8')));
