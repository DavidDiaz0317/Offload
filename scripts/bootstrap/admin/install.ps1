Param(
  [string]$OffloadBinDir = "$HOME\.local\bin",
  [string]$KeyPath = "$HOME\.ssh\id_ed25519_offload_nopass"
)

$ErrorActionPreference = "Stop"

function Write-Log {
  param([string]$Message)
  Write-Host "[offload-admin-bootstrap] $Message"
}

function Ensure-Command {
  param([string]$Name)
  if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
    throw "Missing required command: $Name"
  }
  Write-Log "found $Name"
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

function Ensure-DeployKey {
  $sshDir = Join-Path $HOME ".ssh"
  New-Item -ItemType Directory -Force -Path $sshDir | Out-Null
  if (Test-Path $KeyPath) {
    Write-Log "deploy key already exists: $KeyPath"
    return
  }
  Write-Log "generating no-pass deploy key at $KeyPath"
  ssh-keygen --% -t ed25519 -f $KeyPath -N "" -C offload-admin
}

$offloadBin = Install-Offload
Ensure-Command ssh
Ensure-Command kubectl
if (Get-Command tailscale -ErrorAction SilentlyContinue) {
  Write-Log "tailscale found"
} else {
  Write-Log "tailscale not found (recommended for onboarding)"
}
Ensure-DeployKey

$envPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($envPath -notlike "*$OffloadBinDir*") {
  Write-Log "add to user PATH: $OffloadBinDir"
}

Write-Host ""
Write-Host "Bootstrap complete."
Write-Host "- offload binary: $offloadBin"
Write-Host "- deploy key: $KeyPath"
Write-Host ""
Write-Host "Next command:"
Write-Host "offload admin init --name demo --server ubuntu@100.x.x.10 --ssh-key $KeyPath --worker ubuntu@100.x.x.11 --worker ubuntu@100.x.x.12"
