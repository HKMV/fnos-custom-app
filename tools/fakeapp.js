// 假面板：模拟真实第三方应用会做的事，专门用来戳路径前缀的坑。
//   - HTML 里各种根绝对路径（href/src/内联 fetch/style url/图片代理接口）
//   - 运行时用 JS 赋值 img.src、动态插入节点（静态重写够不到，靠 shim 的 MutationObserver）
//   - Service Worker / Web Worker 按站点根注册
//   - 静态 CSS 里 url(/x)
//   - 登录后 302 到「自己的绝对地址」
//   - 只要客户端协商 gzip 就压缩返回（真实面板都这么干）
const http = require('node:http');
const zlib = require('node:zlib');

const PORT = Number(process.env.FAKE_PORT || 18081);
let lastAcceptEncoding = '';

const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64'
);

const HTML = `<!doctype html><html><head>
<link rel="stylesheet" href="/style.css">
<link rel="manifest" href="/manifest.webmanifest">
<script src="/app.js"></script>
<script src="/pwa.js"></script>
<style>body{background:url(/bg.png)}</style>
</head><body>
<h1 id="title">FAKE PANEL</h1>
<img id="s1" src="/api/proxy?u=https%3A%2F%2Fcdn.example.com%2Fa.jpg">
<img id="s2" srcset="/api/proxy?u=https%3A%2F%2Fcdn.example.com%2Fsmall.jpg 1x, /api/proxy?u=https%3A%2F%2Fcdn.example.com%2Fbig.jpg 2x">
<img id="lazy" data-src="/api/proxy?u=https%3A%2F%2Fcdn.example.com%2Fb.jpg">
<script>fetch('/api/list');fetch(\`/api/tpl\`);</script>
</body></html>`;

const PWA_JS = `
try{navigator.serviceWorker.register('/sw.js').catch(function(){})}catch(e){}
fetch(location.origin+'/api/abs');
try{var w=new WebSocket('ws://'+location.host+'/ws');window.__wsUrl=w.url;
w.onopen=function(){window.__wsOpen=true};w.onerror=function(){window.__wsOpen=false}}catch(e){}
setTimeout(function(){
  var i=document.createElement('img');i.id='dyn';i.src='/runtime.png';document.body.appendChild(i);
  var j=document.createElement('img');j.id='dyn2';j.src='/api/proxy?u=https%3A%2F%2Fcdn.example.com%2Fc.jpg';
  document.body.appendChild(j);
  try{new Worker('/worker.js')}catch(e){}
},150);
`;

const CSS = `body{background:url(/img/bg.png)}@import "/base.css";`;
const JS = `fetch('/api/fromjs');var ws=new WebSocket('/ws');`;

const routes = {
  '/style.css': ['text/css; charset=utf-8', CSS],
  '/app.js': ['application/javascript; charset=utf-8', JS],
  '/pwa.js': ['application/javascript; charset=utf-8', PWA_JS],
  '/sw.js': ['application/javascript; charset=utf-8', 'self.addEventListener("install",function(){});'],
  '/worker.js': ['application/javascript; charset=utf-8', `fetch('/api/fromworker').catch(function(){});self.postMessage(1);`],
  '/manifest.webmanifest': ['application/manifest+json; charset=utf-8', '{"name":"fake","start_url":"/"}'],
};

const server = http.createServer((req, res) => {
  const url = req.url.split('?')[0];
  lastAcceptEncoding = req.headers['accept-encoding'] || '';
  if (url === '/__ae') {
    res.writeHead(200, { 'Content-Type': 'text/plain' });
    return res.end(lastAcceptEncoding);
  }
  if (url === '/login') {
    res.writeHead(302, { Location: `http://127.0.0.1:${PORT}/after?from=login` });
    return res.end();
  }
  if (url === '/after') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    return res.end('<html><body>after login</body></html>');
  }
  if (routes[url]) {
    res.writeHead(200, { 'Content-Type': routes[url][0] });
    return res.end(routes[url][1]);
  }
  if (url === '/runtime.png' || url === '/api/proxy' || url === '/logo.png') {
    res.writeHead(200, { 'Content-Type': 'image/png', 'Cache-Control': 'no-store' });
    return res.end(PNG);
  }
  if (url.startsWith('/api/')) {
    res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
    return res.end(JSON.stringify({ ok: true, url }));
  }
  const body = Buffer.from(HTML);
  const wants = /gzip/.test(lastAcceptEncoding);
  if (wants) {
    const gz = zlib.gzipSync(body);
    res.writeHead(200, {
      'Content-Type': 'text/html; charset=utf-8',
      'Content-Encoding': 'gzip',
      'Set-Cookie': 'sid=abc; Path=/; Domain=127.0.0.1; Secure',
    });
    return res.end(gz);
  }
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
  res.end(body);
});

// 真做一次 WebSocket 升级，用来验证 gateway 是否把 101 透传过去
server.on('upgrade', (req, socket) => {
  const key = req.headers['sec-websocket-key'];
  if (!key) return socket.destroy();
  const accept = require('node:crypto')
    .createHash('sha1')
    .update(key + '258EAFA5-E914-47DA-95CA-C5AB0DC85B11')
    .digest('base64');
  socket.write(
    'HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n' +
      'Sec-WebSocket-Accept: ' + accept + '\r\n\r\n'
  );
  socket.on('error', () => {});
});

server.listen(PORT, '127.0.0.1', () => {
  console.log('fake panel on ' + PORT);
});
