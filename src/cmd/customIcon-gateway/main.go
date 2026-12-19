// customIcon-gateway 进程入口。
//
// 只做一层薄封装：真正的实现在 internal/server，其它职责在 internal/{config,db,store,heal,portal,proxy,iconurl}。
package main

import "github.com/HKMV/fnos-custom-app/internal/server"

func main() {
	server.Main()
}
