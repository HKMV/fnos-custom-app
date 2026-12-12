// 界面覆盖层（app/ui/overlay/）的多视口断言：无横向溢出、卡片化生效、页脚替换、空态、深色。
//
// 依赖：Node 18+、puppeteer-core、本机 Chrome/Edge。它不是打包依赖，只是改界面时的自检。
//
// 用法：
//   python tools/preview-mock.py 18080                       # 另开一个窗口起预览
//   PUPPETEER_HOME=~/.cache/preview-tools node tools/verify-ui.mjs
//
//   PUPPETEER_HOME  含 node_modules/puppeteer-core 的目录（npm i puppeteer-core）
//   EDGE_PATH       浏览器可执行文件，不填则从常见路径里挑
//   PREVIEW_URL     默认 http://127.0.0.1:18080/app/customIcon
//   SHOT_DIR        截图输出目录，默认 ./.openbitfun/tmp/shots
//
// 退出码 0 表示全部断言通过。

import fs from 'node:fs';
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
  'C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe',
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
].filter(Boolean);

const executablePath = BROWSER_CANDIDATES.find(p => fs.existsSync(p));
if (!executablePath) {
  console.error('找不到 Chrome/Edge，请用 EDGE_PATH 指定可执行文件');
  process.exit(2);
}

const BASE = process.env.PREVIEW_URL || 'http://127.0.0.1:18080/app/customIcon';
const outDir = process.env.SHOT_DIR || '.openbitfun/tmp/shots';
fs.mkdirSync(outDir, { recursive: true });

const results = [];
const check = (name, pass, detail) => results.push({ name, pass: !!pass, detail });

const browser = await puppeteer.launch({
  executablePath,
  headless: 'new',
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--force-device-scale-factor=1'],
});

async function open(route, vp, opts = {}) {
  const page = await browser.newPage();
  await page.setViewport({
    width: vp.width, height: vp.height, deviceScaleFactor: 1,
    isMobile: vp.width < 500, hasTouch: vp.width < 500,
  });
  if (opts.dark) await page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: 'dark' }]);
  if (opts.empty) {
    await page.setRequestInterception(true);
    page.on('request', req => {
      if (req.url().includes('/api/icons')) {
        req.respond({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [], total: 0 }) });
      } else {
        req.continue();
      }
    });
  }
  await page.goto(BASE + route, { waitUntil: 'networkidle2', timeout: 30000 });
  await new Promise(r => setTimeout(r, 900));
  return page;
}

async function metrics(page) {
  return page.evaluate(() => {
    const de = document.documentElement;
    const wide = [];
    document.querySelectorAll('body *').forEach(el => {
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.right > de.clientWidth + 2) {
        wide.push(el.tagName.toLowerCase() + '.' + (el.className || '').toString().slice(0, 40));
      }
    });
    const firstRow = document.querySelector('#app .el-table__body tbody tr');
    const btns = firstRow ? [...firstRow.querySelectorAll('.el-button')].map(b => {
      const r = b.getBoundingClientRect();
      return { t: b.textContent.trim(), w: Math.round(r.width), h: Math.round(r.height), x: Math.round(r.x) };
    }) : [];
    const card = firstRow;
    const header = document.querySelector('#app .el-table__header-wrapper');
    const footer = document.getElementById('ci-footer');
    const copyright = document.querySelector('#app .copyright-container');
    return {
      overflowX: de.scrollWidth - de.clientWidth,
      wideCount: wide.length,
      wideSample: wide.slice(0, 5),
      rows: document.querySelectorAll('#app .el-table__body tbody tr').length,
      cardDisplay: card ? getComputedStyle(card).display : null,
      headerHidden: header ? getComputedStyle(header).display : null,
      btns,
      footer: footer ? footer.textContent.replace(/\s+/g, ' ').trim() : null,
      copyright: copyright ? getComputedStyle(copyright).display : null,
      emptyText: document.querySelector('#app .el-table__empty-text')?.textContent?.trim() || null,
      docHeight: document.body.scrollHeight,
    };
  });
}

// ---- 1. 四档视口的列表页 ----
for (const vp of [
  { n: 'desktop', w: 1440, h: 900 },
  { n: 'tablet', w: 820, h: 1024 },
  { n: 'mobile', w: 390, h: 844 },
  { n: 'narrow', w: 320, h: 640 },
]) {
  const page = await open('/', { width: vp.w, height: vp.h });
  const m = await metrics(page);
  check(`[${vp.n}] 无横向溢出`, m.overflowX <= 0, `overflowX=${m.overflowX} wide=${m.wideCount} ${JSON.stringify(m.wideSample)}`);
  check(`[${vp.n}] 页脚已换成一行来源`, !!m.footer && m.footer.includes('FNOSP/App.Bin.customIcon'), m.footer);
  check(`[${vp.n}] 原版权块已隐藏`, m.copyright === 'none', `display=${m.copyright}`);

  const opens = await page.evaluate(() => {
    const rows = [...document.querySelectorAll('.el-table__body-wrapper tbody tr')];
    const btns = rows.map(tr => tr.querySelector('.ci-open'));
    const first = btns.find(Boolean);
    return {
      rows: rows.length,
      btns: btns.filter(Boolean).length,
      title: first ? first.title : null,
      disabled: btns.filter(b => b && (b.getAttribute('aria-disabled') === 'true' || !b.getAttribute('href'))).length,
      label: first ? first.innerText.trim() : null,
      h: first ? Math.round(first.getBoundingClientRect().height) : 0,
      w: first ? Math.round(first.getBoundingClientRect().width) : 0,
    };
  });
  check(`[${vp.n}] 每行都有打开入口`, opens.rows > 0 && opens.btns === opens.rows && opens.disabled === 0, JSON.stringify(opens));
  if (vp.n === 'mobile') {
    check('[内网] 打开地址直连端口', !!opens.title && opens.title.includes('127.0.0.1:8080'), opens.title);
    check('[内网] 打开按钮是可点文字按钮', opens.label === '打开' && opens.h >= 38, `${opens.label} ${opens.h}x${opens.w}`);
  }
  if (vp.w <= 900) {
    check(`[${vp.n}] 表格切成卡片`, m.cardDisplay === 'grid' && m.headerHidden === 'none', `tr=${m.cardDisplay} header=${m.headerHidden}`);
    check(`[${vp.n}] 操作按钮顺序与触控尺寸`,
      m.btns.length === 2 && m.btns[0].t === '编辑' && m.btns[0].x < m.btns[1].x && m.btns[0].h >= 38,
      JSON.stringify(m.btns));

    const fits = await page.evaluate(() => {
      const tr = document.querySelector('.el-table__body-wrapper tbody tr');
      const img = tr.querySelector('td:nth-child(3) img');
      const card = tr.getBoundingClientRect();
      const ir = img.getBoundingClientRect();
      const btns = [...tr.querySelectorAll('td:nth-child(8) .el-button, td:nth-child(8) .ci-open')];
      const over = btns.filter(b => {
        const r = b.getBoundingClientRect();
        return r.right > card.right + 1 || r.left < card.left - 1;
      });
      return {
        imgW: Math.round(ir.width),
        imgInside: ir.right <= card.right + 1 && ir.left >= card.left - 1,
        overBtns: over.map(b => b.textContent.trim()),
        btnW: btns.map(b => Math.round(b.getBoundingClientRect().width)),
      };
    });
    check(`[${vp.n}] 图标完整且按钮不溢出卡片`,
      fits.imgInside && fits.imgW >= 44 && fits.overBtns.length === 0, JSON.stringify(fits));

    const filter = await page.evaluate(() => {
      const wrap = document.querySelector('#app .search-container');
      const input = wrap.querySelector('.el-input__wrapper');
      const buttons = [...wrap.querySelectorAll('.el-button')];
      const rgb = el => getComputedStyle(el).backgroundColor;
      return {
        h: Math.round(wrap.getBoundingClientRect().height),
        inputH: Math.round(input.getBoundingClientRect().height),
        btnH: Math.min(...buttons.map(b => Math.round(b.getBoundingClientRect().height))),
        btnBg: buttons.map(b => [b.textContent.trim(), rgb(b), getComputedStyle(b).color]),
      };
    });
    check(`[${vp.n}] 筛选区输入框可触控且不超高`, filter.inputH >= 36 && filter.btnH >= 38 && filter.h <= 240,
      JSON.stringify(filter));
    check(`[${vp.n}] 筛选区搜索降为浅色，实心主按钮只留新增`, (() => {
      const add = filter.btnBg.find(b => b[0].includes('新增'));
      const search = filter.btnBg.find(b => b[0].includes('搜索'));
      return !!add && !!search && add[1] !== search[1];
    })(), JSON.stringify(filter.btnBg));
  } else {
    check(`[${vp.n}] 保留表格布局`, m.headerHidden !== 'none', `header=${m.headerHidden}`);
    const fit = await page.evaluate(() => {
      const cell = document.querySelector('.el-table__body-wrapper td:nth-child(8) .cell');
      const btns = [...cell.querySelectorAll('.el-button, .ci-open')];
      const c = cell.getBoundingClientRect();
      const r = btns.map(b => b.getBoundingClientRect());
      return {
        cellW: Math.round(c.width),
        sumW: Math.round(r.reduce((a, b) => a + b.width, 0)),
        overflow: r.some(x => x.right > c.right + 1 || x.left < c.left - 1),
        n: btns.length,
      };
    });
    check(`[${vp.n}] 操作按钮不溢出单元格`, !fit.overflow && fit.n === 3, JSON.stringify(fit));
  }
  await page.screenshot({ path: `${outDir}/v-${vp.n}.png`, fullPage: true });
  await page.close();
}

// ---- 2. 空列表 ----
{
  const page = await open('/', { width: 390, height: 844 }, { empty: true });
  const m = await metrics(page);
  check('[空态] 无横向溢出', m.overflowX <= 0, `overflowX=${m.overflowX}`);
  check('[空态] 空提示可见', !!m.emptyText, m.emptyText);
  await page.screenshot({ path: `${outDir}/v-empty.png`, fullPage: true });
  await page.close();
}

// ---- 3. 表单页 ----
for (const vp of [
  { n: 'edit-desktop', w: 1440, h: 900 },
  { n: 'edit-mobile', w: 390, h: 844 },
]) {
  const page = await open('/edit/1', { width: vp.w, height: vp.h });
  const m = await metrics(page);
  check(`[${vp.n}] 无横向溢出`, m.overflowX <= 0, `overflowX=${m.overflowX} ${JSON.stringify(m.wideSample)}`);
  if (vp.w <= 900) {
    const size = await page.evaluate(() => {
      const input = document.querySelector('#app .icon-form-container .el-input');
      const card = document.querySelector('#app .icon-form-container .form-container');
      return {
        inputW: Math.round(input.getBoundingClientRect().width),
        cardW: Math.round(card.getBoundingClientRect().width),
      };
    });
    check(`[${vp.n}] 标签置顶且输入框满宽`, size.inputW >= size.cardW - 40, JSON.stringify(size));

    const icon = await page.evaluate(() => {
      const img = document.querySelector('#app .icon-form-container .preview-image');
      const btn = document.querySelector('#app .icon-form-container .preview-actions .el-button');
      const row = document.querySelector('#app .icon-form-container .image-preview');
      if (!img || !btn || !row) return null;
      const i = img.getBoundingClientRect(), b = btn.getBoundingClientRect(), r = row.getBoundingClientRect();
      const cs = getComputedStyle(btn);
      return {
        btnW: Math.round(b.width),
        btnH: Math.round(b.height),
        round: cs.borderRadius,
        label: btn.innerText.trim(),
        // 角标：与预览图重叠、且整体没把容器撑高
        overlaps: b.left < i.right && b.top < i.bottom,
        rowH: Math.round(r.height),
        imgH: Math.round(i.height),
      };
    });
    check(`[${vp.n}] 删除按钮收成图标角标`,
      icon && icon.btnW <= 34 && icon.label === '' && icon.overlaps && icon.rowH <= icon.imgH + 2,
      JSON.stringify(icon));

    const sticky = await page.evaluate(async () => {
      const row = document.querySelector('#app .icon-form-container .el-form-item:last-child');
      const pos = getComputedStyle(row).position;
      window.scrollTo(0, 0);
      await new Promise(r => setTimeout(r, 200));
      const r = row.getBoundingClientRect();
      return { pos, top: Math.round(r.top), bottom: Math.round(r.bottom), vh: innerHeight, docH: document.body.scrollHeight };
    });
    // 表单比视口高时，保存行应被吸到视口底部，不滚到底也能点到
    check(`[${vp.n}] 保存按钮未滚动即可见`, sticky.pos === 'sticky' && sticky.bottom <= sticky.vh + 1,
      JSON.stringify(sticky));
  }
  await page.screenshot({ path: `${outDir}/v-${vp.n}.png`, fullPage: true });
  await page.close();
}

// ---- 4. 深色模式 ----
{
  const page = await open('/', { width: 390, height: 844 }, { dark: true });
  const m = await metrics(page);
  const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  check('[深色] 背景已切换', bg !== 'rgb(255, 255, 255)' && bg !== 'rgba(0, 0, 0, 0)', bg);
  check('[深色] 无横向溢出', m.overflowX <= 0, `overflowX=${m.overflowX}`);
  await page.screenshot({ path: `${outDir}/v-dark.png`, fullPage: true });
  await page.close();
}

// ---- 5. 外网中继模式（不同 hostname → 不同打开地址） ----
{
  const relay = await puppeteer.launch({
    executablePath,
    headless: 'new',
    args: ['--no-sandbox', '--host-resolver-rules=MAP nas.example.fnos.net 127.0.0.1'],
  });
  const page = await relay.newPage();
  await page.setViewport({ width: 390, height: 844, isMobile: true, hasTouch: true });
  await page.goto('http://nas.example.fnos.net:18080/app/customIcon/', { waitUntil: 'networkidle2', timeout: 30000 });
  await new Promise(r => setTimeout(r, 900));
  const m = await page.evaluate(() => {
    const b = document.querySelector('.ci-open');
    const mode = document.querySelector('.ci-mode');
    return { title: b ? b.title : null, mode: mode ? mode.textContent.trim() : null };
  });
  check('[外网中继] 识别为中继模式', m.mode === '外网中继', m.mode);
  check('[外网中继] 打开走 /app/customIcon/p/ 中继路径',
    !!m.title && m.title.includes('/app/customIcon/p/') && !m.title.includes(':8080'), m.title);
  await page.screenshot({ path: `${outDir}/v-wan.png`, fullPage: true });
  await relay.close();
}

await browser.close();

const failed = results.filter(r => !r.pass);
console.log(results.map(r => `${r.pass ? 'PASS' : 'FAIL'}  ${r.name}  —  ${r.detail ?? ''}`).join('\n'));
console.log(`\n合计 ${results.length} 条，通过 ${results.length - failed.length}，失败 ${failed.length}`);
process.exit(failed.length ? 1 : 0);
