[CmdletBinding()]
param(
  [switch]$SkipTests
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# Detect native GOOS/GOARCH dynamically; build only the native target (no cross-compile).
# Keep this script ASCII-only in comments so Windows PowerShell 5.1 (ANSI default without BOM) parses it identically.
$goos = (& go.exe env GOOS) -join ''
$goarch = (& go.exe env GOARCH) -join ''
$goos = $goos.Trim()
$goarch = $goarch.Trim()
if ($goos -notmatch '^[a-z0-9]+$' -or $goarch -notmatch '^[a-z0-9]+$') {
  throw "Invalid native platform detected: GOOS='$goos' GOARCH='$goarch'"
}
Write-Host "Native target: $goos/$goarch (CGO_ENABLED=0)"

Write-Host '==> Building frontend (tsc + vite + Chrome 82 gate)...'
Push-Location (Join-Path $root 'web')
if (-not (Test-Path 'node_modules')) { npm ci }
npm run build
if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' }
Pop-Location

if (-not $SkipTests) {
  Write-Host '==> Running go vet and tests...'
  go vet ./cmd/... ./internal/...
  if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
  go test ./... -count=1
  if ($LASTEXITCODE -ne 0) { throw 'go test failed' }
}

$binDir = Join-Path $root 'bin'
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$ext = if ($goos -eq 'windows') { '.exe' } else { '' }
$out = Join-Path $binDir ("docnumhub" + $ext)
$commit = (& git rev-parse --short HEAD 2>$null)
if (-not $commit) { $commit = 'unknown' }
$buildTime = (Get-Date).ToString('o')

$env:CGO_ENABLED = '0'
# Unset GOOS/GOARCH env vars so go build uses the host native defaults.
Remove-Item Env:GOOS -ErrorAction SilentlyContinue
Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
go build -trimpath -ldflags "-s -w -X main.version=0.1.0 -X main.gitCommit=$commit -X main.buildTime=$buildTime" -o $out ./cmd/docnumhub
if ($LASTEXITCODE -ne 0) { throw 'go build failed' }

Write-Host "Built: $out ($([math]::Round((Get-Item $out).Length / 1MB, 2)) MB)"
& $out version
