# Exercise setup, upgrade and removal on the disposable Windows runner.
$ErrorActionPreference = 'Stop'
$initialPath = [string][Environment]::GetEnvironmentVariable('Path', 'User')

function Invoke-SilentSetup([string]$File, [string[]]$Options = @()) {
    $arguments = @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART') + $Options
    $result = Start-Process -FilePath $File -ArgumentList $arguments -WindowStyle Hidden -Wait -PassThru
    if ($result.ExitCode) { throw "$File exited with code $($result.ExitCode)" }
}

foreach ($client in 'app', 'cli') {
    $setup = if ($client -eq 'cli') {
        "dist\synlink-cli-$env:VERSION-windows-setup.exe"
    } else {
        "dist\synlink-$env:VERSION-windows-amd64-setup.exe"
    }
    $dir = Join-Path $env:RUNNER_TEMP "Synlink $client"
    Invoke-SilentSetup $setup "/DIR=`"$dir`""
    foreach ($file in 'synlink.exe', 'LICENSE', 'THIRD-PARTY-NOTICES') {
        if (!(Get-Item -LiteralPath "$dir\$file").Length) { throw "Missing or empty $file" }
    }
    if ($client -eq 'cli') {
        Invoke-SilentSetup $setup
        if ((& "$dir\synlink.exe" --version) -ne "synlink $env:VERSION") { throw 'Incorrect CLI version.' }
        $paths = [Environment]::GetEnvironmentVariable('Path', 'User') -split ';'
        if (@($paths -eq $dir).Count -ne 1) { throw 'Expected one CLI entry on PATH.' }
    } else {
        foreach ($file in 'synlink_core.dll', 'flutter_windows.dll', 'msvcp140.dll', 'data\app.so', 'data\flutter_assets\AssetManifest.bin') {
            if (!(Get-Item -LiteralPath "$dir\$file").Length) { throw "Missing or empty $file" }
        }
    }
    Invoke-SilentSetup "$dir\unins000.exe"
    if (Test-Path -LiteralPath "$dir\synlink.exe") { throw "Failed to remove $client." }
    if ([string][Environment]::GetEnvironmentVariable('Path', 'User') -cne $initialPath) { throw 'Uninstall changed PATH.' }
}
