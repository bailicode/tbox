$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot

$origGOOS = $env:GOOS
$origGOARCH = $env:GOARCH
$origCGO = $env:CGO_ENABLED
$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("saber-check-" + [System.Guid]::NewGuid().ToString("N"))

try {
    Write-Host "==> [1/5] Guardrail scan: checking internal/ for forbidden os.Exit / log.Fatal..."
    if (Test-Path "internal") {
        $goFiles = @(Get-ChildItem -Path "internal" -Recurse -Filter "*.go" -File | Where-Object { $_.Name -notlike "*_test.go" })
        $violations = @()
        foreach ($f in $goFiles) {
            $lineNum = 0
            foreach ($line in [System.IO.File]::ReadLines($f.FullName)) {
                $lineNum++
                if ($line -match 'os\.Exit\(' -or $line -match 'log\.Fatal') {
                    $rel = [System.IO.Path]::GetRelativePath($repoRoot, $f.FullName)
                    $violations += "${rel}:${lineNum}: $($line.Trim())"
                }
            }
        }
        if ($violations.Count -gt 0) {
            Write-Host "[FAIL] Guardrail violation in internal/ (forbidden os.Exit or log.Fatal):" -ForegroundColor Red
            $violations | ForEach-Object { Write-Host "  $_" -ForegroundColor Red }
            exit 1
        }
    }

    Write-Host "==> [2/5] Checking formatting (gofmt -l .)..."
    $unformatted = @(& gofmt -l . | Where-Object { $_ -and $_.Trim() -ne "" })
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    if ($unformatted.Count -gt 0) {
        Write-Host "[FAIL] Unformatted Go files detected:" -ForegroundColor Red
        $unformatted | ForEach-Object { Write-Host "  $_" -ForegroundColor Red }
        exit 1
    }

    Write-Host "==> [3/5] Running go vet ./..."
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "==> [4/5] Running go test -count=1 ./..."
    & go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "==> [5/5] Verifying CGO_ENABLED=0 cross-compilation across 6 targets..."
    New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null
    $targets = @(
        @{ GOOS = "windows"; GOARCH = "amd64"; Ext = ".exe" },
        @{ GOOS = "windows"; GOARCH = "arm64"; Ext = ".exe" },
        @{ GOOS = "linux";   GOARCH = "amd64"; Ext = "" },
        @{ GOOS = "linux";   GOARCH = "arm64"; Ext = "" },
        @{ GOOS = "darwin";  GOARCH = "amd64"; Ext = "" },
        @{ GOOS = "darwin";  GOARCH = "arm64"; Ext = "" }
    )
    $env:CGO_ENABLED = "0"
    foreach ($t in $targets) {
        $env:GOOS = $t.GOOS
        $env:GOARCH = $t.GOARCH
        $outBin = Join-Path $tmpDir ("saber-" + $t.GOOS + "-" + $t.GOARCH + $t.Ext)
        Write-Host "    Building $($t.GOOS)/$($t.GOARCH)..."
        & go build -trimpath -ldflags "-s -w" -o $outBin ./cmd/saber
        if ($LASTEXITCODE -ne 0) {
            Write-Host "[FAIL] Cross-build failed for $($t.GOOS)/$($t.GOARCH)" -ForegroundColor Red
            exit $LASTEXITCODE
        }
    }

    Write-Host "[PASS] All Saber strict checks passed." -ForegroundColor Green
    exit 0
}
finally {
    $env:GOOS = $origGOOS
    $env:GOARCH = $origGOARCH
    $env:CGO_ENABLED = $origCGO
    if (Test-Path $tmpDir) {
        Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    }
    Pop-Location
}
