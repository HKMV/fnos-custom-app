package main

import (
	"bytes"
	"strings"
)

// 从门户点开一个程序后，目标页面是被代理出来的（/app/customIcon/p/<port>/...），
// 里面没有回门户的入口 —— 尤其手机 App 里打开是全屏，连浏览器返回都给不了。
// 所以在 HTML 响应里注入一个悬浮的「返回程序列表」胶囊，位置在左上角。
//
// 只注入到顶层文档（每个 HTML 都注入的话，应用内部 iframe 会各长出一个），
// 样式全部带 !important 和最大 z-index，避免被目标应用的样式盖掉。

const portalBackMarker = "ci-portal-back"

// injectPortalBack 把返回入口插到 </head> 前（没有 head 就插到最前面）。
func injectPortalBack(body []byte, portalHref string) []byte {
	if len(body) == 0 || portalHref == "" {
		return body
	}
	if bytes.Contains(body, []byte(portalBackMarker)) {
		return body // 已经注过了（被代理的页面自己就带这段时）
	}
	snippet := []byte(portalBackSnippet(portalHref))
	low := bytes.ToLower(body)
	if i := bytes.LastIndex(low, []byte("</head>")); i >= 0 {
		out := make([]byte, 0, len(body)+len(snippet))
		out = append(out, body[:i]...)
		out = append(out, snippet...)
		out = append(out, body[i:]...)
		return out
	}
	return append(snippet, body...)
}

func portalBackSnippet(portalHref string) string {
	href := strings.ReplaceAll(portalHref, `"`, "%22")
	var b strings.Builder
	b.WriteString(`<style id="` + portalBackMarker + `-style">`)
	b.WriteString(`#` + portalBackMarker + `{position:fixed!important;left:12px!important;`)
	b.WriteString(`top:calc(12px + env(safe-area-inset-top,0px))!important;`)
	b.WriteString(`z-index:2147483647!important;display:inline-flex!important;align-items:center!important;`)
	b.WriteString(`gap:5px!important;margin:0!important;padding:8px 12px 8px 9px!important;`)
	b.WriteString(`border:0!important;border-radius:999px!important;cursor:pointer!important;`)
	b.WriteString(`background:rgba(17,24,39,.86)!important;color:#fff!important;`)
	b.WriteString(`font:500 13px/1.2 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif!important;`)
	b.WriteString(`text-decoration:none!important;white-space:nowrap!important;`)
	b.WriteString(`box-shadow:0 4px 16px rgba(0,0,0,.28)!important;`)
	b.WriteString(`-webkit-backdrop-filter:blur(8px);backdrop-filter:blur(8px);`)
	b.WriteString(`opacity:.9;transition:opacity .15s,background .15s;`)
	b.WriteString(`-webkit-tap-highlight-color:transparent}`)
	b.WriteString(`#` + portalBackMarker + `:hover,#` + portalBackMarker + `:focus-visible{`)
	b.WriteString(`opacity:1;background:rgba(37,99,235,.95)!important;color:#fff!important;text-decoration:none!important}`)
	b.WriteString(`#` + portalBackMarker + ` svg{width:14px;height:14px;display:block;flex:0 0 auto}`)
	b.WriteString(`@media (max-width:560px){#` + portalBackMarker + `{left:8px!important;`)
	b.WriteString(`top:calc(8px + env(safe-area-inset-top,0px))!important}}`)
	// 触屏设备直接加大热区：目标应用不一定有 viewport meta，
	// 这时窄屏媒体查询按 980px 的布局视口算，靠不住
	b.WriteString(`@media (pointer:coarse){#` + portalBackMarker + `{left:8px!important;`)
	b.WriteString(`top:calc(8px + env(safe-area-inset-top,0px))!important;`)
	b.WriteString(`padding:10px 14px 10px 11px!important;min-height:38px!important;`)
	b.WriteString(`box-sizing:border-box!important;font-size:12.5px!important}}`)
	b.WriteString(`@media print{#` + portalBackMarker + `{display:none!important}}`)
	b.WriteString(`</style>`)

	b.WriteString(`<script id="` + portalBackMarker + `-script">(function(){`)
	b.WriteString(`if(window.__ciPortalBack)return;window.__ciPortalBack=1;`)
	// 只在顶层文档出现：应用内部 iframe 各长一个会很乱
	b.WriteString(`try{if(window.top!==window.self)return}catch(e){return}`)
	b.WriteString(`var href="` + href + `";`)
	// 注意：代理页面里的 shim 会给所有 a[href] / src 加中继前缀（包括我们自己的），
	// 所以这里用 <button> + location.assign，不走 a 标签的地址改写。
	b.WriteString(`function mount(){`)
	b.WriteString(`if(!document.body||document.getElementById("` + portalBackMarker + `"))return;`)
	b.WriteString(`var a=document.createElement("button");a.id="` + portalBackMarker + `";`)
	b.WriteString(`a.type="button";a.title="返回程序列表";a.setAttribute("aria-label","返回程序列表");`)
	b.WriteString(`a.setAttribute("data-ci-href",href);`)
	b.WriteString(`a.innerHTML='<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 6l-6 6 6 6" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg><span>返回程序列表</span>';`)
	b.WriteString(`a.addEventListener("click",function(e){e.preventDefault();e.stopPropagation();`)
	b.WriteString(`try{location.assign(new URL(href,location.origin).href)}catch(err){location.href=href}},true);`)
	b.WriteString(`document.body.appendChild(a)}`)
	b.WriteString(`if(document.readyState==="loading"){document.addEventListener("DOMContentLoaded",mount)}else{mount()}`)
	// 有些 SPA 会整段重渲染 body，兜底按秒重挂一次
	b.WriteString(`setInterval(mount,2000);`)
	b.WriteString(`})();</script>`)
	return b.String()
}
