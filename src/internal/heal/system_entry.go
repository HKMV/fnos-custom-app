package heal

// 「显示在 NAS 桌面 / 手机 App」= 这条图标在 trim_sac.entry 里有没有一行。
//
// 门户列表读的是 appcenter.app_service（本应用自己的库），而 fnOS 桌面和手机 App
// 读的是 trim_sac.entry。以前只有系统侧已有的条目会被自愈同步过来，
// 在管理界面新增的图标只活在本应用里。这里补上反向写入：
// 勾了就 upsert 一行 entry，取消就删掉 —— 不额外存标记，entry 的存在性就是状态。

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/HKMV/fnos-custom-app/internal/db"
	"github.com/HKMV/fnos-custom-app/internal/iconurl"
	"github.com/HKMV/fnos-custom-app/internal/store"
)

// InstallRequest 是「显示在系统图标」这个开关带来的意图：写成功之后按它同步 trim_sac.entry。
type InstallRequest struct {
	Name    string // service_name
	Title   string // 图标显示名称
	Icon    string // 图标（相对名或 data URL）
	Port    string // 表单里的端口（装系统图标时自己拼中继地址用）
	Path    string // 表单里的访问路径
	FullURL string // 中继地址（规范化之后的值）
	Install bool   // 是否显示在系统图标里
}

// 最近一次「装/卸系统图标」的结果。写失败时不能只落日志 ——
// 用户在界面上勾了开关却什么都没发生，得能看到原因。
type SysEntryResult struct {
	Name    string `json:"name"`
	Install bool   `json:"install"`
	OK      bool   `json:"ok"`
	Msg     string `json:"msg"`
	At      int64  `json:"at"`
}

var sysEntryLast struct {
	mu sync.Mutex
	r  SysEntryResult
}

func noteSysEntry(r SysEntryResult) {
	sysEntryLast.mu.Lock()
	sysEntryLast.r = r
	sysEntryLast.mu.Unlock()
}

func LastSysEntry() SysEntryResult {
	sysEntryLast.mu.Lock()
	defer sysEntryLast.mu.Unlock()
	return sysEntryLast.r
}

// 「显示在 NAS 桌面 / 手机 App」= 这条图标在 trim_sac.entry 里有没有一行。
//
// 门户列表读的是 appcenter.app_service（本应用自己的库），而 fnOS 桌面和手机 App
// 读的是 trim_sac.entry。以前只有系统侧已有的条目会被 heal 同步过来，
// 在管理界面新增的图标只活在本应用里。这里补上反向写入：
// 勾了就 upsert 一行 entry，取消就删掉 —— 不额外存标记，entry 的存在性就是状态。

// installSystemEntry 把一条图标写进 trim_sac.entry。
// 数据优先用请求里刚规范化好的值（那次保存一定带着 title/full_url），
// 库里查不到也能装 —— 不再依赖 app_service 的落库时序。
// 列按 information_schema 探测后再拼，避免不同 fnOS 版本的 entry 列差异。
func (h *Healer) InstallEntry(wr InstallRequest) (string, error) {
	name := strings.TrimSpace(wr.Name)
	if name == "" {
		return "", fmt.Errorf("service_name 为空")
	}
	// entry 的 service_name 必须是 <app>.<entry>（customIcon.magpie）。
	// 早期版本直接拿表单里的裸名字写进去，留下过 service_name='magpie' 的重复行，
	// 它的 title 是裸文本，会让 sac 的 getEntryList 整个报 invalid character 'm'。
	if !strings.HasPrefix(name, "customIcon.") {
		name = "customIcon." + name
	}
	title, icon, full := wr.Title, wr.Icon, wr.FullURL

	// 中继地址优先用请求里的；表单没带全就按端口自己拼 ——
	// 不能指望 heal 一定开着（用户可以把自愈/规整都关掉，那库里的 full_url 就是空的）
	if full == "" && wr.Port != "" {
		full = iconurl.RelayPrefixOf(h.cfg.Prefix) + wr.Port + iconurl.OrSlash(wr.Path)
	}

	if title == "" || icon == "" || full == "" || !strings.HasPrefix(full, "/") {
		// 表单没带全就回查库兜底
		row, err := db.Run("-d", "appcenter", "-tAc",
			`select coalesce(title, ''), coalesce(icon, ''), coalesce(full_url, '') `+
				`from app_service where service_name = `+db.SQLLit(name)+` limit 1`)
		if err != nil {
			return "", fmt.Errorf("读 app_service 失败: %w", err)
		}
		fields := strings.Split(strings.TrimRight(row, "\r\n"), "\t")
		if len(fields) >= 3 {
			if title == "" {
				title = strings.TrimSpace(fields[0])
			}
			if icon == "" {
				icon = strings.TrimSpace(fields[1])
			}
			if (full == "" || !strings.HasPrefix(full, "/")) && strings.HasPrefix(strings.TrimSpace(fields[2]), "/") {
				full = strings.TrimSpace(fields[2])
			}
		}
	}
	if title == "" {
		title = name
	}
	// 桌面端把 entry.icon 直接当图片 URL（`${icon}?size=256`），必须写完整静态路径；
	// 库里 app_service.icon 是 ui/images/x.png，直接写进 entry 会变成 404 的裂图。
	icon = store.EntryIcon(icon)
	if full == "" || !strings.HasPrefix(full, "/") {
		// 连端口都没有，给不出可点的入口
		return "", fmt.Errorf("%s 没有端口，拼不出中继地址", name)
	}
	lit := db.SQLLit(name)

	cols, err := h.store.EntryColumns()
	if err != nil {
		return "", err
	}
	has := func(c string) bool { return cols[c] }

	// 先 update，改到 0 行再 insert：entry 上不一定有 service_name 唯一约束
	set := []string{}
	if has("title") {
		set = append(set, "title = "+store.EntryTitleSQL(title))
	}
	if has("icon") {
		set = append(set, "icon = "+db.SQLLit(icon))
	}
	if has("url") {
		set = append(set, "url = jsonb_build_object('path', "+db.SQLLit(full)+")")
	}
	if has("full_url") {
		set = append(set, "full_url = "+db.SQLLit(full))
	}
	if has("state") {
		// 升级会把 state 打成 upgrading，只改 title/url 的话这行还是不在桌面上显示
		set = append(set, "state = 'running'")
	}
	if has("update_time") {
		set = append(set, "update_time = now()")
	}
	if len(set) == 0 {
		return "", fmt.Errorf("entry 表没有可写的列")
	}
	upd := `update entry set ` + strings.Join(set, ", ") + ` where service_name = ` + lit + `;`
	if out, err := db.Run("-d", "trim_sac", "-c", upd); err != nil {
		return "", fmt.Errorf("更新 entry 失败: %w", err)
	} else if !strings.HasSuffix(strings.TrimSpace(out), "UPDATE 0") {
		return "已更新系统图标: " + name, nil
	}

	ins, err := h.store.EntryInsertSQL(name, title, icon, full)
	if err != nil {
		return "", err
	}
	if _, err := db.Run("-d", "trim_sac", "-c", ins); err != nil {
		return "", fmt.Errorf("写入 entry 失败: %w", err)
	}
	return "已安装系统图标: " + name, nil
}

// uninstallSystemEntry 把一条从系统图标里摘掉（只删 trim_sac.entry 里这一行）。
func (h *Healer) UninstallEntry(serviceName string) (string, error) {
	name := strings.TrimSpace(serviceName)
	if name == "" {
		return "", fmt.Errorf("service_name 为空")
	}
	out, err := db.Run("-d", "trim_sac", "-c",
		`delete from entry where service_name = `+db.SQLLit(name)+`;`)
	if err != nil {
		return "", fmt.Errorf("删除 entry 失败: %w", err)
	}
	if strings.HasSuffix(strings.TrimSpace(out), "DELETE 0") {
		return "", nil
	}
	// 记墓碑：这条是用户主动摘掉的，别让图标仓下一次合并写把它补回 entry
	if h.store != nil {
		h.store.MarkEntryRemoved(name)
	}
	return "已从系统图标移除: " + name, nil
}

// systemEntryNames 返回已经装在系统图标里的条目名（前缀限本应用）。
func (h *Healer) SystemEntryNames(appName string) ([]string, error) {
	out, err := db.Run("-d", "trim_sac", "-tAc",
		`select service_name from entry where service_name like `+db.SQLLit(appName+".%")+` order by service_name`)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			names = append(names, s)
		}
	}
	return names, nil
}

// applySystemInstall 在写接口成功后按标记同步系统图标。
func (h *Healer) ApplyInstall(wr InstallRequest) {
	if strings.TrimSpace(wr.Name) == "" {
		return
	}
	var res string
	var err error
	if wr.Install {
		res, err = h.InstallEntry(wr)
		if err == nil && h.store != nil {
			// 用户又打开了「显示在 NAS 桌面」：解除墓碑，entry 行才能进仓
			h.store.Revive(wr.Name)
		}
	} else {
		res, err = h.UninstallEntry(wr.Name)
	}
	if err != nil {
		noteSysEntry(SysEntryResult{Name: wr.Name, Install: wr.Install, OK: false, Msg: err.Error(), At: time.Now().Unix()})
		log.Printf("同步系统图标失败（%s）: %v", wr.Name, err)
		return
	}
	noteSysEntry(SysEntryResult{Name: wr.Name, Install: wr.Install, OK: true, Msg: res, At: time.Now().Unix()})
	if res != "" {
		log.Printf("%s", res)
	}
}
