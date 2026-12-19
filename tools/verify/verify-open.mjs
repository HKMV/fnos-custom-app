// 验证列表页「打开」入口真的能打开应用，而不是只拼对字符串。
//
// 打开入口是原生 <a href>：当前页导航，ctrl/中键点击由浏览器另开标签页，
// 移动端长按走系统链接菜单，桌面 hover 由 title 显示目标地址。
//
// 覆盖五种情况：
//   1. 内网直连：当前页跳到 <当前主机>:<端口><路径>，并真的加载到应用页面
//   2. 外网中继：当前页跳到 <当前站点>/app/customIcon/p/<端口><路径>，并真的加载到网关页面
//   3. 外部链接：原样打开配置里那条完整 URL
//   4. 没有地址：无 href、标记 aria-disabled，不给出错误地址
//   5. <a> 语义：href/title 正确，ctrl+点击由浏览器另开新标签页
//
// 依赖：Node 18+、puppeteer-core、本机 Chrome/Edge。脚本会自己起一个 8080 的假应用
// （模拟内网直连的目标），并从预览页的接口拦截里塞入四行测试数据，不需要装到 NAS。
//
// 用法：
//   python tools/verify/preview-mock.py 18080
//   PUPPETEER_HOME=~/.cache/preview-tools node tools/verify/verify-open.mjs
//
// 退出码 0 表示全部断言通过。

import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const PUPPETEER_HOME = process.env.PUPPETEER_HOME || '';
const entry = PUPPETEER_HOME
  ? pathToFileURL(path.join(PUPPETEER_HOME, 'node_modules/puppeteer-core/lib/puppeteer/puppeteer-core.js')).href
  : 'puppeteer-core';
const { default: puppeteer } = await import(entry);

const BROWSER_CANDIDATES = [
  process.env.EDGE_PATH,
  'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
  'C:\\Program Files\\Microsoft\\Edge\\Application\\msedge.exe',
  'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
].filter(Boolean);

const executablePath = BROWSER_CANDIDATES.find(p => fs.existsSync(p));
if (!executablePath) {
  console.error('找不到 Chrome/Edge，请用 EDGE_PATH 指定可执行文件');
  process.exit(2);
}

const BASE = process.env.PREVIEW_URL || 'http://127.0.0.1:18080/app/customIcon';
const RELAY_HOST = 'nas.example.fnos.net';
const APP_PORT = 8080;

const results = [];
const check = (name, pass, detail) => results.push({ name, pass: !!pass, detail });

// ---- 假应用：模拟 NAS 上跑在 8080 端口的服务 ----
const appServer = http.createServer((req, res) => {
  const body = '<!doctype html><meta charset="utf-8"><title>DIRECT APP</title>'
    + '<h1 id="direct">DIRECT APP</h1><p>port=' + APP_PORT + '</p><p>path=' + req.url + '</p>';
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
  res.end(body);
});
await new Promise(r => appServer.listen(APP_PORT, '127.0.0.1', r));

// ---- 四行测试数据：内网应用 / 外部链接 / 空地址 ----
const ROWS = [
  { id: 1, title: 'LAN-app', service_name: 'trim.app.a.customIcon.7001', iconBase64: '',
    type: 'url', url: 'http://192.168.10.10:8080/', full_url: '/app/customIcon/p/8080/', url_type: '1', if_admin: 'f' },
  { id: 2, title: 'Ext-app', service_name: 'trim.app.b.customIcon.7002', iconBase64: '',
    type: 'url', url: 'https://ha.example.com/lovelace', full_url: '', url_type: '2', if_admin: 'f' },
  { id: 3, title: 'No-port', service_name: 'trim.app.c.customIcon.7003', iconBase64: '',
    type: 'url', url: '/', full_url: '', url_type: '1', if_admin: 'f' },
];

async function openPage(browser, base) {
  const page = await browser.newPage();
  await page.setViewport({ width: 390, height: 844, isMobile: true, hasTouch: true });
  await page.setRequestInterception(true);
  page.on('request', req => {
    if (req.url().includes('/api/icons')) {
      req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: ROWS, total: ROWS.length }),
      });
    } else {
      req.continue();
    }
  });
  await page.goto(base + '/', { waitUntil: 'networkidle2', timeout: 30000 });
  await new Promise(r => setTimeout(r, 900));
  return page;
}

// 现在是在当前页重定向，不再开新标签页：每次先回到列表页，再点，再读落地 URL 与首屏内容
async function clickOpen(page, base, rowIndex) {
  await page.goto(base + '/', { waitUntil: 'networkidle2', timeout: 30000 });
  await new Promise(r => setTimeout(r, 700));
  const navP = page.waitForNavigation({ waitUntil: 'domcontentloaded', timeout: 8000 }).catch(() => null);
  await page.click(`#app .el-table__body-wrapper tbody tr:nth-child(${rowIndex}) .ci-open`);
  await navP;
  await new Promise(r => setTimeout(r, 600));
  const url = page.url();
  const loaded = await page.evaluate(() => ({
    title: document.title,
    h1: document.querySelector('h1')?.textContent || null,
  })).catch(() => null);
  return { ok: url !== base + '/', url, loaded };
}

const buttons = async page => page.evaluate(() => [...document.querySelectorAll('#app .el-table__body-wrapper tbody tr .ci-open')].map(b => ({
  disabled: b.getAttribute('aria-disabled') === 'true' || !b.getAttribute('href'),
  title: b.title,
  label: b.innerText.trim(),
  tag: b.tagName,
  href: b.getAttribute('href'),
})));

// ---- 1. 内网直连 ----
{
  const browser = await puppeteer.launch({
    executablePath, headless: 'new',
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
  const page = await openPage(browser, BASE);
  const btns = await buttons(page);
  check('[内网] 每行都有打开按钮', btns.length === ROWS.length, JSON.stringify(btns.map(b => b.label)));

  const lan = await clickOpen(page, BASE, 1);
  check('[内网] 点击后当前页直接打开应用（不开新标签页）',
    lan.ok && lan.url === `http://127.0.0.1:${APP_PORT}/` && lan.loaded?.h1 === 'DIRECT APP',
    JSON.stringify({ url: lan.url, loaded: lan.loaded }));

  // ha.example.com 是假域名，导航会落到错误页，所以按"浏览器真的发起了这条导航"来验
  const navUrls = [];
  const onNav = r => {
    if (r.isNavigationRequest()) navUrls.push(r.url());
  };
  page.on('request', onNav);
  const ext = await clickOpen(page, BASE, 2);
  page.off('request', onNav);
  check('[内网] 外部链接原样打开',
    navUrls.includes('https://ha.example.com/lovelace'),
    JSON.stringify({ nav: navUrls, landed: ext.url }));

  check('[内网] 没有地址的行按钮置灰',
    btns[2] && btns[2].disabled === true && btns[2].title.includes('没有可打开'),
    JSON.stringify(btns[2]));

  await browser.close();
}

// ---- 2. 外网中继（http 映射域名，端口非默认） ----
{
  const browser = await puppeteer.launch({
    executablePath, headless: 'new',
    args: ['--no-sandbox', '--disable-dev-shm-usage', `--host-resolver-rules=MAP ${RELAY_HOST} 127.0.0.1`],
  });
  const relayBase = `http://${RELAY_HOST}:18080/app/customIcon`;
  const page = await openPage(browser, relayBase);
  const mode = await page.evaluate(() => document.querySelector('.ci-mode')?.textContent.trim() || null);
  check('[外网] 页脚识别为中继模式', mode === '外网中继', mode);

  const wan = await clickOpen(page, relayBase, 1);
  const expect = `http://${RELAY_HOST}:18080/app/customIcon/p/${APP_PORT}/`;
  check('[外网] 点击后走中继路径并加载到网关页面',
    wan.ok && wan.url === expect && wan.loaded?.h1 === 'PROXIED APP',
    JSON.stringify({ url: wan.url, expect, loaded: wan.loaded }));

  await browser.close();
}

// ---- 3. 真实 FN Connect 形态：https + 443 默认端口 ----
// 需要自签证书：openssl req -x509 -newkey rsa:2048 -nodes -keyout relay-key.pem \
//   -out relay-cert.pem -days 2 -subj "/CN=abc123.fnos.net" -addext "subjectAltName=DNS:abc123.fnos.net"
// 证书缺失或 443 被占用时跳过，不影响其它断言。
{
  const certPath = process.env.RELAY_CERT || '.openbitfun/tmp/relay-cert.pem';
  const keyPath = process.env.RELAY_KEY || '.openbitfun/tmp/relay-key.pem';
  let relay = null;
  if (fs.existsSync(certPath) && fs.existsSync(keyPath)) {
    const https = await import('node:https');
    try {
      relay = https.createServer(
        { key: fs.readFileSync(keyPath), cert: fs.readFileSync(certPath) },
        (req, res) => {
          const up = http.request(
            { host: '127.0.0.1', port: 18080, path: req.url, method: req.method, headers: req.headers },
            r => { res.writeHead(r.statusCode, r.headers); r.pipe(res); },
          );
          up.on('error', () => { res.writeHead(502); res.end('bad gateway'); });
          req.pipe(up);
        },
      );
      await new Promise((resolve, reject) => {
        relay.once('error', reject);
        relay.listen(443, '127.0.0.1', resolve);
      });
    } catch (e) {
      relay = null;
    }
  }

  if (!relay) {
    console.log('SKIP  [中继] https 用例（缺少证书或 443 被占用）');
  } else {
    const browser = await puppeteer.launch({
      executablePath, headless: 'new',
      args: ['--no-sandbox', '--disable-dev-shm-usage',
        `--host-resolver-rules=MAP ${RELAY_HOST} 127.0.0.1`, '--ignore-certificate-errors'],
    });
    const secBase = `https://${RELAY_HOST}/app/customIcon`;
    const page = await openPage(browser, secBase);
    const origin = await page.evaluate(() => location.origin);
    const wan = await clickOpen(page, secBase, 1);
    const expect = `https://${RELAY_HOST}/app/customIcon/p/${APP_PORT}/`;
    check('[中继] https + 默认端口拼出 https://<fnid>.fnos.net/app/customIcon/p/<端口>/',
      origin === `https://${RELAY_HOST}` && wan.ok && wan.url === expect && wan.loaded?.h1 === 'PROXIED APP',
      JSON.stringify({ origin, url: wan.url, expect }));
    await browser.close();
    relay.close();
  }
}

// ---- 4. 打开入口是原生 <a href>：长按/中键/状态栏地址都交给浏览器 ----
{
  const browser = await puppeteer.launch({
    executablePath, headless: 'new',
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
  const page = await openPage(browser, BASE);
  const btns = await buttons(page);

  check('[a 标签] 打开入口是 <a> 而不是 button', btns.length === ROWS.length && btns.every(b => b.tag === 'A'),
    JSON.stringify(btns.map(b => b.tag)));
  check('[a 标签] 内网行 href = 当前主机:端口+路径',
    btns[0] && btns[0].href === `http://127.0.0.1:${APP_PORT}/`,
    String(btns[0] && btns[0].href));
  check('[a 标签] 外部链接行 href 为完整 URL',
    btns[1] && btns[1].href === 'https://ha.example.com/lovelace',
    String(btns[1] && btns[1].href));
  check('[a 标签] 没有地址的行无 href 且标记 aria-disabled',
    btns[2] && btns[2].href === null && btns[2].disabled === true,
    JSON.stringify(btns[2]));
  check('[a 标签] title 提示「在当前页打开」+ 地址',
    btns[0] && btns[0].title.includes('在当前页打开') && btns[0].title.includes(`:${APP_PORT}/`),
    String(btns[0] && btns[0].title));

  // 中键 / ctrl+点击 应走浏览器原生"新标签页"，这里只验 ctrl+点击确实另开了一个页面
  const targetP = new Promise(resolve => {
    const h = t => {
      if (t.type() === 'page') {
        browser.off('targetcreated', h);
        resolve(t);
      }
    };
    browser.on('targetcreated', h);
    setTimeout(() => resolve(null), 5000);
  });
  await page.keyboard.down('Control');
  await page.click('#app .el-table__body-wrapper tbody tr:nth-child(1) .ci-open');
  await page.keyboard.up('Control');
  const target = await targetP;
  check('[a 标签] ctrl+点击由浏览器另开新标签页（原生行为保留）',
    !!target && target.url() === `http://127.0.0.1:${APP_PORT}/`,
    target ? target.url() : 'no new target');

  await browser.close();
}

appServer.close();

const failed = results.filter(r => !r.pass);
console.log(results.map(r => `${r.pass ? 'PASS' : 'FAIL'}  ${r.name}  —  ${r.detail ?? ''}`).join('\n'));
console.log(`\n合计 ${results.length} 条，通过 ${results.length - failed.length}，失败 ${failed.length}`);
process.exit(failed.length ? 1 : 0);
