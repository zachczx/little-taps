param(
    [ValidateSet('cli', 'app', 'all')]
    [string]$Target = 'cli',
    [switch]$Check
)

$ErrorActionPreference = 'Stop'

function Invoke-Checked {
    param([string]$Command, [string[]]$Arguments)
    & $Command @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Command failed with exit code $LASTEXITCODE"
    }
}

$repositoryPath = [IO.Path]::GetFullPath($PSScriptRoot)
$scratchPath = [IO.Path]::GetFullPath((Join-Path $repositoryPath '.tmp/build'))
$lockPath = Join-Path $repositoryPath '.tmp/build.lock'
if (-not $scratchPath.StartsWith($repositoryPath + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
    throw 'Build scratch directory must be inside the repository'
}

function Assert-ScratchDirectory {
    foreach ($pathToCheck in @((Join-Path $repositoryPath '.tmp'), $scratchPath, $lockPath)) {
        if ((Test-Path -LiteralPath $pathToCheck) -and ((Get-Item -LiteralPath $pathToCheck -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw 'Build scratch directory must not follow a filesystem link'
        }
    }
}

$previousLocation = Get-Location
$buildLock = $null
$previousEnvironment = @{}
foreach ($name in @('GOTMPDIR', 'TEMP', 'TMP')) {
    $previousEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}

try {
    Set-Location -LiteralPath $repositoryPath
    Assert-ScratchDirectory
    New-Item -ItemType Directory -Path (Join-Path $repositoryPath '.tmp') -Force | Out-Null
    try {
        $buildLock = [IO.File]::Open($lockPath, [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
    } catch [IO.IOException] {
        throw 'Another build owns the repository scratch directory. Wait for it to finish, then retry.'
    }
    if (Test-Path -LiteralPath $scratchPath) {
        Remove-Item -LiteralPath $scratchPath -Recurse -Force
    }
    New-Item -ItemType Directory -Path $scratchPath -Force | Out-Null
    foreach ($name in @('GOTMPDIR', 'TEMP', 'TMP')) {
        [Environment]::SetEnvironmentVariable($name, $scratchPath, 'Process')
    }
    New-Item -ItemType Directory -Path (Join-Path $repositoryPath 'build/bin') -Force | Out-Null

    # The app target leaves the shared packages' tests to the cli target.
    if ($Check -and $Target -in @('cli', 'all')) {
        Invoke-Checked -Command 'go' -Arguments @('test', './...')
        Invoke-Checked -Command 'go' -Arguments @('vet', './...')
    }
    if ($Target -in @('cli', 'all')) {
        Invoke-Checked -Command 'go' -Arguments @('build', '-o', 'build/bin/little-taps-cli.exe', './cmd/little-taps-cli')
    }
    if ($Target -in @('app', 'all')) {
        Invoke-Checked -Command 'pnpm' -Arguments @('--dir', 'frontend', 'install', '--frozen-lockfile')
        if ($Check) {
            Invoke-Checked -Command 'pnpm' -Arguments @('--dir', 'frontend', 'lint')
        }
        Invoke-Checked -Command 'wails' -Arguments @('build')
        if ($Check) {
            # Only these packages change with the desktop tag.
            Invoke-Checked -Command 'go' -Arguments @('test', '-tags', 'desktop', '.', './internal/desktop')
            Invoke-Checked -Command 'go' -Arguments @('vet', '-tags', 'desktop', './...')
        }
    }
} finally {
    try {
        foreach ($name in @('GOTMPDIR', 'TEMP', 'TMP')) {
            [Environment]::SetEnvironmentVariable($name, $previousEnvironment[$name], 'Process')
        }
        Set-Location -LiteralPath $previousLocation.Path
        if ($null -ne $buildLock) {
            Assert-ScratchDirectory
            if (Test-Path -LiteralPath $scratchPath) {
                Remove-Item -LiteralPath $scratchPath -Recurse -Force
            }
        }
    } finally {
        if ($null -ne $buildLock) {
            $buildLock.Dispose()
        }
    }
}
