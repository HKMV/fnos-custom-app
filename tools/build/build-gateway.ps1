# Build the gateway binary (linux/amd64). Go module root is src/.
# Usage: powershell -File tools\build\build-gateway.ps1 [-GoPath <go.exe>]
param(
    [string]$GoPath = ""
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path))
$src = Join-Path $repo "src"

if (-not $GoPath) {
    $cached = Join-Path $env:USERPROFILE ".cache\openbitfun\toolchains\go1.23.4\go\bin\go.exe"
    if (Test-Path $cached) {
        $GoPath = $cached
    } else {
        $GoPath = "go"
    }
}

Push-Location $src
try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    $outDir = Join-Path $repo "build"
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    $out = Join-Path $outDir "customIcon-gateway"
    & $GoPath vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
    & $GoPath build -trimpath -ldflags "-s -w" -o $out ./cmd/customIcon-gateway
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    $fi = Get-Item $out
    "built: {0} ({1:N0} bytes)" -f $fi.FullName, $fi.Length

    # app/ui/customIcon-gateway (shipped in the fpk) must match the fresh build byte for byte
    $uiDir = Join-Path $repo "app\ui"
    if (Test-Path -LiteralPath $uiDir) {
        $dest = Join-Path $uiDir "customIcon-gateway"
        Copy-Item -LiteralPath $out -Destination $dest -Force
        $a = (Get-FileHash -LiteralPath $out -Algorithm MD5).Hash
        $b = (Get-FileHash -LiteralPath $dest -Algorithm MD5).Hash
        if ($a -ne $b) { throw "copy mismatch: $a != $b" }
        "copied: {0} (md5 {1})" -f $dest, $b
    }
} finally {
    Pop-Location
}
