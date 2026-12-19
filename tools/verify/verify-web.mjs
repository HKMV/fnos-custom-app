// 端到端验证 Vite 前端（门户 / 管理列表 / 新增 / 编辑 / 深色 / 移动端）。
// 用法：GW_BASE=http://localhost:18080/app/customIcon/ PORTAL_PW=管理密码 node tools/verify/verify-web.mjs
// 截图落在 SHOT_PREFIX（默认 tools-verify-web-）前缀的 png 里。
import path from 'node:path';
import fs from 'node:fs';
import { pathToFileURL } from 'node:url';

const HOME = process.env.USERPROFILE || '';
const entry = pathToFileURL(path.join(HOME, '.cache/openbitfun/preview-tools/node_modules/puppeteer-core/lib/puppeteer/puppeteer-core.js')).href;
const { default: puppeteer } = await import(entry);
const EXE = 'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe';
const BASE = process.env.GW_BASE || 'http://localhost:18080/app/customIcon/';
const PW = process.env.PORTAL_PW || '';
const SHOT = process.env.SHOT_PREFIX || 'tools-verify-web-';
const sleep = ms => new Promise(r => setTimeout(r, ms));
const log = (...a) => console.log(...a);
const results = [];
if (!PW) { console.error('需要设置 PORTAL_PW=管理密码'); process.exit(2); }
const ok = (name, pass, detail) => { results.push({ name, pass, detail }); log(`${pass ? 'PASS' : 'FAIL'}  ${name}  ${detail ?? ''}`); };

const browser = await puppeteer.launch({
  executablePath: EXE, headless: 'new', args: ['--no-sandbox', '--window-size=1280,900'],
  defaultViewport: { width: 1280, height: 900 },
});
const page = await browser.newPage();
const errors = [], bad = [];
page.on('console', m => { if (m.type() === 'error') errors.push(m.text().slice(0, 300)); });
page.on('pageerror', e => errors.push('pageerror: ' + String(e).slice(0, 300)));
page.on('response', r => { const s = r.status(); if (s >= 400) bad.push(s + ' ' + r.request().method() + ' ' + r.url()); });

async function shot(name, full = true) { await page.screenshot({ path: SHOT + name + '.png', fullPage: full }); }

// ---------- 1. 门户（未登录） ----------
await page.goto(BASE, { waitUntil: 'networkidle0' });
await sleep(600);
const portal = await page.evaluate(() => ({
  title: document.title,
  h1: document.querySelector('.portal-head h1')?.textContent,
  btn: document.querySelector('.portal-head button')?.textContent?.trim(),
  count: document.querySelector('.portal-count')?.textContent,
  tiles: [...document.querySelectorAll('.tiles .tile')].map(a => ({ href: a.getAttribute('href'), title: a.querySelector('.tile-title')?.textContent, img: !!a.querySelector('img.tile-icon') })),
  footer: document.querySelector('footer.footer')?.innerText.replace(/\s+/g, ' '),
  footerLinks: [...document.querySelectorAll('footer.footer a')].map(a => a.getAttribute('href')),
  search: !!document.querySelector('.portal-search'),
  hasBatch: /批量/.test(document.body.innerText),
}));
ok('门户首页渲染', portal.h1 === '应用入口' && portal.tiles.length >= 1, JSON.stringify(portal));
ok('门户图标可点（同标签 a[href]）', portal.tiles.every(t => t.href && !t.href.startsWith('javascript')), portal.tiles.map(t => t.href).join(' , '));
ok('门户无「批量填端口」', !portal.hasBatch);
await shot('portal-desktop');

// ---------- 2. 点「管理」→ 密码 → 管理列表 ----------
await page.click('.portal-head button');
await page.waitForSelector('input[type=password]', { timeout: 5000 });
const dlgTitle = await page.$eval('.dialog-title', e => e.textContent).catch(() => '');
await page.type('input[type=password]', PW);
await Promise.all([
  page.waitForNavigation({ waitUntil: 'networkidle0', timeout: 15000 }).catch(() => null),
  page.click('.dialog button[type=submit]'),
]);
await sleep(800);
ok('门户点管理弹密码框并登录进管理', page.url().endsWith('/app/customIcon/admin/'), `dialog=${dlgTitle} url=${page.url()}`);

const list = await page.evaluate(() => ({
  h1: document.querySelector('.pagehead h1')?.textContent,
  toolbar: [...document.querySelectorAll('.pagehead .toolbar > *')].map(e => e.textContent.trim()),
  rows: [...document.querySelectorAll('.table tbody tr')].map(tr => [...tr.querySelectorAll('td')].map(td => td.innerText.replace(/\s+/g, ' ').trim())),
  cards: document.querySelectorAll('.list-cards .item-card').length,
  hasBatch: /批量/.test(document.body.innerText),
  footer: document.querySelector('footer.footer')?.innerText.replace(/\s+/g, ' '),
}));
ok('管理列表渲染', list.h1 === '扩展图标管理' && (list.rows.length + list.cards) >= 1, `rows=${list.rows.length} cards=${list.cards} toolbar=${JSON.stringify(list.toolbar)}`);
ok('管理列表无「批量填端口」', !list.hasBatch);
await shot('list-desktop');

const icons = await page.evaluate(async () => (await (await fetch('/app/customIcon/api/icons?page=1&pageSize=50')).json()));
const row0 = (icons.data || [])[0];
log('api/icons[0]:', JSON.stringify({ id: row0?.id, title: row0?.title, port: row0?.port, url: row0?.url, full_url: row0?.full_url, icon: String(row0?.icon || '').slice(0, 40) }));

// ---------- 3. 新增页 ----------
await page.click('.sactions .btn-primary');
await sleep(600);
const addInfo = await page.evaluate(() => ({
  url: location.pathname,
  labels: [...document.querySelectorAll('.form .field-label')].map(e => e.textContent.trim()),
  switchOn: !!document.querySelector('.switch input[type=checkbox]'),
  switchChecked: document.querySelector('.switch input[type=checkbox]')?.checked,
  customUrl: document.querySelector('#f-full')?.value ?? [...document.querySelectorAll('.field-control')].map(e => e.textContent).find(t => /customIcon\/p\//.test(t)),
  deleteIconBtn: [...document.querySelectorAll('button')].filter(b => b.textContent.trim() === '删除').length,
}));
ok('新增页表单', addInfo.labels.includes('系统图标') && addInfo.switchOn, JSON.stringify(addInfo));
await shot('add-desktop');

// 填一个不存在的服务 → 校验（api/check 真实 CGI 形状）
await page.type('#f-service', 'zz_nonexistent_probe');
await page.type('#f-title', '探针');
await page.type('#f-port', '18765');
await page.type('#f-url', '/probe');
await sleep(300);
const preview = await page.evaluate(async () => {
  const chk = await (await fetch('/app/customIcon/api/check/customIcon.zz_nonexistent_probe')).text();
  const chk2 = await (await fetch('/app/customIcon/api/check/customIcon.dummyweb')).text();
  return {
    full: document.querySelector('#f-full')?.value,
    checkMissing: chk.slice(0, 160),
    checkExisting: chk2.slice(0, 160),
  };
});
log('新增页自定义URL预览:', JSON.stringify(preview));
ok('新增页自定义URL预览联动', preview.full === '/app/customIcon/p/18765/probe', preview.full);
await shot('add-filled');

// ---------- 4. 编辑已有图标：改端口不丢、预览联动、保存后列表更新 ----------
const origPort = String(row0.port || (String(row0.url || '').match(/:(\d+)/) || [])[1] || '');
await page.goto(BASE + 'admin/edit/' + row0.id, { waitUntil: 'networkidle0' });
await sleep(800);
const before = await page.evaluate(() => ({
  service: document.querySelector('#f-service')?.value,
  title: document.querySelector('#f-title')?.value,
  port: document.querySelector('#f-port')?.value,
  url: document.querySelector('#f-url')?.value,
  sysChecked: document.querySelector('.switch input[type=checkbox]')?.checked,
  full: document.querySelector('#f-full')?.value,
}));
ok('编辑页回显（端口/路径/系统图标）', before.port === origPort && before.url === '/' && before.service === 'dummyweb', JSON.stringify(before));
await shot('edit-desktop');

async function setInput(sel, val) {
  await page.focus(sel);
  await page.evaluate(s => { const el = document.querySelector(s); el.value = ''; el.dispatchEvent(new Event('input', { bubbles: true })); }, sel);
  await page.type(sel, val);
  await sleep(250);
}

const newPort = origPort === '18099' ? '18098' : '18099';
await setInput('#f-port', newPort);
const after = await page.evaluate(() => ({
  port: document.querySelector('#f-port')?.value,
  url: document.querySelector('#f-url')?.value,
  full: document.querySelector('#f-full')?.value,
  errs: [...document.querySelectorAll('.field-err')].map(e => e.textContent.trim()).filter(Boolean),
}));
ok('编辑页改端口：访问路径不串、自定义URL联动', after.port === newPort && after.url === '/' && after.full === '/app/customIcon/p/' + newPort + '/', JSON.stringify(after));
await shot('edit-port-changed');

// 保存（SPA 路由跳转，不是整页导航）
await page.click('.form-actions .btn-primary');
await page.waitForFunction(() => location.pathname.endsWith('/admin/'), { timeout: 15000 }).catch(() => null);
await sleep(900);
const afterSave = await page.evaluate(async () => ({
  path: location.pathname,
  rows: [...document.querySelectorAll('.table tbody tr')].map(tr => [...tr.querySelectorAll('td')].map(td => td.innerText.replace(/\s+/g, ' ').trim())),
  errs: [...document.querySelectorAll('.field-err, .form-err')].map(e => e.textContent.trim()).filter(Boolean),
  toast: document.querySelector('.toast')?.textContent?.trim(),
  api: await (await fetch('/app/customIcon/api/icons?page=1&pageSize=50')).json(),
}));
const savedRow = (afterSave.api.data || [])[0] || {};
const savedOk = afterSave.path.endsWith('/admin/') && afterSave.rows.some(r => r.some(c => c === newPort)) && String(savedRow.url).includes(':' + newPort + '/');
ok('保存后回列表且端口已更新', savedOk, JSON.stringify({ path: afterSave.path, errs: afterSave.errs, toast: afterSave.toast, rows: afterSave.rows, saved: { url: savedRow.url, full: savedRow.full_url, port: savedRow.port } }));
await shot('list-after-save');

// 还原端口（期望 CGI 重新拼成 http://${host}:18099/）
await page.goto(BASE + 'admin/edit/' + row0.id, { waitUntil: 'networkidle0' });
await sleep(700);
await setInput('#f-port', '18099');
await page.click('.form-actions .btn-primary');
await page.waitForFunction(() => location.pathname.endsWith('/admin/'), { timeout: 15000 }).catch(() => null);
await sleep(900);
const restored = await page.evaluate(async () => {
  const j = await (await fetch('/app/customIcon/api/icons?page=1&pageSize=50')).json();
  const r = j.data?.[0] || {};
  return { url: r.url, full: r.full_url, port: r.port, path: r.path ?? null, pathname: location.pathname };
});
ok('端口还原为 18099（url 重新拼对）', restored.url === 'http://${host}:18099/' && restored.full === '/app/customIcon/p/18099/' && restored.pathname.endsWith('/admin/'), JSON.stringify(restored));

// ---------- 5. 深链 & 刷新 ----------
await page.goto(BASE + 'admin/', { waitUntil: 'networkidle0' });
await sleep(500);
const deep = await page.evaluate(() => ({ path: location.pathname, rows: document.querySelectorAll('.table tbody tr').length, cards: document.querySelectorAll('.list-cards .item-card').length }));
ok('已登录直接访问 /admin/ 刷新可用', (deep.rows + deep.cards) >= 1, JSON.stringify(deep));
await page.goto(BASE + 'admin/add', { waitUntil: 'networkidle0' });
await sleep(400);
ok('已登录直接访问 /admin/add 可用', await page.$('#f-service') !== null, page.url());

// ---------- 6. 改密码对话框 ----------
await page.goto(BASE + 'admin/', { waitUntil: 'networkidle0' });
await sleep(400);
await page.evaluate(() => [...document.querySelectorAll('.toolbar .btn')].find(b => b.textContent.includes('改密码'))?.click());
await sleep(400);
const pwDlg = await page.evaluate(() => ({ title: document.querySelector('.dialog-title')?.textContent, inputs: document.querySelectorAll('.dialog input[type=password]').length }));
ok('改密码对话框', pwDlg.title === '修改管理密码' && pwDlg.inputs === 3, JSON.stringify(pwDlg));
await page.keyboard.press('Escape');
await sleep(300);

// ---------- 7. 深色模式 ----------
await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'dark' }]);
await sleep(400);
const dark = await page.evaluate(() => ({ bg: getComputedStyle(document.body).backgroundColor, fg: getComputedStyle(document.body).color }));
await shot('list-dark');
await page.goto(BASE + 'admin/edit/' + row0.id, { waitUntil: 'networkidle0' });
await sleep(700);
const darkForm = await page.evaluate(() => ({ bg: getComputedStyle(document.body).backgroundColor, card: getComputedStyle(document.querySelector('.form-card') || document.querySelector('.card') || document.body).backgroundColor }));
await shot('edit-dark');
ok('深色模式生效', dark.bg !== 'rgb(255, 255, 255)' && darkForm.bg !== 'rgb(255, 255, 255)', JSON.stringify({ list: dark, form: darkForm }));
await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'light' }]);

// ---------- 8. 移动端 390x844 ----------
await page.setViewport({ width: 390, height: 844, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
await page.goto(BASE, { waitUntil: 'networkidle0' });
await sleep(600);
const mPortal = await page.evaluate(() => ({
  overflow: document.documentElement.scrollWidth - window.innerWidth,
  cols: getComputedStyle(document.querySelector('.tiles')).gridTemplateColumns.split(' ').length,
  headTop: document.querySelector('.portal-head').getBoundingClientRect().top,
  btnH: document.querySelector('.portal-head button').getBoundingClientRect().height,
  tileW: document.querySelector('.tile')?.getBoundingClientRect().width,
  footer: document.querySelector('footer.footer')?.innerText.replace(/\s+/g, ' '),
}));
ok('移动端门户无横向溢出', mPortal.overflow <= 0, JSON.stringify(mPortal));
await shot('portal-mobile');

await page.goto(BASE + 'admin/', { waitUntil: 'networkidle0' });
await sleep(700);
const mList = await page.evaluate(() => ({
  overflow: document.documentElement.scrollWidth - window.innerWidth,
  cards: document.querySelectorAll('.list-cards .item-card').length,
  table: !!document.querySelector('.table-wrap'),
  searchTop: document.querySelector('.searchbar')?.getBoundingClientRect().top,
  headH: document.querySelector('.pagehead')?.getBoundingClientRect().height,
}));
ok('移动端管理列表转卡片、无横向溢出', mList.cards >= 1 && !mList.table && mList.overflow <= 0, JSON.stringify(mList));
await shot('list-mobile');

await page.goto(BASE + 'admin/edit/' + row0.id, { waitUntil: 'networkidle0' });
await sleep(700);
const mForm = await page.evaluate(() => ({
  overflow: document.documentElement.scrollWidth - window.innerWidth,
  labels: [...document.querySelectorAll('.form .field-label')].length,
  inputW: document.querySelector('#f-port')?.getBoundingClientRect().width,
  switchVisible: !!document.querySelector('.switch')?.getBoundingClientRect().width,
  actionsTop: document.querySelector('.form-actions')?.getBoundingClientRect().top,
  docH: document.documentElement.scrollHeight,
}));
ok('移动端编辑页无横向溢出', mForm.overflow <= 0 && mForm.switchVisible, JSON.stringify(mForm));
await shot('edit-mobile');

// ---------- 9. 错误统计 ----------
const badReal = bad.filter(u => !/favicon\.ico/.test(u));
ok('无 4xx/5xx 请求', badReal.length === 0, badReal.slice(0, 8).join(' | '));
ok('无控制台错误', errors.length === 0, errors.slice(0, 8).join(' | '));

await browser.close();
const failed = results.filter(r => !r.pass);
log(`\n== ${results.length - failed.length}/${results.length} passed ==`);
if (failed.length) { log('FAILED:', failed.map(f => f.name).join('; ')); process.exitCode = 1; }
