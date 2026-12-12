/* =============================================================================
 * customIcon 界面优化层的结构增强（与 ui.css 配套，注入到 head 结束标签之前）
 *
 * 只做四件事，全部是幂等的、可重复执行：
 *   1. 从表头把列名写到每个单元格的 data-label 上，供窄屏卡片的 ::before 使用
 *   2. 给空单元格打 data-empty，窄屏不显示空的「自定义URL」之类占位行
 *   3. 每行补一个「打开」入口：内网直连端口，外网走 FN Connect 中继路径
 *   4. 补齐移动端 meta（viewport-fit / theme-color）
 *
 * 不碰 Vue 的数据与事件，因此不会影响任何业务行为。
 * ========================================================================== */
(function () {
  "use strict";

  var MOBILE_MQ = "(max-width: 900px)";

  function headerLabels() {
    var ths = document.querySelectorAll(".el-table__header-wrapper th");
    var out = [];
    for (var i = 0; i < ths.length; i++) {
      out.push((ths[i].textContent || "").trim());
    }
    return out;
  }

  function isBlankCell(td) {
    if (td.querySelector("img, svg, .el-tag, button, a, input")) return false;
    return (td.textContent || "").trim() === "";
  }

  function annotate() {
    var labels = headerLabels();
    if (!labels.length) return;

    var rows = document.querySelectorAll(".el-table__body-wrapper tbody tr");
    for (var r = 0; r < rows.length; r++) {
      var cells = rows[r].children;
      for (var c = 0; c < cells.length; c++) {
        var td = cells[c];
        var label = labels[c] || "";
        // 空值行会少渲染一格，导致后面的列名整体错位；操作列按按钮组认最稳
        if (td.querySelector(".el-button-group")) label = "操作";
        if (label && td.getAttribute("data-label") !== label) {
          td.setAttribute("data-label", label);
        }
        var blank = isBlankCell(td) ? "1" : "";
        if ((td.getAttribute("data-empty") || "") !== blank) {
          if (blank) {
            td.setAttribute("data-empty", "1");
          } else {
            td.removeAttribute("data-empty");
          }
        }
      }
    }
  }

  // 表格重绘（翻页、搜索、增删）后重新标注，rAF 合并同一帧内的多次触发
  var scheduled = false;
  function schedule() {
    if (scheduled) return;
    scheduled = true;
    requestAnimationFrame(function () {
      scheduled = false;
      annotate();
      decorateOpen();
    });
  }

  /* ---------------------------- 直接打开应用 ------------------------------ */

  // 当前是怎么打开这个管理页的：内网 IP / .local 直连，还是 FN Connect 中继域名
  var MODE = (function () {
    var h = (location.hostname || "").toLowerCase();
    if (!h || h === "localhost" || h === "127.0.0.1" || h === "::1" || /\.local$/.test(h)) return "lan";
    if (/^\d{1,3}(\.\d{1,3}){3}$/.test(h)) {
      return /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(h) ? "lan" : "wan";
    }
    return "wan";
  })();

  function cellText(tr, label) {
    var td = tr.querySelector('td[data-label="' + label + '"]');
    return td ? (td.textContent || "").trim() : "";
  }

  /* 表格里只显示解析后的端口和路径，外部链接的原始 URL 在 DOM 里拿不到，
     所以额外拉一次列表接口，按图标名称建索引，拿真实的 url / full_url。 */
  var rowIndex = { at: 0, map: null };
  var rowPending = null;

  function apiUrl() {
    var base = document.baseURI || location.href;
    return base.replace(/[^\/]*$/, "") + "api/icons?page=1&pageSize=500";
  }

  function loadRows(done) {
    if (rowIndex.map && Date.now() - rowIndex.at < 5000) return done(rowIndex.map);
    if (rowPending) return rowPending.push(done);
    rowPending = [done];
    var xhr = new XMLHttpRequest();
    xhr.open("GET", apiUrl(), true);
    xhr.withCredentials = true;
    var finish = function (map) {
      var queue = rowPending || [];
      rowPending = null;
      for (var i = 0; i < queue.length; i++) queue[i](map);
    };
    xhr.onload = function () {
      var map = null;
      try {
        var json = JSON.parse(xhr.responseText);
        map = {};
        (json.data || []).forEach(function (r) {
          if (r && r.title) map[r.title] = r;
        });
      } catch (e) {
        map = null;
      }
      if (map) rowIndex = { at: Date.now(), map: map };
      finish(map);
    };
    xhr.onerror = function () { finish(null); };
    xhr.send();
  }

  // 从存下来的 url 拆出端口和路径，跟页面自己的解析规则一致
  function parseUrl(raw) {
    var t = String(raw || "");
    var m = t.match(/^https?:\/\/[^\/:]+:(\d+)(\/.*)?$/);
    if (m) return { port: m[1], path: m[2] || "/" };
    m = t.match(/^:?\/{0,2}.*\/p\/(\d+)(\/.*)?$/);
    if (m) return { port: m[1], path: m[2] || "/" };
    return null;
  }

  function buildTarget(row) {
    var raw = String(row.url || "").trim();
    var parsed = parseUrl(raw);

    if (!parsed) {
      // 没有端口：完整外链就原样打开，否则退回自定义URL
      if (/^https?:\/\//i.test(raw)) return raw;
      return row.full_url ? new URL(row.full_url, location.origin).href : "";
    }

    var tail = parsed.path && parsed.path !== "/" ? parsed.path : "/";
    if (MODE === "lan") {
      // 内网：直连端口，少走一层网关
      return location.protocol + "//" + location.hostname + ":" + parsed.port + tail;
    }
    // 外网：必须走 FN Connect 中继路径
    var rel = row.full_url || "/app/customIcon/p/" + parsed.port + tail;
    return new URL(rel, location.origin).href;
  }

  // 接口没拿到数据时的兜底：只认数字端口，避免把「默认端口」拼进地址
  function targetFromDom(tr) {
    var port = cellText(tr, "端口号");
    var path = cellText(tr, "访问路径");
    var full = cellText(tr, "自定义URL");
    if (full && full.indexOf("编辑") === -1) {
      return new URL(full, location.origin).href;
    }
    if (!/^\d+$/.test(port)) return "";
    var tail = path && path !== "/" ? path : "/";
    if (MODE === "lan") return location.protocol + "//" + location.hostname + ":" + port + tail;
    return new URL("/app/customIcon/p/" + port + tail, location.origin).href;
  }

  function targetFor(tr, map) {
    var title = cellText(tr, "图标名称");
    var row = map && title ? map[title] : null;
    var url = row ? buildTarget(row) : targetFromDom(tr);
    return url || "";
  }

  var OPEN_CLASS = "ci-open";
  var OPEN_ICON =
    '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 4h6v6M20 4l-8.5 8.5M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

  // 原生 <a href>：当前页导航、ctrl/中键点击、移动端长按菜单、状态栏预览地址都由浏览器负责
  function openTipText(url) {
    return url ? "在当前页打开：" + url : "没有可打开的地址";
  }

  function decorateOpen() {
    var rows = document.querySelectorAll(".el-table__body-wrapper tbody tr");
    if (!rows.length) return;
    loadRows(function (map) {
      paintOpen(map);
    });
  }

  function paintOpen(map) {
    var rows = document.querySelectorAll(".el-table__body-wrapper tbody tr");
    for (var i = 0; i < rows.length; i++) {
      var tr = rows[i];
      // 操作列固定在最后；空值行会少一个单元格，按 data-label 找会错位
      var opCell = tr.lastElementChild;
      if (!opCell || !opCell.querySelector(".el-button-group")) {
        var cells = tr.children;
        for (var j = cells.length - 1; j >= 0; j--) {
          if (cells[j].querySelector && cells[j].querySelector(".el-button-group")) {
            opCell = cells[j];
            break;
          }
        }
      }
      if (!opCell) continue;
      var host = opCell.querySelector(".el-button-group") || opCell.querySelector(".cell") || opCell;
      var url = targetFor(tr, map);
      var exist = host.querySelector("." + OPEN_CLASS);

      if (exist) {
        if (exist.__ciUrl !== url) {
          exist.__ciUrl = url;
          exist.title = openTipText(url);
          if (url) {
            exist.setAttribute("href", url);
            exist.removeAttribute("aria-disabled");
          } else {
            exist.removeAttribute("href");
            exist.setAttribute("aria-disabled", "true");
          }
        }
        continue;
      }

      var btn = document.createElement("a");
      btn.className = OPEN_CLASS;
      btn.__ciUrl = url;
      btn.title = openTipText(url);
      if (url) {
        btn.setAttribute("href", url);
      } else {
        btn.setAttribute("aria-disabled", "true");
      }
      btn.setAttribute("aria-label", "打开应用（当前页）");
      btn.innerHTML = OPEN_ICON + "<span>打开</span>";
      host.insertBefore(btn, host.firstChild);
    }
  }

  function ensureMeta(name, content, attr) {
    var key = attr || "name";
    var el = document.head.querySelector("meta[" + key + '="' + name + '"]');
    if (!el) {
      el = document.createElement("meta");
      el.setAttribute(key, name);
      document.head.appendChild(el);
    }
    return el;
  }

  // 原来那坨版权 + 致谢（样式里已隐藏），这里换成一行来源
  var FOOTER_ID = "ci-footer";

  function ensureFooter() {
    if (document.getElementById(FOOTER_ID)) return;
    var footer = document.createElement("footer");
    footer.id = FOOTER_ID;
    footer.className = "ci-footer";
    footer.innerHTML =
      '<span>扩展图标管理</span>' +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span>基于 <a href="https://github.com/FNOSP/App.Bin.customIcon" target="_blank" ' +
      'rel="noopener noreferrer">FNOSP/App.Bin.customIcon</a> 优化</span>' +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span class="ci-mode" title="当前访问方式：' + location.origin + '">' +
      (MODE === "lan" ? "内网直连" : "外网中继") +
      "</span>";
    document.body.appendChild(footer);
  }

  function patchViewport() {
    var vp = ensureMeta("viewport", "");
    var content = vp.getAttribute("content") || "width=device-width, initial-scale=1.0";
    if (content.indexOf("viewport-fit") === -1) {
      vp.setAttribute("content", content + ", viewport-fit=cover");
    }
    var theme = ensureMeta("theme-color", "");
    if (!theme.getAttribute("content")) {
      theme.setAttribute("content", "#f4f6fa");
    }
    ensureMeta("format-detection", "telephone=no");
  }

  function watch() {
    if (typeof MutationObserver === "undefined") return;
    var root = document.getElementById("app");
    if (!root) return;
    var observer = new MutationObserver(function (records) {
      for (var i = 0; i < records.length; i++) {
        var target = records[i].target;
        if (!target || !target.closest) continue;
        if (target.closest(".el-table")) {
          schedule();
          return;
        }
      }
    });
    observer.observe(root, { childList: true, subtree: true, characterData: true });
  }

  function boot() {
    patchViewport();
    ensureFooter();
    annotate();
    decorateOpen();
    watch();
    // 首屏之后表格可能还有一次布局重排，补两枪便宜且无副作用
    setTimeout(schedule, 120);
    setTimeout(schedule, 600);
    setTimeout(ensureFooter, 600);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }

  // 窄屏 ↔ 宽屏切换时（旋转屏幕）也重新标注一次
  if (window.matchMedia) {
    var mq = window.matchMedia(MOBILE_MQ);
    var onChange = function () { schedule(); };
    if (mq.addEventListener) mq.addEventListener("change", onChange);
    else if (mq.addListener) mq.addListener(onChange);
  }
})();
