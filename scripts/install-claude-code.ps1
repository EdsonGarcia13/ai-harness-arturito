<#
.SYNOPSIS
  Build Arturito and install its 5 bilingual skills for Claude Code, plus register (or print) the MCP server.
  Pass -Full to also install EmbeddingGemma 2 + Python deps and pass ARTURITO_PYTHON / ARTURITO_MODEL_DIR.
.EXAMPLE
  .\scripts\install-claude-code.ps1 -Full -Profile "C:\work\my-project-harness\my-project.profile.json"
  .\scripts\install-claude-code.ps1 -Full -Profile "C:\work\my-project-harness\my-project.profile.json" -RegisterMcp
#>
[CmdletBinding()]
param(
    [string]$Profile = "",
    [switch]$Full,
    [switch]$RegisterMcp,
    [string]$ModelDir = (Join-Path $env:USERPROFILE ".arturito-models"),
    [string]$Python = "",
    [string]$GoExe = "go",
    [string]$InstallRoot = (Join-Path $env:USERPROFILE ".claude\arturito")
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$binPath = Join-Path $InstallRoot "bin\harness.exe"
$claudeSkills = Join-Path $env:USERPROFILE ".claude\skills"

if ($Full) {
    Write-Host "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..." -ForegroundColor Cyan
    $setupParams = @{ ModelDir = $ModelDir; PersistEnv = $true }
    if ($Python) { $setupParams["Python"] = $Python }
    & (Join-Path $PSScriptRoot "setup-semantic.ps1") @setupParams
    if ($LASTEXITCODE -ne 0) { throw "setup-semantic.ps1 failed" }
}

New-Item -ItemType Directory -Force -Path (Split-Path -Parent $binPath), $claudeSkills | Out-Null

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
    $dst = Join-Path $claudeSkills $skill
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    Copy-Item $src $dst -Recurse -Force
}

$profileDisplay = if ($Profile) { (Resolve-Path $Profile).Path } else { "C:\path\to\my-project.profile.json" }
$mcpArgs = @("mcp", "add", "--scope", "user", "arturito")
if ($env:ARTURITO_PYTHON -and $env:ARTURITO_MODEL_DIR) {
    $mcpArgs += @("-e", "ARTURITO_PYTHON=$($env:ARTURITO_PYTHON)", "-e", "ARTURITO_MODEL_DIR=$($env:ARTURITO_MODEL_DIR)")
}
$mcpArgs += @("--", $binPath, "mcp", "--profile", $profileDisplay)

if ($RegisterMcp) {
    $claudeCmd = Get-Command claude -ErrorAction SilentlyContinue
    if (-not $claudeCmd) {
        throw "Claude Code CLI ('claude') not found in PATH. Run the printed command manually once installed."
    }
    Write-Host "[Arturito] Registering MCP server in Claude Code..." -ForegroundColor Cyan
    & $claudeCmd.Source @mcpArgs
    if ($LASTEXITCODE -ne 0) { throw "claude mcp add failed" }
}

Write-Host ""
Write-Host "Bzz-click! Installed Arturito binary + 5 bilingual skills into $claudeSkills" -ForegroundColor Green
if (-not $RegisterMcp) {
    Write-Host "Register the MCP server in Claude Code (toggle or inspect anytime with /mcp):"
    Write-Host ""
    $cmdLine = "claude " + (($mcpArgs | ForEach-Object { if ($_ -match '\s') { "`"$_`"" } else { $_ } }) -join " ")
    Write-Host "  $cmdLine"
}
