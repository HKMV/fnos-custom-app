# Build the frontend (Vite + Vue 3 + UnoCSS) from web/ into app/web/.
# app/web is what the fpk ships and what the gateway serves (/ = portal.html, /admin/* = admin.html).
# Usage: powershell -File tools\build\build-frontend.ps1
$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent (Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path))
$web = Join-Path $repo "web"

Push-Location $web
try {
    if (-not (Test-Path (Join-Path $web "node_modules"))) {
        npm install --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw "npm install failed" }
    }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "vite build failed" }

    $out = Join-Path $repo "app\web"
    foreach ($f in @("portal.html", "admin.html", "favicon.svg")) {
        $p = Join-Path $out $f
        if (-not (Test-Path $p)) { throw "missing build output: $p" }
    }
    $assets = Join-Path $out "assets"
    $js = @(Get-ChildItem $assets -Filter *.js)
    $css = @(Get-ChildItem $assets -Filter *.css)
    if ($js.Count -eq 0 -or $css.Count -eq 0) { throw "app/web/assets is empty" }
    "built: app/web  ({0} js, {1} css, total {2:N0} bytes)" -f $js.Count, $css.Count, ((Get-ChildItem $out -Recurse -File | Measure-Object Length -Sum).Sum)
} finally {
    Pop-Location
}
