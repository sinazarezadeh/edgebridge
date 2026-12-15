param(
  [Parameter(Mandatory=$true)][string]$Source,
  [string]$Sha256
)
$ErrorActionPreference = 'Stop'
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run PowerShell as Administrator.' }
$root = Join-Path $env:ProgramData 'EdgeBridge'
$target = Join-Path $root 'edgebridge-agent.exe'
$temp = Join-Path $root ("edgebridge-agent.update.{0}.tmp" -f [Guid]::NewGuid().ToString('N'))
$backup = Join-Path $root ("edgebridge-agent.exe.bak.{0}" -f (Get-Date -Format 'yyyyMMddHHmmss'))
try {
  if ($Source -match '^https?://') { Invoke-WebRequest -UseBasicParsing -Uri $Source -OutFile $temp } else { Copy-Item -LiteralPath $Source -Destination $temp -Force }
  if ($Sha256) {
    $actual = (Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash
    if ($actual -ne $Sha256.ToUpperInvariant()) { throw 'SHA-256 mismatch.' }
  }
  Copy-Item -LiteralPath $target -Destination $backup -Force
  Stop-Service -Name 'EdgeBridgeAgent' -ErrorAction Stop
  Copy-Item -LiteralPath $temp -Destination $target -Force
  try { Start-Service -Name 'EdgeBridgeAgent' -ErrorAction Stop }
  catch { Copy-Item -LiteralPath $backup -Destination $target -Force; Start-Service -Name 'EdgeBridgeAgent'; throw }
  Write-Host "EdgeBridge Windows Agent updated; backup: $backup"
}
finally { Remove-Item -LiteralPath $temp -Force -ErrorAction SilentlyContinue }
