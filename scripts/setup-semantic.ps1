<#
.SYNOPSIS
  One-command setup for Arturito's local semantic search (EmbeddingGemma 2 ONNX + Python deps).
.DESCRIPTION
  Installs pinned Python packages (numpy, onnxruntime, tokenizers) into <ModelDir>\packages,
  downloads the 3 SHA-256-pinned EmbeddingGemma 2 ONNX files into <ModelDir>\gemma2,
  verifies every digest, and checks Python's built-in sqlite3 module.
.EXAMPLE
  .\scripts\setup-semantic.ps1
  .\scripts\setup-semantic.ps1 -ModelDir "C:\arturito-models" -PersistEnv
#>
[CmdletBinding()]
param(
    [string]$ModelDir = (Join-Path $env:USERPROFILE ".arturito-models"),
    [string]$Python = "",
    [switch]$SkipPackages,
    [switch]$PersistEnv
)

$ErrorActionPreference = "Stop"

function Resolve-PythonExe {
    param([string]$Requested)
    if ($Requested) {
        if (-not (Test-Path $Requested)) {
            throw "Python executable not found at: $Requested"
        }
        return (Resolve-Path $Requested).Path
    }
    $cmd = Get-Command python -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
    $cmd3 = Get-Command python3 -ErrorAction SilentlyContinue
    if ($cmd3) { return $cmd3.Source }
    throw "Python 3.11+ not found in PATH. Install Python 3.12 (https://www.python.org/downloads/) or pass -Python <path>."
}

$pyExe = Resolve-PythonExe -Requested $Python
Write-Host "[Arturito] Using Python: $pyExe" -ForegroundColor Cyan

# Verify Python >= 3.11 and built-in sqlite3 support.
$verCheck = & $pyExe -c "import sys, sqlite3; assert sys.version_info >= (3, 11), sys.version; print(f'{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro} (sqlite3 {sqlite3.sqlite_version})')"
if ($LASTEXITCODE -ne 0) {
    throw "Python 3.11+ with built-in sqlite3 is required."
}
Write-Host "[Arturito] Python verified: $verCheck" -ForegroundColor Green

$absModelDir = [System.IO.Path]::GetFullPath($ModelDir)
$gemmaDir = Join-Path $absModelDir "gemma2"
$pkgDir = Join-Path $absModelDir "packages"
New-Item -ItemType Directory -Force -Path $gemmaDir, $pkgDir | Out-Null

if (-not $SkipPackages) {
    Write-Host "[Arturito] Installing pinned Python packages into $pkgDir ..." -ForegroundColor Cyan
    & $pyExe -m pip install --upgrade --target $pkgDir numpy==2.3.5 onnxruntime==1.23.2 tokenizers==0.22.1
    if ($LASTEXITCODE -ne 0) {
        throw "pip install failed. Ensure pip is available and Python 3.11/3.12 is used."
    }
}

$rev = "daa72c51243991dfcaf9f9137d2c573d8f7790c0"
$baseUrl = "https://huggingface.co/onnx-community/embeddinggemma-2-ONNX/resolve/$rev"
$assets = @(
    @{
        Name   = "tokenizer.json"
        Url    = "$baseUrl/tokenizer.json"
        Sha256 = "4d777ef5bdc1aa36227abdfb77c3e49e7b9c892d16e1b6bda41c393504828be4"
    },
    @{
        Name   = "model_quantized.onnx"
        Url    = "$baseUrl/onnx/model_quantized.onnx"
        Sha256 = "d06edd601f851c633a2519304cbeb8dc6170d7ceb61b436625c17fb9b6e74953"
    },
    @{
        Name   = "model_quantized.onnx_data"
        Url    = "$baseUrl/onnx/model_quantized.onnx_data"
        Sha256 = "278a7ff1248c3618e4bd11a607fc54f7bdc7778854230f3956d3f86bd9db4f3b"
    }
)

foreach ($asset in $assets) {
    $dest = Join-Path $gemmaDir $asset.Name
    $needsDownload = $true
    if (Test-Path $dest) {
        $existingHash = (Get-FileHash -Path $dest -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($existingHash -eq $asset.Sha256) {
            Write-Host "[Arturito] Verified existing $($asset.Name)" -ForegroundColor Green
            $needsDownload = $false
        } else {
            Write-Host "[Arturito] Hash mismatch on existing $($asset.Name), re-downloading..." -ForegroundColor Yellow
        }
    }
    if ($needsDownload) {
        Write-Host "[Arturito] Downloading $($asset.Name)..." -ForegroundColor Cyan
        $tmp = "$dest.tmp"
        Invoke-WebRequest -Uri $asset.Url -OutFile $tmp -UseBasicParsing
        $actualHash = (Get-FileHash -Path $tmp -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actualHash -ne $asset.Sha256) {
            Remove-Item $tmp -Force -ErrorAction SilentlyContinue
            throw "SHA-256 verification failed for $($asset.Name). Expected $($asset.Sha256), got $actualHash"
        }
        Move-Item -Path $tmp -Destination $dest -Force
        Write-Host "[Arturito] Verified $($asset.Name) ($($asset.Sha256.Substring(0,12))...)" -ForegroundColor Green
    }
}

# Smoke-test Python imports from the isolated packages directory.
& $pyExe -I -B -c "import sys; sys.path.insert(0, sys.argv[1]); import numpy, onnxruntime, tokenizers, sqlite3; print('OK:', numpy.__version__, onnxruntime.__version__, tokenizers.__version__)" $pkgDir
if ($LASTEXITCODE -ne 0) {
    throw "Python runtime smoke check failed."
}

$env:ARTURITO_PYTHON = $pyExe
$env:ARTURITO_MODEL_DIR = $absModelDir

if ($PersistEnv) {
    [Environment]::SetEnvironmentVariable("ARTURITO_PYTHON", $pyExe, "User")
    [Environment]::SetEnvironmentVariable("ARTURITO_MODEL_DIR", $absModelDir, "User")
    Write-Host "[Arturito] Saved ARTURITO_PYTHON and ARTURITO_MODEL_DIR to your User environment variables." -ForegroundColor Green
}

Write-Host ""
Write-Host "Bzz-click! Full local semantic search is ready." -ForegroundColor Cyan
Write-Host "Environment variables for this session:"
Write-Host "  `$env:ARTURITO_PYTHON    = `"$pyExe`""
Write-Host "  `$env:ARTURITO_MODEL_DIR = `"$absModelDir`""
Write-Host ""
Write-Host "Next steps:"
Write-Host "  .\bin\harness.exe init ..\my-project-harness --name my-project --semantic"
Write-Host "  .\bin\harness.exe index --profile ..\my-project-harness\my-project.profile.json"
