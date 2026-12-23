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
if (!(Read-Value 'SELECT `Control` FROM `Control` WHERE `Type`=''CheckBox'' AND `Property`=''STARTMENUSHORTCUT''')) {
    throw 'Missing Start menu shortcut checkbox.'
}
if (!(Read-Value 'SELECT `Control` FROM `Control` WHERE `Type`=''CheckBox'' AND `Property`=''DESKTOPSHORTCUT''')) {
    throw 'Missing desktop shortcut checkbox.'
}
$product = Read-Value 'SELECT `Value` FROM `Property` WHERE `Property`=''ProductCode'''
if ($product -notmatch '^\{[A-F0-9-]{36}\}$') { throw 'Invalid MSI product ID.' }
[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($database)
[GC]::Collect()
[GC]::WaitForPendingFinalizers()

$registration = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\karyeet.ytdlp-gui"
$settings = Join-Path $env:USERPROFILE 'AppData\Roaming\fyne\com.github.karyeet.ytdlp-gui'
$icons = Join-Path $env:LOCALAPPDATA 'fyne\com.github.karyeet.ytdlp-gui'
$cache = Join-Path $env:LOCALAPPDATA 'ytdlp-gui'
$download = Join-Path $env:USERPROFILE 'Downloads\ytgui-test-video.mp4'

function Invoke-Msi([string]$Operation, [string[]]$Options = @()) {
    $target = if ($Operation -eq '/x') { $product } else { '"' + $setup + '"' }
    $argsList = @($Operation, $target, '/qn', '/norestart') + $Options
    $process = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argsList -PassThru -Wait -WindowStyle Hidden
    if ($process.ExitCode -ne 0) { throw "msiexec $Operation returned $($process.ExitCode)" }
}

function Assert-Shortcut([string]$Path, [bool]$Expected) {
    if (!$Expected) {
        if (Test-Path -LiteralPath $Path) { throw "Unexpected shortcut $Path" }
        return
    }
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw "Missing shortcut $Path" }
    $shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($Path)
    if ($shortcut.TargetPath -ne $program) { throw "Wrong shortcut target for $Path" }
}

function Assert-Installation([bool]$StartMenu, [bool]$DesktopIcon) {
    if ($engine.ProductState($product) -ne 5 -or $engine.ProductInfo($product, 'AssignmentType') -ne '0') {
        throw 'Missing per-user MSI registration.'
    }
    $expectedCommand = '"{0}\System32\msiexec.exe" /x {1}' -f $env:SystemRoot, $product
    $entry = Get-ItemProperty -LiteralPath $registration
    if ($entry.DisplayName -ne 'yt-dlp GUI' -or $entry.UninstallString -ne $expectedCommand -or
        ($entry.PSObject.Properties['SystemComponent'] -and $entry.SystemComponent -eq 1) -or
        ($entry.PSObject.Properties['NoRemove'] -and $entry.NoRemove -eq 1)) {
        throw 'Missing or hidden Windows Installed apps entry.'
    }
    foreach ($file in Get-ChildItem -LiteralPath $portable -File -Recurse) {
        $dest = Join-Path $installDir ($file.FullName.Substring($portable.Length + 1))
        if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
            throw "Installed file differs from portable package: $($file.Name)"
        }
    }
    Assert-Shortcut $menu $StartMenu
    Assert-Shortcut $desktop $DesktopIcon
}

function Uninstall-App([bool]$KeepFolder = $false) {
    # Use the registered product code, as Windows Settings does.
    Invoke-Msi '/x'
    if (!$KeepFolder -and (Test-Path -LiteralPath $installDir)) { throw 'Install folder still exists.' }
    if ((Get-Content -LiteralPath $download -Raw).Trim() -ne 'keep') { throw 'Uninstall changed a download.' }
    if ($engine.ProductState($product) -eq 5) { throw 'MSI is still registered.' }
    foreach ($path in @($registration, $menu, $desktop, $settings, $icons, $cache, $program, "$installDir\tools", "$installDir\licenses")) {
        if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
    }
}

foreach ($path in @($registration, $installDir, $menu, $desktop, $settings, $icons, $cache, $download)) {
    if (Test-Path -LiteralPath $path) { throw "Refusing to replace existing $path" }
}
[void][IO.Directory]::CreateDirectory((Split-Path -Parent $download))
Set-Content -LiteralPath $download -Value 'keep'
# The default install creates only the Start menu shortcut.
Invoke-Msi '/i'
Assert-Installation -StartMenu $true -DesktopIcon $false
Uninstall-App

Invoke-Msi '/i' @('STARTMENUSHORTCUT=0')
Assert-Installation -StartMenu $false -DesktopIcon $false
Uninstall-App

Invoke-Msi '/i' @('DESKTOPSHORTCUT=1')
Assert-Installation -StartMenu $true -DesktopIcon $true
Uninstall-App

Invoke-Msi '/i' @('STARTMENUSHORTCUT=0', 'DESKTOPSHORTCUT=1')
Assert-Installation -StartMenu $false -DesktopIcon $true
$staging = Join-Path $cache 'updates\.stage-1234'
foreach ($dir in @($settings, $icons, $staging)) { [void][IO.Directory]::CreateDirectory($dir) }
$state = @("$settings\preferences.json", "$icons\icon.png", "$cache\updates\current.json",
    (Join-Path $cache ('updates\' + ('a' * 64) + '.zip')), "$staging\file")
foreach ($path in $state) { Set-Content -LiteralPath $path -Value 'test' }
$sentinel = Join-Path $installDir 'unrelated.txt'
Set-Content -LiteralPath $sentinel -Value 'keep'
Invoke-Msi '/i' @('REINSTALL=ALL', 'REINSTALLMODE=omus', 'STARTMENUSHORTCUT=0', 'DESKTOPSHORTCUT=1')
Assert-Installation -StartMenu $false -DesktopIcon $true
foreach ($path in $state) { if (!(Test-Path -LiteralPath $path)) { throw "Repair removed $path" } }
Uninstall-App -KeepFolder $true
if ((Get-Content -LiteralPath $sentinel -Raw).Trim() -ne 'keep') { throw 'Uninstall changed user data.' }
Write-Output 'Per-user MSI, Installed apps registration, all shortcut choices, repair and cleanup passed.'
