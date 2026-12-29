param([Parameter(Mandatory)][string]$CliDir)

$ErrorActionPreference = 'Stop'
$bundle = 'gui\build\windows\x64\runner\Release'
foreach ($file in 'synlink.exe', 'synlink_core.dll', 'flutter_windows.dll', 'data\app.so', 'data\icudtl.dat') {
    if (!(Get-Item -LiteralPath "$bundle\$file").Length) { throw "Missing or empty $file" }
}

# Ship the app-local runtime so a fresh Windows installation can run Flutter.
$vswhere = "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe"
$runtime = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Redist.14.Latest `
    -find 'VC\Redist\MSVC\*\x64\Microsoft.VC*.CRT\msvcp140.dll' | Select-Object -First 1
if (!$runtime) { throw 'Visual C++ x64 runtime not found.' }

$script = Join-Path $PSScriptRoot 'windows.iss'
ISCC.exe /Q "/DCrtDir=$(Split-Path -Parent $runtime)" $script
if ($LASTEXITCODE) { throw 'Failed to build the Windows app installer.' }
ISCC.exe /Q /DCLI "/DCliDir=$CliDir" $script
if ($LASTEXITCODE) { throw 'Failed to build the Windows CLI installer.' }
