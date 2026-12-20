// Package version 只有一件事：网关的版本号。
// 二进制、/__gateway/health、门户页与管理界面底栏都从这里取，保证三处一致。
package version

import "strings"

// Version 带 -gateway 构建标记：写进 health 与日志，和打包校验对齐。
const Version = "3.0.2-gateway"

// AppVersion 是给人看的版本号（去掉 -gateway 构建标记）。
func AppVersion() string {
	return strings.TrimSuffix(Version, "-gateway")
}
