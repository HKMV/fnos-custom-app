// Package safe 是「后台 goroutine 不许把整个网关带崩」的兜底：
// 任何一个 goroutine 里 panic，只记日志 + 调用栈，进程继续服务。
//
// 为什么需要：网关是一个进程扛着 unix socket 上的全部流量（门户 + 管理界面 + 图标接口 + /p/ 反代）。
// Go 只在 net/http 的请求处理器里自动 recover —— 写后置动作（afterWrite）、自愈定时、
// 图标仓对账这些 goroutine 一 panic 就是整个进程退出。socket 没人接之后，fnOS 那边
// 的「扩展图标管理」窗口只剩一行 Not Found（真机事故：编辑图标选本地图片保存一下，
// 再打开应用就白屏）。拦住 panic 之后，同样的异常最多只丢一次后台动作，界面还能用。
//
// 注意：这里不吞错误也不重试 —— 只是不让一个 goroutine 的异常升级成整进程死亡；
// 真正的自动重启在 cmd/main 的守护循环里（进程真挂了也拉得回来）。
package safe

import (
	"log"
	"runtime/debug"
)

// Recover 在 defer 里用：拦住 panic 并把栈打进日志（stderr → app.log）。
func Recover(where string) {
	if r := recover(); r != nil {
		log.Printf("panic 已拦截（%s）: %v\n%s", where, r, debug.Stack())
	}
}

// Do 同步跑一个函数，panic 只记日志、不往外抛。
func Do(where string, fn func()) {
	defer Recover(where)
	fn()
}

// Go 起一个受保护的 goroutine（panic 只记日志，进程不受影响）。
func Go(where string, fn func()) {
	go Do(where, fn)
}
