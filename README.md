# customIcon 鈥?fnOS 鎵╁睍鍥炬爣绠＄悊锛堝寮哄垎鏀級

![fnOS](https://img.shields.io/badge/fnOS-%3E%3D1.1.3100-008000)
![version](https://img.shields.io/badge/version-2.6.0-green)
![license](https://img.shields.io/badge/license-MIT-purple)

鐢ㄤ簬鑷畾涔夌敓鎴愮涓夋柟搴旂敤銆乨ocker 搴旂敤鍙婂閮ㄩ摼鎺ョ殑鍥炬爣蹇嵎鏂瑰紡锛屽吋瀹?App銆乭ttp 涓?https 璁块棶銆?
## 杩欐槸浠€涔?
fnOS 涓娿€屾墿灞曞浘鏍囩鐞嗐€嶇涓夋柟搴旂敤鍖呯殑**澧炲己鍒嗘敮**銆備笂娓?`FNOSP/App.Bin.customIcon` 鏄竴涓彧鏈夌紪璇戜骇鐗┿€佹病鏈夊墠绔笌 CGI 婧愮爜鐨勫簲鐢ㄥ寘锛涙湰浠撳簱鍦ㄦ妸瀹冪湡姝ｈ窇閫氱殑杩囩▼涓ˉ涓婁簡涓夊潡涓婃父娌℃湁鐨勪笢瑗匡細

1. **缁熶竴缃戝叧**锛坄gateway/`锛孏o 婧愮爜锛夛細`/app/customIcon` 鍏ュ彛 + `/p/<绔彛>/` 瀛愯矾寰勫弽鍚戜唬鐞嗭紝璁╁浘鏍囧湪 FN Connect 涓户涓嬩篃鑳芥墦寮€銆?2. **鐣岄潰瑕嗙洊灞?*锛坄overlay/`锛夛細绉诲姩绔€傞厤銆佸垪琛ㄥ崱鐗囧寲銆侀〉鑴氥€佹瘡琛屻€屾墦寮€銆嶅叆鍙ｃ€?3. **鏁版嵁鑷剤**锛歚appcenter.app_service` 琛岃鍗囩骇娓呮帀鏃舵寜 `trim_sac.entry` 琛ュ洖锛涘浘鏍囧浘鐗囧揩鐓ц繘鏁版嵁搴擄紝鍗囩骇涓嶅啀闇€瑕侀噸浼犮€?
> 鍩轰簬 [FNOSP/App.Bin.customIcon](https://github.com/FNOSP/App.Bin.customIcon) 浼樺寲銆?
## 瀹夎

- 鐩爣绯荤粺锛歠nOS 鈮?**1.1.3100**锛堢粺涓€缃戝叧 `gatewayPrefix` 浠庢鐗堟湰寮€濮嬪彲鐢級
- 鏋舵瀯锛歚x86_64`锛屽寘绫诲瀷 `thirdparty`

瀹夎鍚庡竷灞€锛坄TRIM_APPDEST = /var/apps/customIcon`锛夛細

```
/var/apps/customIcon/
鈹溾攢鈹€ customIcon.sock          # 缃戝叧鐩戝惉鐨?Unix Socket锛岀郴缁熺綉鍏宠浆鍙戝埌姝?鈹溾攢鈹€ customIcon-gateway       # 缃戝叧浜岃繘鍒?鈹溾攢鈹€ ui/index.cgi             # 涓婃父涓氬姟閫昏緫锛堢紪璇戜骇鐗╋紝鏃犳簮鐮侊級
鈹溾攢鈹€ ui/images/*.png          # 鍥炬爣鍥剧墖锛岃缃戝叧蹇収杩涘簱
鈹斺攢鈹€ dist/index.html          # SPA锛堜笂娓告瀯寤轰骇鐗?+ overlay 娉ㄥ叆锛?```

鍏ュ彛锛歚/app/customIcon`锛堢郴缁熷厛鏍￠獙鐧诲綍鎬侊紝鍐嶈浆鍙戠粰 socket锛屽洜姝ゅ唴缃戙€佺郴缁熷煙鍚嶃€丗N Connect 鏄悓涓€涓湴鍧€锛夈€傝€?CGI 閫氶亾 `/cgi/ThirdParty/customIcon/index.cgi/` 浠呬綔鍏煎淇濈暀銆?
## 浣跨敤

- **鏂板**锛氬簲鐢ㄥ彸涓婅銆愭坊鍔犲浘鏍囥€戔啋 濉〃淇濆瓨銆傚涓浘鏍囧缓璁厛鍦ㄥ簲鐢ㄥ唴闄嗙画鍔犲畬锛屽啀鍓嶅線銆愬簲鐢ㄤ腑蹇冦€?銆愬凡瀹夎銆?銆愭墿灞曞浘鏍囩鐞嗐€?銆愬簲鐢ㄨ缃€戜簩娆′繚瀛樺埛鏂板浘鏍囥€?- **淇敼**锛氬悓鏂板銆傚浘鏍囦笉鏇存柊鏃剁‖鍒锋柊锛圕trl + F5锛夈€?- **鍒犻櫎**锛氬垪琛ㄥ唴鍒犻櫎鍚庯紝鐐瑰彸涓婅銆愰噸杞芥湇鍔°€戙€?
## 涓ゅ眰缁撴瀯

鎵撳紑 `/app/customIcon` 鐜板湪鍏堣惤鍒?*绗竴灞傞棬鎴?*锛岃€屼笉鏄鐞嗙晫闈細

| 灞?| 鍐呭 | 鎬庝箞杩?|
| --- | --- | --- |
| 绗竴灞?闂ㄦ埛 | 鍥炬爣缃戞牸锛岀偣涓€涓嬬洿杈剧洰鏍囧簲鐢紙鍐呯綉鐩磋繛 / 涓户鍓嶇紑鑷姩鍒ゅ畾锛岃鍒欎笌绠＄悊椤典竴鑷达級 | 榛樿灏辨槸 |
| 绗簩灞?绠＄悊 | 鍘熸潵鐨?SPA锛氭柊澧?缂栬緫/鍒犻櫎鍥炬爣銆侀噸杞芥湇鍔?| 鍙充笂瑙掋€岀鐞嗐€嶏紝**瑕佸瘑鐮?* |

瀵嗙爜涓嶉缃€佷笉鍐欏湪閰嶇疆閲岋細**绗竴娆＄偣銆岀鐞嗐€嶆椂鑷繁璁?*锛堣嚦灏?6 浣嶏紝涓ゆ杈撳叆锛夛紝涔嬪悗姣忔閮借杈撱€?鍝堝笇涓庣鍚嶅瘑閽ュ瓨鍦?`<appdest 鐨勭埗鐩綍>/var/portal.json`锛堜紭鍏?`TRIM_PKGVAR`锛夛紝鍗囩骇瑕嗙洊 app 鐩綍涓嶄細涓紝
鏂囦欢鏉冮檺 `0600`锛屽瘑鐮佷笉钀芥槑鏂囥€?
- 浼氳瘽锛欻MAC 绛惧悕鐨?cookie锛?2 灏忔椂锛宍HttpOnly` + `SameSite=Lax`锛涙敼瀵嗙爜闇€瑕佸凡鐧诲綍涓旈獙璇佹棫瀵嗙爜銆?- 闃叉姢锛氭湭鐧诲綍鏃跺彧鏀捐**鍙**鐨?`api/icons`锛堥棬鎴疯娓叉煋鍒楄〃锛変笌 `/p/` 鍥炬爣浠ｇ悊锛屽啓鎺ュ彛涓€寰?401锛涜闂叾瀹冨唴閮ㄩ〉闈?302 鍥為棬鎴枫€?- 鍙樉绀?`if_admin=f` 鐨勫浘鏍囩粰鏈櫥褰曡€咃紝绠＄悊鍛樹笓灞炲浘鏍囩櫥褰曞悗鎵嶅嚭鐜般€?- 蹇樿瀵嗙爜锛氬垹鎺?`var/portal.json`锛屼笅娆＄偣銆岀鐞嗐€嶉噸鏂拌缃€?- 涓嶆兂瑕侀棬鎴凤紙鎭㈠鎴愮洿鎺ヨ繘绠＄悊鐣岄潰锛夛細`CUSTOMICON_PORTAL=0`銆?
楠岃瘉锛歚tools/verify-portal.mjs` 鐢ㄧ湡娴忚鍣ㄨ窇 17 鏉℃柇瑷€锛堥粯璁ら棬鎴?/ 鍥炬爣鍦板潃涓ょ褰㈡€?/ 鍐欐帴鍙ｈ鎷?/ 棣栨璁惧瘑鐮?/
閫€鍑哄洖闂ㄦ埛 / 閿欏瘑鐮佹彁绀?/ 瀵瑰瘑鐮佹斁琛?/ 鎹㈣澶囦粛闇€瀵嗙爜 / 鏃?JS 鎶ラ敊锛夈€?
## 涓户璁块棶涓?`/p/` 鍓嶇紑浠ｇ悊

绗笁鏂瑰簲鐢ㄦ櫘閬嶅亣璁捐嚜宸遍儴缃插湪绔欑偣鏍癸紝鑰?FN Connect 鍙斁琛?`/app/customIcon` 杩欎竴涓墠缂€銆傛墍浠ュ浘鏍囧湪鎵嬫満涓婃墦涓嶅紑锛屾牴鍥犱笉鏄潈闄愶紝鑰屾槸**鍦板潃褰㈡€?*锛?
| 褰㈡€?| 鏁版嵁 | 缁撴灉 |
| --- | --- | --- |
| 瑁哥鍙?| `{"protocol":"http","port":"3430","path":"/"}` | 涓户鍙浆鍙?5666 涓婄殑 `/app/customIcon`锛岃８绔彛琚嫆 鈫?銆屾殏鏃犳潈闄愯闂鏈嶅姟銆?|
| 璺緞褰㈡€?| `{"path":"/app/customIcon/p/3430/"}` | 璧颁腑缁у瓙璺緞锛屾甯?|

涓ょ琛ㄥ悇瀛樹竴浠斤紝鍒贩锛?
| 琛?| 鐢ㄩ€?| `url` 褰㈡€?|
| --- | --- | --- |
| `appcenter.app_service` | Web 缂栬緫琛ㄥ崟缁存姢鐨勭鍙?+ 璺緞 | `http://${host}:<port><path>`锛屽彟瀛樼敓鎴愮殑 `full_url` |
| `trim_sac.entry` | 妗岄潰涓庢墜鏈?App 璇昏繖涓€鍒?| `{"path":"/app/customIcon/p/<port><path>"}`锛屽彟甯?`gateway_prefix` / `gateway_socket` |

### 瀛愯矾寰勪唬鐞嗗仛浜嗕粈涔堬紙v2.5.3锛?
`/app/customIcon/p/<绔彛>/<rest>` 鈫?`http://127.0.0.1:<绔彛><rest>`锛屽彧杩炲洖鐜紝绔彛鏉ヨ嚜璺緞锛屾墜鏈哄叏绋嬪彧涓庝腑缁ч€氫俊銆傝繖涓€鐗堟妸銆屽彧鏀?HTML 鏂囨湰銆嶆墿鍒拌繍琛屾椂锛?
- **杞彂鍓嶅垹鎺?`Accept-Encoding`**銆傚惁鍒欎笂娓稿洖 gzip锛屽瓧鑺傜骇閲嶅啓璺戝湪鍘嬬缉娴佷笂锛屽唴瀹规崯鍧忓嵈浠嶆爣鐫€ `Content-Encoding: gzip`锛屾祻瑙堝櫒瑙ｅ帇鐩存帴鎶?`Z_DATA_ERROR`锛堝疄娴嬮〉闈?`terminated`锛夈€?- **HTML / CSS / JS 涓夌被鍝嶅簲閮介噸鍐?*锛氭敞鍏?`<base>` 鍜屼竴浠借繍琛屾湡 shim锛沗href` / `src` / `url(/` / `fetch("/` 绛夋牴缁濆璺緞琛ュ墠缂€銆?- **shim 瑕嗙洊闈欐€佹敼涓嶅埌鐨勯儴鍒?*锛歚fetch` / `XHR` / `WebSocket` / `EventSource` / `Worker` / `SharedWorker` 鏋勯€犲櫒銆佸悓婧愮粷瀵瑰湴鍧€锛堝簲鐢ㄨ嚜宸辨嫾鐨?`location.origin + "/x"`銆乣wss://<host>/ws`锛夈€丏OM 涓婅繍琛屾椂璧嬪€肩殑 `src` / `srcset` / `poster` / `data-src`锛坄MutationObserver` + 鍒濇鍏ㄩ噺鎵弿锛夈€?- **姣忎釜 JS 鍝嶅簲閮藉墠缃悓涓€浠?shim**锛歐orker / Service Worker 鑴氭湰閲岀殑 `fetch` 缁曞紑椤甸潰 shim锛屽彧鑳藉湪鑴氭湰鏈綋閲岃ˉ锛泈orker 閲屾病鏈?`window`锛宻him 缁戝畾 `self`銆?- **Service Worker 娉ㄥ唽鐩存帴鎷掔粷**锛氬畠鎸夌珯鐐规牴娉ㄥ唽銆佹帴绠″悗浼氭妸璧勬簮缂撳瓨閿欙紝璁╁畠澶辫触姣旂暀涓€浠借剰缂撳瓨濂芥帓鏌ャ€?- 鍝嶅簲澶翠晶锛氭敼鍐?`Location`锛堝悓 host 鍚岀鍙ｆ墠鏀癸級銆乣Set-Cookie` 鐨?`Path`锛堝幓鎺?`Domain` / `Secure`锛屽眬鍩熺綉鏄?http锛夈€佸墺 CSP锛屽苟鎶?`ETag` / `Last-Modified` 鍒犳帀锛堝唴瀹瑰彉浜嗭紝鏃ф牎楠屽櫒浼氳娴忚鍣ㄦ嬁鏀瑰啓鍓嶇殑缂撳瓨锛夈€?
### 瑕嗙洊杈圭晫锛堣鏄庢竻妤氾紝涓嶅じ澶э級

| 鍦烘櫙 | 缁撴灉 |
| --- | --- |
| `fetch` / XHR / WebSocket / EventSource / Worker锛堝惈 worker 鍐呭彂璧凤級 | 鉁?甯﹀墠缂€ |
| 鍚屾簮缁濆鍦板潃锛坄location.origin + "/x"`銆乣wss://<host>/ws`锛?| 鉁?甯﹀墠缂€ |
| DOM 杩愯鏃惰祴鍊肩殑 `src` / `srcset` / 鎳掑姞杞?`data-src` | 鉁?甯﹀墠缂€ |
| `import('/x.js')` 杩欑璇硶绾у姩鎬佸鍏?| 鉂?鍓嶇紑浠ｇ悊鎷︿笉鍒帮紝鍙兘闈?`<base>` |
| 璺ㄦ簮鍦板潃 | 鉃?鎸夎璁′笉鍔紝鏀逛簡鎵嶇湡鍧?|
| Service Worker 绂荤嚎 / PWA 瀹夎 | 鉃?涓户涓嬪凡绂佺敤锛屽姛鑳介€€鍖?|
| 鐩爣搴旂敤璇?`location.origin` 鍦ㄦ湇鍔＄娓叉煋杩?HTML | 鉁?鍚屾簮缁濆鍦板潃瑙勫垯鍙鐩栵紝浣嗕粛鏄瓧绗︿覆鍖归厤锛屼笉鏄崗璁骇淇濊瘉 |

涓€鍙ヨ瘽锛?*鍓嶇紑浠ｇ悊鑳芥晳銆屽ぇ澶氭暟搴旂敤銆嶏紝鏁戜笉浜嗐€屽繀椤诲湪鏍硅矾寰勯儴缃层€嶇殑搴旂敤**銆傝繖绫诲簲鐢ㄦ瑙ｆ槸瀹冭嚜宸辨敮鎸?base path锛圝ellyfin / qBittorrent 閭ｇ被閮芥湁閰嶇疆椤癸級銆?
## 鐣岄潰瑕嗙洊灞?`overlay/`

`app/dist/index.html` 鏄笂娓告瀯寤轰骇鐗┿€佹病鏈夊墠绔簮鐮侊紝鎵€浠ョ晫闈㈡敼鍔ㄤ互瑕嗙洊灞傚舰寮忛殢鍖呭垎鍙?鈥斺€?`index.cgi` 浠庣鐩樿 `dist/index.html`锛屾敼瀹屼笉闇€瑕侀噸缂栬瘧 Go 浜х墿銆?
| 鏂囦欢 | 鍐呭 |
| --- | --- |
| `overlay/ui.css` | 璁捐 token銆佸垪琛?琛ㄥ崟澶栬銆佲墹900px 琛ㄦ牸杞崱鐗囥€佲墹380px 灞炴€ц鍗曞垪銆佹繁鑹叉ā寮?|
| `overlay/ui.js` | 浠庤〃澶村啓 `data-label`锛堝崱鐗囬噷鐨勫瓧娈靛悕锛夈€佹爣璁扮┖鍗曞厓鏍笺€佹敞鍏ラ〉鑴氥€佹瘡琛岃ˉ銆屾墦寮€銆嶅叆鍙?|
| `tools/inject-ui.py` | 鎶婁笂闈袱涓枃浠舵敞鍏?`app/dist/index.html`锛屽箓绛夛紙鏁村潡鏇挎崲锛夛紝榛樿 dry-run |

绾︽潫锛氬彧鍔犳牱寮忓拰缁撴瀯鏍囨敞锛屼笉鍒犳敼 DOM 涓庝笟鍔￠€昏緫銆俙overlay/` 鍙槸婧愭枃浠讹紝**涓嶈繘瀹夎鍖?*銆?
### 銆屾墦寮€銆嶅叆鍙?
鍒楄〃姣忚锛堢獎灞忔瘡寮犲崱鐗囷級鍓嶅涓€涓€屾墦寮€銆嶏紝鏄師鐢?`<a href>`锛氬綋鍓嶉〉瀵艰埅锛孋trl/涓敭鐐瑰嚮鐢辨祻瑙堝櫒鍙﹀紑鏍囩锛岀Щ鍔ㄧ闀挎寜璧扮郴缁熼摼鎺ヨ彍鍗曪紝`title` 鏄剧ず瀹屾暣鐩爣鍦板潃銆傚湴鍧€鎸夊綋鍓嶈闂柟寮忚嚜鍔ㄥ垏鎹紝椤佃剼鏄剧ず `鍐呯綉鐩磋繛` / `澶栫綉涓户`锛?
| 褰撳墠璁块棶鏂瑰紡 | 鍒ゅ畾 | 鎵撳紑鍦板潃 |
| --- | --- | --- |
| 鍐呯綉鐩磋繛 | `location.hostname` 涓?`10.` / `172.16-31.` / `192.168.` / `127.` / `*.local` | `<褰撳墠鍗忚>//<褰撳墠涓绘満>:<绔彛><璺緞>` |
| 澶栫綉涓户 | 鍏朵綑锛坄*.fnos.net` 绛夛級 | `<褰撳墠绔欑偣>/app/customIcon/p/<绔彛><璺緞>` |
| 澶栭儴閾炬帴 | `url` 鏄畬鏁?URL銆佽В鏋愪笉鍑虹鍙?| 鍘熸牱鎵撳紑 |

鍒ゅ畾鍙湅鍦板潃鏍忥紝涓嶉澶栧彂璇锋眰銆傝〃鏍奸噷鍙覆鏌撹В鏋愬悗鐨勭鍙ｄ笌璺緞锛屽閮ㄩ摼鎺ョ殑鍘熷 URL 鎷夸笉鍒帮紝鎵€浠?`ui.js` 棰濆璇讳竴娆″垪琛ㄦ帴鍙ｏ紙鍚屾簮銆? 绉掔紦瀛橈級鎸夊浘鏍囧悕寤虹储寮曪紱鎺ュ彛澶辫触鎵嶉€€鍥炶琛ㄦ牸鏂囨湰锛屼笖鍙鏁板瓧绔彛銆傛嫾涓嶅嚭鍦板潃鏃舵寜閽疆鐏般€?
| 浠庡摢閲岃闂鐞嗛〉 | 鐐广€屾墦寮€銆嶈烦鍒?|
| --- | --- |
| `http://192.168.10.10/app/customIcon/` | `http://192.168.10.10:8080/` |
| `https://abc123.fnos.net/app/customIcon/`锛團N Connect锛?| `https://abc123.fnos.net/app/customIcon/p/8080/` |
| `https://nas.example.com/app/customIcon/`锛堝弽浠ｅ煙鍚嶏級 | `https://nas.example.com/app/customIcon/p/8080/` |

## 鏁版嵁鑷剤

| 鏈哄埗 | 璇存槑 |
| --- | --- |
| `entry.state` | appcenter 瀹夎/鍗囩骇浼氭妸闈?`config` 澹版槑鏉＄洰缃垚 `upgrading`锛屾闈㈠彧娓叉煋 `running`銆俙cmd/install_callback`銆乣cmd/upgrade_callback` 浜嬪悗缃洖銆?|
| `appcenter.app_service` | appcenter 鎸?`ui/config` 瀵硅处閲嶅缓杩欏紶琛紝鐢ㄦ埛鑷缓琛岃鍒犮€佽 id 姣忔閮藉彉銆俙gateway/heal.go` 鍚姩鏃躲€佹瘡 60 绉掋€佹瘡娆″啓璇锋眰鍚庢寜 `trim_sac.entry` 琛ュ洖锛堝箓绛夛紝`CUSTOMICON_HEAL=0` 鍙叧锛夈€?|
| 鍥炬爣鍥剧墖 | `index.cgi` 鎶?png 鍐欏湪 `ui/images/`锛屽崌绾ф暣鍖呰鐩栧氨娌′簡銆俙gateway/images.go` 蹇収杩?`trim_sac.customicon_image_bak`锛坄file_name` / `data bytea` / `size`锛岃蛋 psql stdin锛夛紝鏂囦欢缂哄け鎴?0 瀛楄妭鏃跺啓鍥炪€?|

鍋ュ悍妫€鏌?`/__gateway/health` 浼氳緭鍑?`heal` 涓?`images` 娈碉紱鑷剤鍑洪敊涓嶅奖鍝嶈姹傘€?
## 鏋勫缓

```bash
# 1. 浜ゅ弶缂栬瘧缃戝叧锛堜骇鐗╂槸 linux/amd64 闈欐€?ELF锛?powershell -File gateway/build.ps1
cp gateway/customIcon-gateway app/ui/customIcon-gateway

# 2. 鏀圭晫闈㈠悗閲嶆柊娉ㄥ叆锛堝箓绛夛級
python tools/inject-ui.py --write

# 3. 鎵撳寘锛歛pp/{dist,ui,config} 鈫?app.tgz锛宮anifest 鐨?checksum 蹇呴』绛変簬 app.tgz 鐨?md5
#    鍙戝竷鐗?manifest 浠ヤ笂涓€鐗堝寘鍐?manifest 涓哄熀搴曪紝鍙敼 version 涓?checksum
```

`.gitignore` 鎺掗櫎浜?`build/` 涓?`gateway/customIcon-gateway`锛?*fpk 涓庢湰鍦扮紪璇戜骇鐗╀笉鍏ュ簱**銆?
## 楠岃瘉

| 鍛戒护 | 瑕嗙洊 |
| --- | --- |
| `go test ./...`锛堝湪 `gateway/`锛?| 鍓嶇紑閲嶅啓銆乬zip 鍗忓晢銆丩ocation銆丣S 娉ㄥ叆銆佽嚜鎰?SQL |
| `node tools/verify-proxy-dom.mjs` | 鐪熸祻瑙堝櫒 15 鏉★細鏃犳牴璺緞娉勬紡 / 鏃?4xx / SW 琚嫤 / 闈欐€?杩愯鏃惰祫婧愬甫鍓嶇紑 / Worker 鍐?fetch / WebSocket 101 閫忎紶 |
| `node tools/verify-open.mjs` | 銆屾墦寮€銆嶅洓绉嶆儏鍐电湡鐨勫姞杞藉嚭搴旂敤椤甸潰 |
| `node tools/verify-ui.mjs` | 澶氳鍙ｏ細鏃犳í鍚戞孩鍑恒€佸崱鐗囧寲銆侀〉鑴氥€佺┖鎬併€佹繁鑹?|
| `bash tools/verify.sh` | 鍦?NAS 涓婇€愰」鏂█鏁版嵁褰㈡€併€佺綉鍏崇増鏈€佷唬鐞嗚矾鐢便€佸浘鐗囧揩鐓?|

鍓嶇紑浠ｇ悊鐨勯獙璇侀渶瑕佷竴涓亣闈㈡澘锛歚tools/fakeapp.js` 浼?gzip銆佸彂 `url(/`銆佷笁绉嶅紩鍙?`fetch`銆佽繍琛屾椂璧嬪€?`img.src`銆佹敞鍐?SW銆佸缓 Worker銆佸仛鐪?WS 鍗囩骇銆?02 鍒拌嚜宸辩殑缁濆鍦板潃銆傝窇娉曟槸鎶婂畠鏀惧湪鐩爣绔彛璧蜂竴涓繘绋嬶紝鍐嶇敱缃戝叧浠ｇ悊鍒板畠锛?
```bash
node tools/fakeapp.js &                       # 鍋囬潰鏉匡紝榛樿 18081
CUSTOMICON_HEAL=0 gateway/customIcon-gateway \
  --listen tcp:0.0.0.0:18080 --prefix /app/customIcon \
  --appdest app/ui --socket /tmp/gw.sock &    # --appdest 蹇呴』鎸囧悜鍚?index.cgi 鐨勭洰褰?
GW_HOST=127.0.0.1 GW_PORT=18080 APP_PORT=18081 node tools/verify-proxy-dom.mjs
```

鏈満棰勮绠＄悊鐣岄潰鐢?`python tools/preview-mock.py 18080`銆?
> 娉ㄦ剰锛欴ocker Desktop 鐨勭鍙ｆ槧灏勫湪 Windows 涓婂彧鍑虹幇鍦?WSL vEthernet 鍦板潃锛堝 `172.21.208.1`锛夛紝`127.0.0.1` 杩炰笉閫氾紝楠岃瘉鑴氭湰鐢?`GW_HOST` 鎸囧畾銆?
## 宸茬煡闄愬埗

- `app/ui/index.cgi` 鏄紪璇戜骇鐗╋紝婧愮爜涓嶅湪鏈粨搴撱€傚畠鎻掑叆鏉＄洰鏃朵粛浼氬啓 `http://<host>/cgi/ThirdParty/customIcon/index.cgi/?toURL=...`锛岀綉鍏充細鍦ㄥ惎鍔ㄤ笌姣忔澧炴敼鍚庢敼鍐欏洖 `/app/customIcon/?toURL=...`锛坄CUSTOMICON_NORMALIZE=0` 鍙叧锛夈€傚凡鏈夊浘鏍囪绔嬪埢淇锛?
  ```bash
  bash /var/apps/customIcon/cmd/main fix
  ```

- 缃戝叧鐨勫彲閫夊彛寰勶細`-uri-mode` / `CUSTOMICON_URI_MODE` 涓?`legacy`锛堥粯璁わ級/ `stripped` / `native`锛屾崲鏂扮増 `index.cgi` 鏃跺垏鎹€俙legacy` 鏄繀椤荤殑锛歚index.cgi` 鐨?`handleRequest` 绗竴姝ユ槸 `SplitN(r.URL.Path, "index.cgi", 2)`锛屽垏涓嶅嚭鏉ュ氨 302锛屾墍浠ョ綉鍏冲繀椤汇€屾姤鏃т笉鎶ユ柊銆嶏紝鍚﹀垯閲嶅畾鍚戞墦涓嶅畬銆?- 涓户娴侀噺钀藉湪 `10.126.126.0/24` 闅ч亾缃戞锛屾姄 5666 鎶撲笉鍒帮紝鎺掗殰鐢?`tools/relay-what.sh`銆?
## 鍙樻洿鍘嗗彶

| 鐗堟湰 | 涓婚 |
| --- | --- |
| **2.5.3** | 涓户鍓嶇紑浠ｇ悊鐪熸瑕嗙洊杩愯鏃跺湴鍧€锛氬垹 `Accept-Encoding` 淇 gzip 鎹熷潖锛汬TML/CSS/JS 鍏ㄩ噸鍐欙紱shim 瑕嗙洊 fetch/XHR/WS/Worker/鍚屾簮缁濆鍦板潃/DOM 灞炴€э紱姣忎釜 JS 鍓嶇疆 shim锛坵orker 鍐呯敓鏁堬級锛汼W 娉ㄥ唽鎷掔粷 |
| 2.5.0鈥?.5.2 | 鐣岄潰瑕嗙洊灞傦紙绉诲姩绔崱鐗囧寲銆侀〉鑴氭敹鎴愪竴琛岋級銆併€屾墦寮€銆嶆敼鍘熺敓 `<a>` 褰撳墠椤靛鑸€佷腑缁т唬鐞嗛€愯疆淇锛坄(` 鍚庤鍐欐垚鍙嶅紩鍙枫€乣br`/`zstd` 閫忎紶銆丩ocation 缁濆鍦板潃锛?|
| 2.4.9 | 鍥炬爣鍥剧墖鎸佷箙鍖栵細蹇収杩?`trim_sac.customicon_image_bak`锛岃嚜鎰堝啓鍥烇紱`health.images` |
| 2.4.7 | 鎵嬫満 App 鐐瑰浘鏍囨姤銆屾殏鏃犳潈闄愩€嶏細鏍瑰洜鏄?`entry.url` 绔彛褰㈡€侊紝鏀规垚璺緞褰㈡€侊紱`healEntryPathURLSQL` |
| 2.4.6 | 璁块棶璺緞涓庤嚜瀹氫箟 URL 鍒嗙锛坄full_url` 鑷姩鐢熸垚銆佸彧璇伙級锛涘浘鏍囧悕 `"` / `\` 鍓嶅悗缂€娓呯悊 |
| 2.4.5 | `app_service` 鑷剤锛堟寜 `trim_sac.entry` 琛ヨ + 琛ョ綉鍏虫槧灏勶級 |
| 2.4.3 | `/p/<port>/` 鍙嶅悜浠ｇ悊涓婄嚎锛涜８绔彛琛岃縼绉伙紱涓户鎷掔粷鍙戠敓鍦?`trim-connect`锛屼笌 `authorization_path` 鏃犲叧 |
| 2.4.2 | 鍗囩骇鍚庡浘鏍囨秷澶憋細`state='upgrading'` 涓嶈嚜鍔ㄦ仮澶嶏紝鍥炶皟缃洖 `running` |
| 2.4.1 | 缃戝叧鎸夎€?CGI 涓栫晫瑙傝窇锛坄REQUEST_URI` 鎶ユ棫璺緞銆丆GI 宸ヤ綔鐩綍鍙?`ui/`锛夛紝淇€岄噸瀹氬悜浣犲お澶氭銆?|
| 2.4.0 | 鍏ュ彛杩佸埌缁熶竴缃戝叧 `/app/customIcon`锛岀綉鍏虫帴绠?service 鐢熷懡鍛ㄦ湡 |

宸ュ叿娓呭崟瑙?`tools/`锛屾瘡涓剼鏈粯璁?dry-run锛屽啓搴撻渶 `--apply` 涓斾細鍏堝缓澶囦唤琛ㄣ€?