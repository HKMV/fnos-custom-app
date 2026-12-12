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
  var FOOTER_VER_ID = "ci-footer-ver";

  function ensureFooter() {
    if (document.getElementById(FOOTER_ID)) return;
    var footer = document.createElement("footer");
    footer.id = FOOTER_ID;
    footer.className = "ci-footer";
    footer.innerHTML =
      '<span class="ci-footer-title">扩展图标管理</span>' +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span><a class="ci-footer-repo" href="https://github.com/HKMV/fnos-custom-app" target="_blank" ' +
      'rel="noopener noreferrer">HKMV/fnos-custom-app</a></span>' +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span>基于 <a href="https://github.com/FNOSP/App.Bin.customIcon" target="_blank" ' +
      'rel="noopener noreferrer">FNOSP/App.Bin.customIcon</a> 优化</span>' +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span class="ci-mode" title="当前访问方式：' + location.origin + '">' +
      (MODE === "lan" ? "内网直连" : "外网中继") +
      "</span>" +
      '<span class="ci-footer-sep" aria-hidden="true">·</span>' +
      '<span class="ci-footer-ver" id="' + FOOTER_VER_ID + '" title="当前安装的版本"></span>';
    document.body.appendChild(footer);
    fillVersion();
  }

  // 版本号只在网关二进制里有一份真源：从 /__portal/state 拿，拿不到就不显示
  // （老版本网关没有这个字段，硬编码一份迟早对不上）
  function fillVersion() {
    var el = document.getElementById(FOOTER_VER_ID);
    if (!el) return;
    var base = document.baseURI || location.href;
    fetch(new URL("__portal/state", base).href, { credentials: "same-origin" })
      .then(function (r) { return r.json(); })
      .then(function (j) {
        var v = j && j.version;
        if (!v) return;
        el.textContent = "v" + String(v).replace(/-gateway$/, "");
      })
      .catch(function () {});
  }

  /* ---------------------------- 返回入口层 ------------------------------ */

  var BACK_ID = "ci-back";

  // 管理界面就在门户目录下：回到同一目录即入口层。
  // 首页永远是门户（登录了也是），所以不用再带参数。
  function portalHref() {
    return (document.baseURI || location.href)
      .replace(/[?#].*$/, "")
      .replace(/[^\/]*$/, "");
  }

  // 只在列表页出现（页面里有 .el-table），做成内联按钮放在表格上方，
  // 和编辑页那个「返回列表」一个位置关系；编辑页/其它页面不留任何悬浮物。
  function ensureBack() {
    var table = document.querySelector(".el-table");
    var bar = document.querySelector(".ci-backbar");

    if (!table) {
      if (bar && bar.parentNode) bar.parentNode.removeChild(bar);
      return;
    }
    if (bar) {
      var linked = bar.querySelector("#" + BACK_ID);
      if (linked) linked.setAttribute("href", portalHref());
      return;
    }

    // 列表页是「搜索工具条 → 表格 → 分页」平铺在同一个容器里，
    // 插到容器第一个位置，别夹在工具条和表格中间
    var host = table.parentNode;
    if (!host || host === document.body) return;
    var anchor = host.firstElementChild || table;

    var wrap = document.createElement("div");
    wrap.className = "ci-backbar";

    // 跟编辑页一样：左边标题、右边按钮，一行搞定，别孤零零一个按钮挂在顶上
    var h = document.createElement("div");
    h.className = "ci-pagehead-title";
    h.textContent = "扩展图标管理";

    var right = document.createElement("div");
    right.className = "ci-pagehead-actions";

    var bulk = document.createElement("button");
    bulk.id = "ci-bulk-port";
    bulk.type = "button";
    bulk.className = "ci-bulk-btn";
    bulk.textContent = "批量填端口";
    bulk.setAttribute("title", "升级后端口丢了的话，粘贴一份「名字:端口」对照表，一次填回去");
    bulk.addEventListener("click", bulkFillPorts);
    right.appendChild(bulk);

    var a = document.createElement("a");
    a.id = BACK_ID;
    a.className = "ci-back";
    a.setAttribute("href", portalHref());
    a.setAttribute("title", "回到应用入口");
    a.setAttribute("aria-label", "回到应用入口");
    a.innerHTML =
      '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 6l-6 6 6 6" fill="none" ' +
      'stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>' +
      "<span>返回入口</span>";
    right.appendChild(a);

    wrap.appendChild(h);
    wrap.appendChild(right);
    host.insertBefore(wrap, anchor);
  }

  // 从一条记录的 url 里取出「访问路径」（端口和路径分开存，界面上的语义就是这两个）
  function pathOf(u) {
    var s = String(u || "");
    var m = s.match(/^https?:\/\/[^\/:]+:\d+(\/.*)?$/);
    if (m) return m[1] || "/";
    if (s.charAt(0) === "/") return s;
    return "/";
  }

  // 升级把登记表重置后，条目还在但端口没了。逐条点编辑太慢，
  // 这里支持粘贴「名字:端口」，名字按 服务名尾段 / 标题 匹配。
  function bulkFillPorts() {
    var raw = window.prompt(
      "每行一条「名字:端口」，名字可以写服务名最后一段或图标标题（不区分大小写）：\n\n" +
        "例如：\n" +
        "magpie:3430\n" +
        "uzn:666",
      ""
    );
    if (!raw) return;

    var pairs = [];
    raw.split(/[\n,;、]+/).forEach(function (line) {
      var m = String(line)
        .trim()
        .match(/^(.+?)[\s:=：]+(\d{1,5})$/);
      if (m) pairs.push({ key: m[1].trim().toLowerCase().replace(/\s+/g, ""), port: m[2] });
    });
    if (!pairs.length) {
      window.alert("没解析出「名字:端口」，每行要像 magpie:3430 这样");
      return;
    }

    fetch(new URL("api/icons?page=1&pageSize=500", document.baseURI).href, {
      credentials: "same-origin",
    })
      .then(function (r) {
        return r.json();
      })
      .then(function (j) {
        var rows = (j && j.data) || [];
        var jobs = [];
        var missed = [];
        pairs.forEach(function (p) {
          var hit = null;
          for (var i = 0; i < rows.length; i++) {
            var r = rows[i];
            var seg = String(r.service_name || "")
              .toLowerCase()
              .split(".")
              .pop();
            var title = String(r.title || "")
              .toLowerCase()
              .replace(/\s+/g, "");
            var svc = String(r.service_name || "")
              .toLowerCase()
              .replace(/\s+/g, "");
            if (seg === p.key || title === p.key || svc === p.key) {
              hit = r;
              break;
            }
          }
          if (!hit) {
            // 退一步：子串互含（workbuddy vs workbody2api 这种写法差异救不了，交给用户改）
            for (var k = 0; k < rows.length; k++) {
              var t = String(rows[k].title || "").toLowerCase() + String(rows[k].service_name || "").toLowerCase();
              if (p.key.length >= 3 && t.indexOf(p.key) >= 0) {
                hit = rows[k];
                break;
              }
            }
          }
          if (hit) jobs.push({ row: hit, port: p.port });
          else missed.push(p.key);
        });

        if (!jobs.length) {
          window.alert("一条都没匹配上：" + missed.join("、") + "\n名字改用服务名最后一段或图标标题试试。");
          return;
        }
        var preview = jobs
          .map(function (x) {
            return "  " + (x.row.title || x.row.service_name) + " → " + x.port;
          })
          .join("\n");
        if (!window.confirm("即将把下面这些条目的端口改掉（路径保持不变）：\n\n" + preview + "\n\n继续？")) return;

        var done = 0;
        var failed = [];
        (function next() {
          if (!jobs.length) {
            window.alert("完成：成功 " + done + " 条" + (failed.length ? "，失败：" + failed.join("、") : ""));
            if (done) location.reload();
            return;
          }
          var job = jobs.shift();
          var body = {};
          for (var k in job.row) {
            if (Object.prototype.hasOwnProperty.call(job.row, k)) body[k] = job.row[k];
          }
          body.url = pathOf(job.row.url);
          body.port = job.port;
          fetch(new URL("api/services/" + job.row.id, document.baseURI).href, {
            method: "PUT",
            credentials: "same-origin",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(body),
          })
            .then(function (r) {
              if (r.ok) done++;
              else failed.push(job.row.title || job.row.service_name);
            })
            .catch(function () {
              failed.push(job.row.title || job.row.service_name);
            })
            .then(next);
        })();
      })
      .catch(function (e) {
        window.alert("读取列表失败：" + e);
      });
  }

  /* ---------------------- 列表为空时的自助入口 -------------------------- */

  var EMPTY_TIP_ID = "ci-empty-tip";

  // 「暂无数据」太干巴：如果是升级把服务登记表重置了，用户根本无从下手。
  // 这里给两个按钮 —— 看诊断（只读）和试着恢复（点一下才动库）。
  function ensureEmptyTip() {
    var tip = document.getElementById(EMPTY_TIP_ID);
    var onList = !!document.querySelector(".el-table");
    var hasRow = !!document.querySelector(".el-table__body-wrapper tbody tr");
    var emptyEl = document.querySelector(".el-table__empty-text");

    if (!onList || hasRow || !emptyEl) {
      if (tip && tip.parentNode) tip.parentNode.removeChild(tip);
      return;
    }
    if (tip) return;

    var block = emptyEl.closest ? emptyEl.closest(".el-table__empty-block") : null;
    var hostEl = block || emptyEl.parentNode || emptyEl;

    var box = document.createElement("div");
    box.id = EMPTY_TIP_ID;
    box.className = "ci-empty-tip";

    var msg = document.createElement("p");
    msg.className = "ci-empty-tip-msg";
    msg.textContent = "列表是空的。如果是刚升级过，可能是 fnOS 把服务登记表重置了，可以试一下恢复。";

    var row = document.createElement("div");
    row.className = "ci-empty-tip-actions";

    var diag = document.createElement("a");
    diag.className = "ci-empty-tip-btn";
    diag.textContent = "查看诊断";
    diag.setAttribute("href", portalHref() + "__portal/diag");
    diag.setAttribute("target", "_blank");
    diag.setAttribute("rel", "noopener noreferrer");

    var restore = document.createElement("button");
    restore.type = "button";
    restore.className = "ci-empty-tip-btn ci-empty-tip-primary";
    restore.textContent = "尝试恢复";
    restore.addEventListener("click", function () {
      if (restore.disabled) return;
      restore.disabled = true;
      restore.textContent = "恢复中…";
      fetch(portalHref() + "__portal/restore", {
        method: "POST",
        credentials: "same-origin",
      })
        .then(function (r) {
          return r.json();
        })
        .then(function (j) {
          var probe = j && j.probe ? j.probe : {};
          var rows = probe.rows == null ? "?" : probe.rows;
          var out = (j && (j.out || j.error)) || "";
          msg.textContent = j && j.ok
            ? "恢复已执行，现在库里读到 " + rows + " 条。" + (out ? " " + out : "")
            : "恢复失败：" + out;
          restore.textContent = "再试一次";
          restore.disabled = false;
          if (j && j.ok && probe.rows > 0) {
            setTimeout(function () {
              location.reload();
            }, 1200);
          }
        })
        .catch(function (e) {
          msg.textContent = "恢复请求失败：" + e;
          restore.textContent = "再试一次";
          restore.disabled = false;
        });
    });

    row.appendChild(diag);
    row.appendChild(restore);
    box.appendChild(msg);
    box.appendChild(row);
    hostEl.appendChild(box);
  }

  /* ---------------------- 自动取图标的说明 ------------------------------ */

  var ICON_HINT_ID = "ci-icon-hint";

  // 图标是网关在保存时按访问地址抓的（el-upload 填不进值），界面上原本没有任何痕迹，
  // 容易被当成没实现，所以在「图标上传」这一行下面挂一条说明。
  function ensureIconHint() {
    if (document.getElementById(ICON_HINT_ID)) return;
    var upload = document.querySelector(".el-upload");
    if (!upload) return;
    var item = upload.closest(".el-form-item");
    if (!item) return;
    // 必须进 __content：直接挂在 el-form-item 上会跟 label 和 content 抢布局，把按钮盖掉
    var host = item.querySelector(".el-form-item__content");
    if (!host) return;
    var hint = document.createElement("div");
    hint.id = ICON_HINT_ID;
    hint.className = "ci-icon-hint";
    hint.innerHTML =
      "<b>没选图片也能有图标</b>：保存后会按「访问端口 + 访问路径」自动去目标站点取 favicon" +
      "（先看页面里的 apple-touch-icon / link rel=icon，再试 /favicon.ico）。" +
      "想看取到的结果，保存后回列表即可。";
    host.appendChild(hint);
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

  var backPending = false;
  function scheduleBack() {
    if (backPending) return;
    backPending = true;
    requestAnimationFrame(function () {
      backPending = false;
      ensureBack();
    });
  }

  function watch() {
    if (typeof MutationObserver === "undefined") return;
    var root = document.getElementById("app");
    if (!root) return;
    var observer = new MutationObserver(function (records) {
      ensureIconHint();
      ensureEmptyTip();
      scheduleBack();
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
    ensureBack();
    annotate();
    decorateOpen();
    ensureIconHint();
    watch();
    // 首屏之后表格可能还有一次布局重排，补两枪便宜且无副作用
    setTimeout(schedule, 120);
    setTimeout(schedule, 600);
    setTimeout(ensureFooter, 600);
    setTimeout(ensureBack, 600);
    setTimeout(ensureIconHint, 300);
    setTimeout(ensureIconHint, 900);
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
