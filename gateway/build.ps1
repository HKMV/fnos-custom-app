# 交叉编译网关（Windows 上构建 linux/amd64 可执行文件）
# 用法： powershell -File gateway\build.ps1 [-GoPath <go.exe>]
param(
    [string]$GoPath = ""
)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path

if (-not $GoPath) {
    $cached = Join-Path $env:USERPROFILE ".cache\openbitfun\toolchains\go1.23.4\go\bin\go.exe"
    if (Test-Path $cached) {
        $GoPath = $cached
    } else {
        $GoPath = "go"
    }
}

Push-Location $here
try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    $out = Join-Path $here "customIcon-gateway"
    & $GoPath vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet 失败" }
    & $GoPath build -trimpath -ldflags "-s -w" -o $out .
    if ($LASTEXITCODE -ne 0) { throw "go build 失败" }
    $fi = Get-Item $out
    "built: {0} ({1:N0} bytes)" -f $fi.FullName, $fi.Length
} finally {
    Pop-Location
}
