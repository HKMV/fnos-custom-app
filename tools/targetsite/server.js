// 验证「代理页面注入返回入口」用的假第三方应用：一个最普通的 HTML 页面。
const http = require('http');
const port = Number(process.env.PORT || 18081);

const page = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>DEMO APP</title>
<style>body{font:16px/1.6 -apple-system,system-ui,sans-serif;padding:90px 24px;color:#111}
h1{margin:0 0 8px;font-size:22px}p{color:#555}</style></head>
<body><h1 id="demo-app">DEMO APP</h1><p>第三方应用示例页面（用来验证代理注入）</p></body></html>`;

http
  .createServer((req, res) => {
    if (req.url === '/health') {
      res.writeHead(200, { 'Content-Type': 'text/plain' });
      res.end('ok');
      return;
    }
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-store' });
    res.end(page);
  })
  .listen(port, '0.0.0.0', () => console.log('targetsite on', port));
