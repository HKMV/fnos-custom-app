// 验证两层结构：默认门户（图标网格、点击直达）、「管理」需要密码、登录后进 SPA。
//
// 需要先起好网关 + 假 index.cgi（tools/mockcgi/index.cgi，仅用于验证，不进安装包）：
//   chmod +x tools/mockcgi/index.cgi
//   CUSTOMICON_HEAL=0 CUSTOMICON_NORMALIZE=0 CUSTOMICON_DATADIR=/tmp/data \
//     gateway/customIcon-gateway --listen tcp:0.0.0.0:18080 --prefix /app/customIcon \
//     --appdest tools/mockcgi --socket /tmp/gw.sock
//
// 用法：
//   set PUPPETEER_HOME=%USERPROFILE%\.cache\openbitfun\preview-tools
//   set GW_HOST=127.0.0.1 & set GW_PORT=18080
//   node tools/verify-portal.mjs
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const PUPPETEER_HOME = process.env.PUPPETEER_HOME || '';
const entry = PUPPETEER_HOME
  ? pathToFileURL(path.join(PUPPETEER_HOME, 'node_modules/puppeteer-core/lib/puppeteer/puppeteer-core.js')).href
  : 'puppeteer-core';
const { default: puppeteer } = await import(entry);

const HOST = process.env.GW_HOST || '127.0.0.1';
const PORT = Number(process.env.GW_PORT || 18080);
const PREFIX = process.env.GW_PREFIX || '/app/customIcon';
const BASE = `http://${HOST}:${PORT}${PREFIX}`;
const PWD = process.env.PORTAL_PWD || 'verify-pwd-123';

const results = [];
function check(name, ok, detail) {
  results.push({ name, ok });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? '  ' + detail : ''}`);
}

const launch = {
  headless: 'new',
  args: ['--no-sandbox', '--disable-dev-shm-usage'],
  executablePath:
    process.env.EDGE_PATH || 'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
};
let browser;
try {
  browser = await puppeteer.launch(launch);
} catch {
  browser = await puppeteer.launch({ ...launch, executablePath: 'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe' });
}

const newContext = () =>
  typeof browser.createBrowserContext === 'function'
    ? browser.createBrowserContext()
    : browser.createIncognitoBrowserContext();

const ctx = await newContext();
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(String(e).slice(0, 120)));

// ---------- 1. 默认层：门户
await page.goto(BASE + '/', { waitUntil: 'networkidle2' });
await new Promise((r) => setTimeout(r, 400));

const view = await page.evaluate(() => ({
  portal: !!document.querySelector('#grid'),
  isAdmin: !!document.querySelector('#admin-spa'),
  tiles: Array.from(document.querySelectorAll('a.tile')).map((a) => ({
    title: a.querySelector('span')?.textContent || '',
    href: a.getAttribute('href'),
    target: a.getAttribute('target'),
  })),
  adminBtn: document.getElementById('btnAdmin')?.textContent || '',
}));
check('默认打开是门户页（不是管理界面）', view.portal && !view.isAdmin);
check('门户列出了图标', view.tiles.length === 2, view.tiles.map((t) => t.title).join(', '));
check('管理员专属图标对未登录者隐藏', !view.tiles.some((t) => t.title.includes('仅管理员')));
check('「管理」按钮存在', view.adminBtn === '管理', view.adminBtn);

const jelly = view.tiles.find((t) => t.title === 'Jellyfin');
check(
  '内网访问时图标直连端口',
  jelly && jelly.href === `http://${HOST}:8096/web/index.html`,
  jelly?.href
);
const ext = view.tiles.find((t) => t.title === '外部站点');
check('外部链接原样打开', ext && ext.href === 'https://example.com/x', ext?.href);
check('图标在新标签页打开（不劫持当前页）', view.tiles.every((t) => t.target === '_blank'));

// ---------- 2. 直接访问写接口要被拦
const probe = await page.evaluate(async (base) => {
  const r = await fetch(base + '/api/delete', { method: 'POST', credentials: 'same-origin', body: '{}' });
  return { status: r.status, body: await r.text() };
}, BASE);
check('未登录调用写接口被拒（401 JSON）', probe.status === 401 && probe.body.includes('需要管理密码'), `${probe.status}`);

const readProbe = await page.evaluate(async (base) => {
  const r = await fetch(base + '/api/icons?page=1&pageSize=500', { credentials: 'same-origin' });
  return r.status;
}, BASE);
check('未登录可以读列表（门户要用）', readProbe === 200, String(readProbe));

// ---------- 3. 首次进入管理 -> 设置密码 -> 直接进管理界面
await page.click('#btnAdmin');
await page.waitForSelector('dialog[open], dialog', { timeout: 5000 });
const dlg = await page.evaluate(() => ({
  open: !!document.querySelector('dialog[open]') || !!document.querySelector('dialog')?.open,
  title: document.getElementById('dlgTitle')?.textContent,
  pw2Visible: !document.getElementById('pw2')?.hidden,
}));
check('首次点「管理」进入设置密码', dlg.title?.includes('设置'), dlg.title);

await page.type('#pw1', PWD);
await page.type('#pw2', PWD);
await page.click('#dlgOk');
await page.waitForFunction(() => !!document.querySelector('#admin-spa'), { timeout: 8000 }).catch(() => {});
const afterSetup = await page.evaluate(() => ({
  isAdmin: !!document.querySelector('#admin-spa'),
  url: location.pathname,
}));
check('设置密码后直接进入管理界面', afterSetup.isAdmin, afterSetup.url);

// ---------- 4. 退出 -> 回到门户；再进要密码
await page.evaluate(async (base) => {
  await fetch(base + '/__portal/logout', { method: 'POST', credentials: 'same-origin' });
}, BASE);
await page.goto(BASE + '/', { waitUntil: 'networkidle2' });
const backToPortal = await page.evaluate(() => !!document.querySelector('#grid'));
check('退出后回到门户层', backToPortal);

await page.click('#btnAdmin');
await page.waitForSelector('dialog[open], dialog', { timeout: 5000 });
const loginTitle = await page.evaluate(() => document.getElementById('dlgTitle')?.textContent);
check('再进管理改为「输入密码」', loginTitle?.includes('进入'), loginTitle);

// 错误密码
await page.type('#pw1', 'wrong-pwd');
await page.click('#dlgOk');
await new Promise((r) => setTimeout(r, 700));
const errMsg = await page.evaluate(() => document.getElementById('dlgErr')?.textContent || '');
check('错误密码给出提示且不进入', errMsg.length > 0 && !(await page.$('#admin-spa')), errMsg);

// 正确密码
await page.evaluate(() => {
  document.getElementById('pw1').value = '';
});
await page.type('#pw1', PWD);
await page.click('#dlgOk');
await page.waitForFunction(() => !!document.querySelector('#admin-spa'), { timeout: 8000 }).catch(() => {});
check('正确密码进入管理界面', !!(await page.$('#admin-spa')));

// ---------- 5. 换一个全新上下文（等价另一台设备）
const ctx2 = await newContext();
const page2 = await ctx2.newPage();
await page2.goto(BASE + '/', { waitUntil: 'networkidle2' });
const ctx2View = await page2.evaluate(() => ({
  portal: !!document.querySelector('#grid'),
  isAdmin: !!document.querySelector('#admin-spa'),
}));
check('另一台设备默认进不去管理界面', ctx2View.portal && !ctx2View.isAdmin);

check('控制台无 JS 错误', errors.length === 0, errors.join(' | '));

await browser.close();
const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} 通过`);
process.exit(failed.length === 0 ? 0 : 1);
