// 验证中继前缀代理在「真浏览器」里的实际表现，专门盯用户截图里那类漏网：
// 页面发往站点根的请求（/sw.js、/api/proxy?u=…、/runtime.png）。
//
// 断言思路：把页面上所有网络请求抓下来，凡是指向站点根、又没带
// <prefix>/p/<port> 前缀的，都是漏网；再校验 DOM 里 img/srcset 的最终属性。
//
// 用法（gateway + 假面板需已在 18080 跑起来，见 tools/mock/fakeapp.js）：
//   set PUPPETEER_HOME=%USERPROFILE%\.cache\openbitfun\preview-tools
//   node tools/verify/verify-proxy-dom.mjs
//
// 退出码 0 表示全部断言通过。
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const PUPPETEER_HOME = process.env.PUPPETEER_HOME || '';
const entry = PUPPETEER_HOME
  ? pathToFileURL(path.join(PUPPETEER_HOME, 'node_modules/puppeteer-core/lib/puppeteer/puppeteer-core.js')).href
  : 'puppeteer-core';
const { default: puppeteer } = await import(entry);

const HOST = process.env.GW_HOST || '127.0.0.1';
const GW_PORT = Number(process.env.GW_PORT || 19080);
const APP_PORT = Number(process.env.APP_PORT || 18081);
const PREFIX = process.env.GW_PREFIX || '/app/customIcon';
const PAGE = `http://${HOST}:${GW_PORT}${PREFIX}/p/${APP_PORT}/`;

const BROWSER_CANDIDATES = [
  process.env.EDGE_PATH,
  'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
  'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe',
  'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
];

const results = [];
function check(name, ok, detail) {
  results.push({ name, ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? '  ' + detail : ''}`);
}

const launchOpts = {
  headless: 'new',
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--ignore-certificate-errors'],
};
if (process.env.EDGE_PATH) launchOpts.executablePath = process.env.EDGE_PATH;

let browser;
try {
  browser = await puppeteer.launch(launchOpts);
} catch (e) {
  for (const exe of BROWSER_CANDIDATES) {
    if (!exe) continue;
    try {
      browser = await puppeteer.launch({ ...launchOpts, executablePath: exe });
      break;
    } catch {}
  }
}
if (!browser) {
  console.log('FAIL  无法启动浏览器（设 EDGE_PATH 指向 Edge/Chrome）');
  process.exit(2);
}

const page = await browser.newPage();
const requests = [];
const badResponses = [];
page.on('request', (r) => requests.push({ url: r.url(), type: r.resourceType() }));
page.on('response', (r) => {
  const s = r.status();
  const u = r.url();
  // /ws 是 WebSocket 握手，假后端本来就不支持升级，不计入资源失败
  if (s >= 400 && !u.endsWith('/favicon.ico') && !/\/ws$/.test(u)) badResponses.push({ url: u, status: s });
});
page.on('pageerror', (e) => console.log('  [pageerror] ' + String(e).slice(0, 160)));
page.on('console', (m) => {
  if (m.type() === 'error') console.log('  [console.error] ' + m.text().slice(0, 160));
});

await page.goto(PAGE, { waitUntil: 'networkidle2', timeout: 30000 });
await new Promise((r) => setTimeout(r, 800));

// ---- 断言 1：页面主体能加载，且是真实面板（不是网关错误页）
const title = await page.evaluate(() => document.querySelector('#title')?.textContent || '');
check('页面主体加载成功', title === 'FAKE PANEL', `#title=${JSON.stringify(title)}`);

// ---- 断言 2：没有漏网的根路径请求
const docPath = new URL(PAGE).pathname;
const allowed = new RegExp(`^${PREFIX}/p/${APP_PORT}(/|$)`);
const stray = requests.filter((r) => {
  let u;
  try {
    u = new URL(r.url());
  } catch {
    return false;
  }
  if (u.host !== `${HOST}:${GW_PORT}`) return false;
  if (u.pathname === '/favicon.ico') return false; // 浏览器自己加的，不属于应用
  if (u.pathname === docPath) return false;
  if (allowed.test(u.pathname)) return false;
  return true;
});
check(
  '无漏网的站点根请求',
  stray.length === 0,
  stray.length ? '漏网 ' + stray.length + ' 条: ' + stray.slice(0, 6).map((s) => s.url).join(' | ') : `${requests.length} 条请求全部带前缀`
);

// ---- 断言 3：没有 4xx/5xx
check(
  '无 4xx/5xx 响应',
  badResponses.length === 0,
  badResponses.length ? badResponses.slice(0, 6).map((b) => b.status + ' ' + b.url).join(' | ') : `${requests.length} 条请求全 2xx`
);

// ---- 断言 4：Service Worker 没有按站点根注册
const swReq = requests.filter((r) => /\/sw\.js$/.test(new URL(r.url).pathname));
check('Service Worker 注册被拦（无 /sw.js 请求）', swReq.length === 0, swReq.length ? swReq.map((s) => s.url).join(' | ') : '');

// ---- 断言 5：静态 img / srcset / data-src 都被改写
const attrs = await page.evaluate(() => {
  const grab = (sel, attr) => document.querySelector(sel)?.getAttribute(attr) || '';
  return {
    s1: grab('#s1', 'src'),
    s2: grab('#s2', 'srcset'),
    lazy: grab('#lazy', 'data-src'),
    dyn: grab('#dyn', 'src'),
    dyn2: grab('#dyn2', 'src'),
    links: Array.from(document.querySelectorAll('link[href]')).map((l) => l.getAttribute('href')),
  };
});
const prefixed = (v) => typeof v === 'string' && v.includes(`${PREFIX}/p/${APP_PORT}/`);
check('静态 img[src] 带前缀', prefixed(attrs.s1), attrs.s1.slice(0, 90));
check('srcset 两个候选都带前缀', attrs.s2.split(',').every((x) => prefixed(x)), attrs.s2.slice(0, 120));
check('懒加载 data-src 带前缀', prefixed(attrs.lazy), attrs.lazy.slice(0, 90));
check('运行时 img.src 赋值带前缀', prefixed(attrs.dyn), attrs.dyn.slice(0, 90));
check('运行时插入的代理图带前缀', prefixed(attrs.dyn2), attrs.dyn2.slice(0, 90));
check('link[href] 全带前缀', attrs.links.length > 0 && attrs.links.every(prefixed), attrs.links.join(' | ').slice(0, 120));

// ---- 断言 5b：同源绝对地址（location.origin / ws://host）也被补前缀
const wsUrl = await page.evaluate(() => window.__wsUrl || '');
check('同源绝对 WebSocket 带前缀', prefixed(wsUrl), wsUrl || '(未建立)');

// ---- 断言 5c：Worker 内部发出的请求也带前缀（脚本被注入 shim 才可能）
const workerReq = requests.filter((r) => /\/api\/fromworker$/.test(new URL(r.url).pathname));
check(
  'Worker 内 fetch 带前缀',
  workerReq.length > 0 && workerReq.every((r) => prefixed(r.url)),
  workerReq.map((r) => r.url).join(' | ') || '(Worker 未发出请求)'
);

// ---- 断言 5d：WebSocket 101 升级透传成功
const wsOpen = await page.evaluate(() => window.__wsOpen === true);
check('WebSocket 握手成功（101 透传）', wsOpen);

// 断言 6：没有二次加前缀（防 <base> + shim 叠加）
const doubled = await page.evaluate((p) => document.documentElement.outerHTML.includes(p + p), `${PREFIX}/p/${APP_PORT}`);
check('无二次前缀叠加', !doubled);

// ---- 断言 7：gzip 内容没被破坏（页面能读到源码里的中文/结构）
const cssOk = await page.evaluate(() => {
  const bg = getComputedStyle(document.body).backgroundImage;
  return bg || '';
});
check('CSS 被改写且生效（url 带前缀）', prefixed(cssOk), cssOk.slice(0, 90));

await browser.close();

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} 通过`);
process.exit(failed.length === 0 ? 0 : 1);
