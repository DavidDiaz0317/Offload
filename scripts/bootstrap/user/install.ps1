Param(
  [string]$OffloadBinDir = "$HOME\.local\bin",
  [string]$Bundle = ""
)

$ErrorActionPreference = "Stop"

function Write-Log {
  param([string]$Message)
  Write-Host "[offload-user-bootstrap] $Message"
}

function Install-Offload {
  New-Item -ItemType Directory -Force -Path $OffloadBinDir | Out-Null
  $offloadBin = Join-Path $OffloadBinDir "offload.exe"
  if (Test-Path $offloadBin) {
    Write-Log "offload already installed at $offloadBin"
    return $offloadBin
  }

  if ((Test-Path ".\go.mod") -and (Test-Path ".\cmd\offload\main.go") -and (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Log "building offload from local source"
    go build -o $offloadBin .\cmd\offload
    return $offloadBin
  }

  if ($env:OFFLOAD_DOWNLOAD_URL) {
    Write-Log "downloading offload from OFFLOAD_DOWNLOAD_URL"
    Invoke-WebRequest -Uri $env:OFFLOAD_DOWNLOAD_URL -OutFile $offloadBin
    return $offloadBin
  }

  throw @"
Unable to install offload automatically.
Options:
1) Run this script from the offload repo root with Go installed.
2) Set OFFLOAD_DOWNLOAD_URL to a release binary URL and rerun.
"@
}

$offloadBin = Install-Offload

if ($Bundle) {
  Write-Log "connecting with invite bundle: $Bundle"
  & $offloadBin user connect --bundle $Bundle
} else {
  Write-Log "installation complete"
  Write-Log "next: offload user connect --bundle .\demo-user.invite.yaml"
}
