param([string]$OutDir = "dist")
$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force $OutDir | Out-Null
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:GOAMD64 = "v1"
go build -trimpath -ldflags "-s -w" -o (Join-Path $OutDir "edgebridge-agent") ./apps/agent
