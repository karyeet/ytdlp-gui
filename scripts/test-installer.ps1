$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Never install on a developer's machine.
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'Installer tests require a disposable hosted runner.'
}

$setup = (Resolve-Path -LiteralPath 'dist\ytdlp-gui-windows-amd64.msi').Path
$portable = (Resolve-Path -LiteralPath 'bundle').Path
$installDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\yt-dlp GUI'
$desktop = Join-Path ([Environment]::GetFolderPath('DesktopDirectory')) 'yt-dlp GUI.lnk'
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'yt-dlp GUI.lnk'
$program = Join-Path $installDir 'ytdlp-gui.exe'
$engine = New-Object -ComObject WindowsInstaller.Installer
$database = $engine.OpenDatabase($setup, 0)

function Read-Value([string]$Query) {
    $view = $database.OpenView($Query)
    [void]$view.Execute()
    $row = $view.Fetch()
    if ($row) { $row.StringData(1) }
    [void]$view.Close()
}

# Bit 3 of PID_WORDCOUNT declares a package installable with limited privileges.
if (($database.SummaryInformation(0).Property(15) -band 8) -eq 0) { throw 'MSI requires elevation.' }
if (Read-Value 'SELECT `Value` FROM `Property` WHERE `Property`=''ALLUSERS''') { throw 'Machine-wide installation enabled.' }
if (!(Read-Value 'SELECT `Control` FROM `Control` WHERE `Type`=''CheckBox'' AND `Property`=''DESKTOPSHORTCUT''')) {
    throw 'Missing desktop shortcut checkbox.'
}
$product = Read-Value 'SELECT `Value` FROM `Property` WHERE `Property`=''ProductCode'''
if ($product -notmatch '^\{[A-F0-9-]{36}\}

function Invoke-Msi([string]$Operation, [string[]]$Options = @()) {
    $argsList = @($Operation, ('"' + $setup + '"'), '/qn', '/norestart') + $Options
    $process = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argsList -PassThru -Wait -WindowStyle Hidden
    if ($process.ExitCode -ne 0) { throw "msiexec $Operation returned $($process.ExitCode)" }
}

function Assert-Shortcut([string]$Path) {
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw "Missing shortcut $Path" }
    $shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($Path)
    if ($shortcut.TargetPath -ne $program) { throw "Wrong shortcut target for $Path" }
}

function Assert-Installation {
    if ($engine.ProductState($product) -ne 5 -or $engine.ProductInfo($product, 'AssignmentType') -ne '0') {
        throw 'Missing per-user MSI registration.'
    }
    foreach ($file in Get-ChildItem -LiteralPath $portable -File -Recurse) {
        $dest = Join-Path $installDir ($file.FullName.Substring($portable.Length + 1))
        if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
            throw "Installed file differs from portable package: $($file.Name)"
        }
    }
    Assert-Shortcut $menu
}

function Uninstall-App {
    Invoke-Msi '/x'
    if ($engine.ProductState($product) -eq 5) { throw 'MSI is still registered.' }
    foreach ($path in @($menu, $desktop, $program, "$installDir\tools", "$installDir\licenses")) {
        if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
    }
}

foreach ($path in @($installDir, $menu, $desktop)) {
    if (Test-Path -LiteralPath $path) { throw "Refusing to replace existing $path" }
}
Invoke-Msi '/i'
Assert-Installation
if (Test-Path -LiteralPath $desktop) { throw 'Desktop shortcut should be opt-in.' }
Uninstall-App

Invoke-Msi '/i' @('DESKTOPSHORTCUT=1')
Assert-Installation
Assert-Shortcut $desktop
$sentinel = Join-Path $installDir 'unrelated.txt'
Set-Content -LiteralPath $sentinel -Value 'keep'
Invoke-Msi '/i' @('REINSTALL=ALL', 'REINSTALLMODE=omus', 'DESKTOPSHORTCUT=1')
Assert-Installation
Assert-Shortcut $desktop
Uninstall-App
if ((Get-Content -LiteralPath $sentinel -Raw).Trim() -ne 'keep') { throw 'Uninstall changed user data.' }
Write-Output 'Per-user MSI, shortcut choices, repair and uninstall passed.') { throw 'Invalid MSI product ID.' }
[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($database)
[GC]::Collect()
[GC]::WaitForPendingFinalizers()

function Invoke-Msi([string]$Operation, [string[]]$Options = @()) {
    $argsList = @($Operation, ('"' + $setup + '"'), '/qn', '/norestart') + $Options
    $process = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argsList -PassThru -Wait -WindowStyle Hidden
    if ($process.ExitCode -ne 0) { throw "msiexec $Operation returned $($process.ExitCode)" }
}

function Assert-Shortcut([string]$Path) {
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw "Missing shortcut $Path" }
    $shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($Path)
    if ($shortcut.TargetPath -ne $program) { throw "Wrong shortcut target for $Path" }
}

function Assert-Installation {
    if ($engine.ProductState($product) -ne 5 -or $engine.ProductInfo($product, 'AssignmentType') -ne '0') {
        throw 'Missing per-user MSI registration.'
    }
    foreach ($file in Get-ChildItem -LiteralPath $portable -File -Recurse) {
        $dest = Join-Path $installDir ($file.FullName.Substring($portable.Length + 1))
        if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
            throw "Installed file differs from portable package: $($file.Name)"
        }
    }
    Assert-Shortcut $menu
}

function Uninstall-App {
    Invoke-Msi '/x'
    if ($engine.ProductState($product) -eq 5) { throw 'MSI is still registered.' }
    foreach ($path in @($menu, $desktop, $program, "$installDir\tools", "$installDir\licenses")) {
        if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
    }
}

foreach ($path in @($installDir, $menu, $desktop)) {
    if (Test-Path -LiteralPath $path) { throw "Refusing to replace existing $path" }
}
Invoke-Msi '/i'
Assert-Installation
if (Test-Path -LiteralPath $desktop) { throw 'Desktop shortcut should be opt-in.' }
Uninstall-App

Invoke-Msi '/i' @('DESKTOPSHORTCUT=1')
Assert-Installation
Assert-Shortcut $desktop
$sentinel = Join-Path $installDir 'unrelated.txt'
Set-Content -LiteralPath $sentinel -Value 'keep'
Invoke-Msi '/i' @('REINSTALL=ALL', 'REINSTALLMODE=omus', 'DESKTOPSHORTCUT=1')
Assert-Installation
Assert-Shortcut $desktop
Uninstall-App
if ((Get-Content -LiteralPath $sentinel -Raw).Trim() -ne 'keep') { throw 'Uninstall changed user data.' }
Write-Output 'Per-user MSI, shortcut choices, repair and uninstall passed.'
