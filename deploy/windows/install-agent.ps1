param(
  [Parameter(Mandatory=$true)][string]$Source,
  [Parameter(Mandatory=$true)][string]$ControllerUrl,
  [Parameter(Mandatory=$true)][string]$AgentId,
  [Parameter(Mandatory=$true)][string]$NodeId,
  [Parameter(Mandatory=$true)][string]$ApiToken,
  [Parameter(Mandatory=$true)][string]$RatholeRemoteAddr,
  [Parameter(Mandatory=$true)][string]$RatholeToken,
  [Parameter(Mandatory=$true)][string]$NoisePublicKey,
  [Parameter(Mandatory=$true)][string]$RatholeSource
)
$ErrorActionPreference = 'Stop'
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run PowerShell as Administrator.' }
$root = Join-Path $env:ProgramData 'EdgeBridge'
New-Item -ItemType Directory -Force -Path $root | Out-Null
$binary = Join-Path $root 'edgebridge-agent.exe'
if ($Source -match '^https?://') { Invoke-WebRequest -UseBasicParsing -Uri $Source -OutFile $binary } else { Copy-Item -LiteralPath $Source -Destination $binary -Force }
$rathole = Join-Path $root 'rathole.exe'
if ($RatholeSource -match '^https?://') { Invoke-WebRequest -UseBasicParsing -Uri $RatholeSource -OutFile $rathole } else { Copy-Item -LiteralPath $RatholeSource -Destination $rathole -Force }
$values = @{
  EDGE_CONTROLLER_URL=$ControllerUrl; EDGE_AGENT_ID=$AgentId; EDGE_NODE_ID=$NodeId; EDGE_API_TOKEN=$ApiToken
  EDGE_CLIENT_PLATFORM='windows'; RATHOLE_BINARY=$rathole; RATHOLE_REMOTE_ADDR=$RatholeRemoteAddr
  RATHOLE_TOKEN=$RatholeToken; RATHOLE_TRANSPORT='noise'; RATHOLE_NOISE_REMOTE_PUBLIC_KEY=$NoisePublicKey
  EDGE_RUNTIME_DIR=$root
}
foreach ($entry in $values.GetEnumerator()) { [Environment]::SetEnvironmentVariable($entry.Key, [string]$entry.Value, 'Machine') }
New-Item -ItemType Directory -Force -Path (Join-Path $root 'runtime') | Out-Null
New-Service -Name 'EdgeBridgeAgent' -DisplayName 'EdgeBridge Agent' -Description 'EdgeBridge cross-platform service and tunnel agent' -BinaryPathName "`"$binary`"" -StartupType Automatic -ErrorAction SilentlyContinue | Out-Null
Start-Service -Name 'EdgeBridgeAgent'
Write-Host 'EdgeBridge Windows Agent installed and started.'
