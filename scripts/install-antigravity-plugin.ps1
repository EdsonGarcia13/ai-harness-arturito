<#
.SYNOPSIS
  Build and install the Arturito Antigravity Plugin (Skills + Read-Only MCP + Mascot MCP App UI).
  Pass -Full to also install EmbeddingGemma 2 + Python deps and wire ARTURITO_PYTHON / ARTURITO_MODEL_DIR automatically.
.EXAMPLE
  .\scripts\install-antigravity-plugin.ps1
  .\scripts\install-antigravity-plugin.ps1 -Full
  .\scripts\install-antigravity-plugin.ps1 -Full -Profile "C:\work\my-project-harness\my-project.profile.json"
#>
[CmdletBinding()]
param(
    [string]$Profile = "",
    [switch]$Full,
    [string]$ModelDir = (Join-Path $env:USERPROFILE ".arturito-models"),
    [string]$Python = "",
    [string]$GoExe = "go",
    [string]$PluginRoot = (Join-Path $env:USERPROFILE ".gemini\config\plugins\arturito")
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$binDir = Join-Path $PluginRoot "bin"
$assetsDir = Join-Path $PluginRoot "assets"
$skillsDir = Join-Path $PluginRoot "skills"

if ($Full) {
    Write-Host "[Arturito] Running Full semantic setup (EmbeddingGemma 2 + Python deps)..." -ForegroundColor Cyan
    $setupParams = @{ ModelDir = $ModelDir; PersistEnv = $true }
    if ($Python) { $setupParams["Python"] = $Python }
    & (Join-Path $PSScriptRoot "setup-semantic.ps1") @setupParams
    if ($LASTEXITCODE -ne 0) { throw "setup-semantic.ps1 failed" }
}

New-Item -ItemType Directory -Force -Path $binDir, $assetsDir, $skillsDir | Out-Null

Write-Host "[Arturito] Building harness.exe into $binDir ..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
    & $GoExe build -o (Join-Path $binDir "harness.exe") ./cmd/harness
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

Copy-Item (Join-Path $repoRoot "plugins\antigravity\arturito\plugin.json") (Join-Path $PluginRoot "plugin.json") -Force
Copy-Item (Join-Path $repoRoot "plugins\antigravity\arturito\README.md") (Join-Path $PluginRoot "README.md") -Force
Copy-Item (Join-Path $repoRoot "docs\assets\arturito-mascot.jpg") (Join-Path $assetsDir "logo.jpg") -Force

foreach ($skill in @("arturito", "sync-to-kafka", "legacy-characterize", "lang-migration")) {
    $src = Join-Path $repoRoot ".agents\skills\$skill"
    $dst = Join-Path $skillsDir $skill
    if (Test-Path $dst) { Remove-Item -Recurse -Force $dst }
    Copy-Item $src $dst -Recurse -Force
}

$exePath = (Resolve-Path (Join-Path $binDir "harness.exe")).Path
$serverEntry = [ordered]@{
    command = $exePath
    args    = @('mcp', '--plugin-data', '${PLUGIN_DATA}')
}

$envMap = [ordered]@{}
if ($Profile) {
    $envMap["ARTURITO_PROFILE"] = (Resolve-Path $Profile).Path
}
if ($env:ARTURITO_PYTHON -and $env:ARTURITO_MODEL_DIR) {
    $envMap["ARTURITO_PYTHON"] = $env:ARTURITO_PYTHON
    $envMap["ARTURITO_MODEL_DIR"] = $env:ARTURITO_MODEL_DIR
}
if ($envMap.Count -gt 0) {
    $serverEntry["env"] = $envMap
}

$mcpConfig = [ordered]@{
    mcpServers = [ordered]@{
        arturito = $serverEntry
    }
}
$mcpJson = $mcpConfig | ConvertTo-Json -Depth 6
[System.IO.File]::WriteAllText((Join-Path $PluginRoot "mcp_config.json"), $mcpJson + "`n", (New-Object System.Text.UTF8Encoding($false)))

Write-Host ""
Write-Host "Bzz-click! Installed Arturito Antigravity Plugin at: $PluginRoot" -ForegroundColor Green
if ($envMap.Contains("ARTURITO_MODEL_DIR")) {
    Write-Host "Mode: FULL (Go + EmbeddingGemma 2 semantic search + SQLite vector cache)" -ForegroundColor Cyan
} else {
    Write-Host "Mode: CORE (pure Go; re-run with -Full to enable EmbeddingGemma 2)" -ForegroundColor Cyan
}
Write-Host "Open Customizations in Antigravity to toggle Arturito On/Off live (no restart needed)."
