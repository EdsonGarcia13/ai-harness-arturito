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
    [string]$SharedLibrary = "",
    [switch]$Full,
    [string]$ModelDir = (Join-Path $env:USERPROFILE ".arturito-models"),
    [string]$Python = "",
    [string]$GoExe = "go",
    [string]$PluginRoot = (Join-Path $env:USERPROFILE ".gemini\config\plugins\arturito")
)

$ErrorActionPreference = "Stop"
if ($Profile -and $SharedLibrary) {
    throw "Cannot combine -Profile and -SharedLibrary: omit -Profile to use the shared project switcher, or use Link Profile in the dashboard."
}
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

$targetExe = Join-Path $binDir "harness.exe"
$tempBuild = Join-Path ([System.IO.Path]::GetTempPath()) ("arturito-harness-build-" + $PID + ".exe")
$stagedExe = Join-Path $binDir ("harness.exe.new." + $PID)
$backupExe = Join-Path $binDir ("harness.exe.old." + $PID)

Write-Host "[Arturito] Building harness.exe in temp staging..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
    & $GoExe build -o $tempBuild ./cmd/harness
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Pop-Location
}

# Clean up any unlocked backup binaries from previous hot-updates.
Get-ChildItem -Path $binDir -Filter "harness.exe.*" -ErrorAction SilentlyContinue | ForEach-Object {
    Remove-Item -LiteralPath $_.FullName -Force -ErrorAction SilentlyContinue
}
if (Test-Path (Join-Path $binDir "harness.exe~")) {
    Remove-Item -LiteralPath (Join-Path $binDir "harness.exe~") -Force -ErrorAction SilentlyContinue
}

# Stage onto the same volume as $targetExe and swap in milliseconds so a running
# Antigravity MCP server never sees a missing or half-written harness.exe.
Write-Host "[Arturito] Installing harness.exe into $binDir ..." -ForegroundColor Cyan
try {
    Move-Item -LiteralPath $tempBuild -Destination $stagedExe -Force
    $movedBackup = $false
    if (Test-Path -LiteralPath $targetExe) {
        try {
            Move-Item -LiteralPath $stagedExe -Destination $targetExe -Force -ErrorAction Stop
        } catch {
            # On Windows, a running .exe cannot be overwritten directly, but NTFS allows renaming it.
            Move-Item -LiteralPath $targetExe -Destination $backupExe -Force -ErrorAction Stop
            $movedBackup = $true
            try {
                Move-Item -LiteralPath $stagedExe -Destination $targetExe -Force -ErrorAction Stop
            } catch {
                if ($movedBackup -and (Test-Path -LiteralPath $backupExe) -and -not (Test-Path -LiteralPath $targetExe)) {
                    Move-Item -LiteralPath $backupExe -Destination $targetExe -Force -ErrorAction SilentlyContinue
                }
                throw
            }
        }
    } else {
        Move-Item -LiteralPath $stagedExe -Destination $targetExe -Force -ErrorAction Stop
    }
    if ($movedBackup) {
        Remove-Item -LiteralPath $backupExe -Force -ErrorAction SilentlyContinue
    }
} finally {
    if (Test-Path -LiteralPath $tempBuild) { Remove-Item -LiteralPath $tempBuild -Force -ErrorAction SilentlyContinue }
    if (Test-Path -LiteralPath $stagedExe) { Remove-Item -LiteralPath $stagedExe -Force -ErrorAction SilentlyContinue }
}

Copy-Item (Join-Path $repoRoot "plugins\antigravity\arturito\plugin.json") (Join-Path $PluginRoot "plugin.json") -Force
Copy-Item (Join-Path $repoRoot "plugins\antigravity\arturito\README.md") (Join-Path $PluginRoot "README.md") -Force
Copy-Item (Join-Path $repoRoot "docs\assets\arturito-mascot.jpg") (Join-Path $assetsDir "logo.jpg") -Force

Push-Location $repoRoot
try {
    & $GoExe run ./cmd/installskills (Join-Path $repoRoot ".agents/skills") $skillsDir
    if ($LASTEXITCODE -ne 0) { throw "skill installation failed" }
} finally {
    Pop-Location
}

$exePath = (Resolve-Path (Join-Path $binDir "harness.exe")).Path
$pluginDataArg = if ($SharedLibrary) {
    New-Item -ItemType Directory -Force -Path $SharedLibrary | Out-Null
    (Resolve-Path $SharedLibrary).Path
} else {
    '${PLUGIN_DATA}'
}
$serverEntry = [ordered]@{
    command = $exePath
    args    = @('mcp', '--plugin-data', $pluginDataArg)
}

$envMap = [ordered]@{}
if ($SharedLibrary) {
    $envMap["ARTURITO_HOST"] = "antigravity"
}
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
$mcpJson = ($mcpConfig | ConvertTo-Json -Depth 6) + "`n"
$mcpConfigPath = Join-Path $PluginRoot "mcp_config.json"
$mcpTmpPath = Join-Path $PluginRoot ("mcp_config.json.tmp." + $PID)
[System.IO.File]::WriteAllText($mcpTmpPath, $mcpJson, (New-Object System.Text.UTF8Encoding($false)))
Move-Item -LiteralPath $mcpTmpPath -Destination $mcpConfigPath -Force

Write-Host ""
Write-Host "Bzz-click! Installed Arturito Antigravity Plugin at: $PluginRoot" -ForegroundColor Green
if ($envMap.Contains("ARTURITO_MODEL_DIR")) {
    Write-Host "Mode: FULL (Go + EmbeddingGemma 2 semantic search + SQLite vector cache)" -ForegroundColor Cyan
} else {
    Write-Host "Mode: CORE (pure Go; re-run with -Full to enable EmbeddingGemma 2)" -ForegroundColor Cyan
}
Write-Host "Open Customizations in Antigravity to toggle Arturito On/Off live (no restart needed)."
