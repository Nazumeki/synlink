# Run from a Windows developer shell with Go and Flutter on PATH.
[CmdletBinding()]
param([string]$ZigPath)

$ErrorActionPreference = 'Stop'
Push-Location (Join-Path $PSScriptRoot '..')
try {
    # Flutter runs build hooks with a filtered environment. Capture only the
    # paths the native build needs, never the whole environment or proxy URLs.
    $tools = go env -json GOMODCACHE GOCACHE | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Could not read the Go cache paths.' }
    if (-not $ZigPath) {
        $ZigPath = (Get-Command zig.exe -ErrorAction SilentlyContinue).Source
    }
    if (-not $ZigPath -and (Test-Path -LiteralPath '.native-tools.json')) {
        $saved = (Get-Content -LiteralPath '.native-tools.json' -Raw -Encoding UTF8 | ConvertFrom-Json).zig
        if ($saved -and (Test-Path -LiteralPath $saved -PathType Leaf)) { $ZigPath = $saved }
    }
    if (-not $ZigPath) {
        $cache = Join-Path $env:LOCALAPPDATA 'SynlinkDev'
        $name = 'zig-x86_64-windows-0.17.1'
        $ZigPath = Join-Path $cache "$name\zig.exe"
        if (-not (Test-Path -LiteralPath $ZigPath)) {
            New-Item -ItemType Directory -Path $cache -Force | Out-Null
            $zip = Join-Path $cache "$name.zip"
            Write-Output 'Downloading Zig 0.17.1 for the Windows native build...'
            Invoke-WebRequest "https://ziglang.org/download/0.17.1/$name.zip" -OutFile $zip -UseBasicParsing
            if ((Get-FileHash -LiteralPath $zip).Hash -ne 'b03f477a1943673e02aca0f570e8030dffd536ce1f45cbc4d3326ec31159562e') {
                throw 'Unexpected Zig archive checksum'
            }
            Expand-Archive -LiteralPath $zip -DestinationPath $cache
            Remove-Item -LiteralPath $zip
        }
    }
    if (-not (Test-Path -LiteralPath $ZigPath -PathType Leaf)) { throw "Missing Zig at $ZigPath" }
    $tools | Add-Member -NotePropertyName zig -NotePropertyValue (Resolve-Path -LiteralPath $ZigPath).Path
    go mod download
    if ($LASTEXITCODE -ne 0) { throw 'Go could not download the modules listed in go.mod.' }

    # Let Flutter resolve the plugins, then create directory junctions. Windows
    # supports these without administrator privileges or Developer Mode.
    $windows = $env:FLUTTER_WINDOWS
    $linux = $env:FLUTTER_LINUX
    try {
        $env:FLUTTER_WINDOWS = 'false'
        $env:FLUTTER_LINUX = 'false'
        flutter pub get --enforce-lockfile
        if ($LASTEXITCODE -ne 0) { throw 'Flutter dependency resolution failed.' }
    } finally {
        $env:FLUTTER_WINDOWS = $windows
        $env:FLUTTER_LINUX = $linux
    }

    $plugins = (Get-Content -LiteralPath '.flutter-plugins-dependencies' -Raw -Encoding UTF8 | ConvertFrom-Json).plugins
    foreach ($platform in 'windows', 'linux') {
        $dir = "$platform\flutter\ephemeral\.plugin_symlinks"
        New-Item -ItemType Directory -Path $dir -Force | Out-Null
        foreach ($plugin in $plugins.$platform) {
            $link = Join-Path $dir $plugin.name
            $target = (Resolve-Path -LiteralPath $plugin.path).Path
            $item = Get-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue
            if ($item) {
                if ($item.LinkType -notin 'Junction', 'SymbolicLink') { throw "Expected a plugin link at $link" }
                if ($item.Target -eq $target) { continue }
                [IO.Directory]::Delete($item.FullName)
            }
            New-Item -ItemType Junction -Path $link -Target $target | Out-Null
        }
    }
    [IO.File]::WriteAllText((Join-Path $PWD '.native-tools.json'), ($tools | ConvertTo-Json))
    Write-Output 'Ready. Run flutter build windows from gui.'
} finally {
    Pop-Location
}
