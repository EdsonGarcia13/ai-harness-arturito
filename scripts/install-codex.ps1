<#
.SYNOPSIS
  Build Arturito and install its 5 bilingual skills for Codex App, then print the config.toml MCP block.
  Pass -Full to also install EmbeddingGemma 2 + Python deps and include env vars in the config snippet.
.EXAMPLE
  .\scripts\install-codex.ps1 -Full -Profile "C:\work\my-project-harness\my-project.profile.json"
#>
[CmdletBinding()]
param(
    [string]$Profile = "",
    [switch]$Full,
    [string]$ModelDir = (Join-Path $env:USERPROFILE ".arturito-models"),
    [string]$Python = "",
    [string]$GoExe = "go",
    [string]$InstallRoot = (Join-Path $env:USERPROFILE ".codex\arturito")
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$binPath = Join-Path $InstallRoot "bin\harness.exe"
$codexSkills = Join-Path $env:USERPROFILE ".codex\skills"

if ($Full) {
    Write-Host "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..." -ForegroundColor Cyan
    $setupParams = @{ ModelDir = $ModelDir; PersistEnv = $true }
    if ($Python) { $setupParams["Python"] = $Python }
    & (Join-Path $PSScriptRoot "setup-semantic.ps1") @setupParams
    if ($LASTEXITCODE -ne 0) { throw "setup-semantic.ps1 failed" }
}

New-Item -ItemType Directory -Force -Path (Split-Path -Parent $binPath), $codexSkills | Out-Null

Write-Host "[Arturito] Building harness.exe into $binPath ..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
    & $GoExe build -o $binPath ./cmd/harness
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

foreach ($skill in @("arturito", "code-review", "sync-to-kafka", "legacy-characterize", "lang-migration")) {
    $src = Join-Path $repoRoot ".agents\skills\$skill"
    $dst = Join-Path $codexSkills $skill
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    Copy-Item $src $dst -Recurse -Force
}

$profileDisplay = if ($Profile) { (Resolve-Path $Profile).Path } else { "C:\path\to\my-project.profile.json" }
$escapedBin = $binPath.Replace("\", "\\")
$escapedProf = $profileDisplay.Replace("\", "\\")

Write-Host ""
Write-Host "Bzz-click! Installed Arturito binary + 5 bilingual skills into $codexSkills" -ForegroundColor Green
Write-Host "Add this block to ~/.codex/config.toml when you want MCP enabled (or comment it out to pause):"
Write-Host ""
Write-Host "[mcp_servers.arturito]"
Write-Host "command = `"$escapedBin`""
Write-Host "args = [`"mcp`", `"--profile`", `"$escapedProf`"]"
if ($env:ARTURITO_PYTHON -and $env:ARTURITO_MODEL_DIR) {
    Write-Host ""
    Write-Host "[mcp_servers.arturito.env]"
    Write-Host "ARTURITO_PYTHON = `"$($env:ARTURITO_PYTHON.Replace('\', '\\'))`""
    Write-Host "ARTURITO_MODEL_DIR = `"$($env:ARTURITO_MODEL_DIR.Replace('\', '\\'))`""
}
