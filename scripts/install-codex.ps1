<#
.SYNOPSIS
  Build Arturito and install its 4 bilingual skills for Codex App, then print the config.toml MCP block.
.EXAMPLE
  .\scripts\install-codex.ps1 -Profile "C:\work\my-project-harness\my-project.profile.json"
#>
[CmdletBinding()]
param(
    [string]$Profile = "",
    [string]$GoExe = "go",
    [string]$InstallRoot = (Join-Path $env:USERPROFILE ".codex\arturito")
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$binPath = Join-Path $InstallRoot "bin\harness.exe"
$codexSkills = Join-Path $env:USERPROFILE ".codex\skills"

New-Item -ItemType Directory -Force -Path (Split-Path -Parent $binPath), $codexSkills | Out-Null

Write-Host "[Arturito] Building harness.exe into $binPath ..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
    & $GoExe build -o $binPath ./cmd/harness
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

foreach ($skill in @("arturito", "sync-to-kafka", "legacy-characterize", "lang-migration")) {
    $src = Join-Path $repoRoot ".agents\skills\$skill"
    $dst = Join-Path $codexSkills $skill
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    Copy-Item $src $dst -Recurse -Force
}

$profileDisplay = if ($Profile) { (Resolve-Path $Profile).Path } else { "C:\path\to\my-project.profile.json" }
$escapedBin = $binPath.Replace("\", "\\")
$escapedProf = $profileDisplay.Replace("\", "\\")

Write-Host ""
Write-Host "Bzz-click! Installed Arturito binary + 4 skills into $codexSkills" -ForegroundColor Green
Write-Host "Add this block to ~/.codex/config.toml when you want MCP enabled (or omit it for CLI-only mode):"
Write-Host ""
Write-Host "[mcp_servers.arturito]"
Write-Host "command = `"$escapedBin`""
Write-Host "args = [`"mcp`", `"--profile`", `"$escapedProf`"]"
