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
# A modal progress window would block ExecuteAction and freeze installation.
$bar = Read-Value 'SELECT `Control` FROM `Control` WHERE `Dialog_`=''Progress'' AND `Type`=''ProgressBar'''
$attributes = Read-Value 'SELECT `Attributes` FROM `Dialog` WHERE `Dialog`=''Progress'''
$show = Read-Value 'SELECT `Sequence` FROM `InstallUISequence` WHERE `Action`=''Progress'''
$execute = Read-Value 'SELECT `Sequence` FROM `InstallUISequence` WHERE `Action`=''ExecuteAction'''
if (!$bar -or ([int]$attributes -band 3) -ne 1 -or [int]$show -le 0 -or [int]$show -ge [int]$execute) {
    throw 'Missing visible, modeless installation progress dialog.'
}
$mapped = Read-Value 'SELECT `Control_` FROM `EventMapping` WHERE `Dialog_`=''Progress'' AND `Event`=''SetProgress'' AND `Attribute`=''Progress'''
if ($mapped -ne $bar) { throw 'Progress bar is not subscribed to Windows Installer progress.' }
if (!(Read-Value 'SELECT `Control_` FROM `EventMapping` WHERE `Dialog_`=''Progress'' AND `Event`=''ActionText'' AND `Attribute`=''Text''')) {
    throw 'Missing installer status messages.'
}
$version = Read-Value 'SELECT `Value` FROM `Property` WHERE `Property`=''ProductVersion'''
$product = Read-Value 'SELECT `Value` FROM `Property` WHERE `Property`=''ProductCode'''
if ($product -notmatch '^\{[A-F0-9-]{36}\}$') { throw 'Invalid MSI product ID.' }
[void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($database)
[GC]::Collect()
[GC]::WaitForPendingFinalizers()

$registration = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\karyeet.ytdlp-gui"
$settings = Join-Path $env:USERPROFILE 'AppData\Roaming\fyne\com.github.karyeet.ytdlp-gui'
$icons = Join-Path $env:LOCALAPPDATA 'fyne\com.github.karyeet.ytdlp-gui'
$queueDir = Join-Path $env:APPDATA 'ytdlp-gui'
$cache = Join-Path $env:LOCALAPPDATA 'ytdlp-gui'
$download = Join-Path $env:USERPROFILE 'Downloads\ytgui-test-video.mp4'

function Invoke-Msi([string]$Operation, [string[]]$Options = @(), [switch]$CheckProgress, [string]$Package = $setup) {
    $target = if ($Operation -eq '/x') { $product } else { '"' + $Package + '"' }
    $argsList = @($Operation, $target, '/norestart') + $Options
    if ($CheckProgress) {
        # Reduced UI runs authored progress dialogs without waiting for button clicks.
        $trace = Join-Path $env:RUNNER_TEMP 'installer-actions.log'
        $argsList += @('/qr', '/lai', ('"' + $trace + '"'))
    } else {
        $argsList += '/qn'
    }
    $process = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argsList -PassThru -WindowStyle Hidden
    if (!$process.WaitForExit(120000)) { throw 'Installer did not finish in two minutes.' }
    if ($process.ExitCode -ne 0) { throw "msiexec $Operation returned $($process.ExitCode)" }
    if ($CheckProgress) {
        # MSI logs the dialog creation as an action and the sequence as status
        # messages. Keep the log private to the runner, even on failure.
        try {
            $created = Select-String -LiteralPath $trace -Quiet -Pattern ': Progress\. Dialog created'
            $started = Select-String -LiteralPath $trace -Quiet -Pattern '^Action start .*: Progress\.'
            if (!$created -and !$started) {
                $actions = @(Select-String -LiteralPath $trace -Pattern '^Action ').Count
                throw "Progress dialog missing from $actions MSI action records."
            }
            Write-Output "Progress dialog created=$created, sequenced=$started"
        } finally {
            Remove-Item -LiteralPath $trace
        }
    }
}

Add-Type -AssemblyName System.Drawing
function Assert-AppIcon([string]$Path) {
    $icon = [Drawing.Icon]::ExtractAssociatedIcon($Path)
    if (!$icon) { throw "Missing application icon in $Path" }
    $image = $icon.ToBitmap()
    try {
        $background = $image.GetPixel($image.Width / 4, $image.Height / 4)
        $arrow = $image.GetPixel($image.Width / 2, $image.Height / 2)
        if ($background.G -lt 100 -or $background.R -gt 40 -or $background.B -gt 100 -or
            $arrow.R -lt 220 -or $arrow.G -lt 220 -or $arrow.B -lt 220) {
            throw "Windows did not extract the green download icon from $Path"
        }
    } finally {
        $image.Dispose()
        $icon.Dispose()
    }
}

function Assert-Shortcut([string]$Path, [bool]$Expected) {
    if (!$Expected) {
        if (Test-Path -LiteralPath $Path) { throw "Unexpected shortcut $Path" }
        return
    }
    if (!(Test-Path -LiteralPath $Path -PathType Leaf)) { throw "Missing shortcut $Path" }
    $shortcut = (New-Object -ComObject WScript.Shell).CreateShortcut($Path)
    if ($shortcut.TargetPath -ne $program) { throw "Wrong shortcut target for $Path" }
    # An empty icon location tells Explorer to use the target's first icon.
    $source = ($shortcut.IconLocation -replace ',\s*0$', '').Trim('"')
    if (!$source) { $source = $shortcut.TargetPath }
    Assert-AppIcon $source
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
    if (!(Test-Path -LiteralPath "$portable\portable.flag") -or (Test-Path -LiteralPath "$installDir\portable.flag")) {
        throw 'Portable mode marker must exist only in the ZIP.'
    }
    foreach ($file in Get-ChildItem -LiteralPath $portable -File -Recurse) {
        if ($file.Name -eq 'portable.flag') { continue }
        $dest = Join-Path $installDir ($file.FullName.Substring($portable.Length + 1))
        if ((Get-FileHash -LiteralPath $dest).Hash -ne (Get-FileHash -LiteralPath $file.FullName).Hash) {
            throw "Installed file differs from portable package: $($file.Name)"
        }
    }
    if ($entry.DisplayIcon -ne $program) { throw 'Wrong Installed apps icon.' }
    Assert-AppIcon $program
    Assert-Shortcut $menu $StartMenu
    Assert-Shortcut $desktop $DesktopIcon
}

function Uninstall-App([bool]$KeepFolder = $false) {
    # Use the registered product code, as Windows Settings does.
    Invoke-Msi '/x'
    if (!$KeepFolder -and (Test-Path -LiteralPath $installDir)) { throw 'Install folder still exists.' }
    if ((Get-Content -LiteralPath $download -Raw).Trim() -ne 'keep') { throw 'Uninstall changed a download.' }
    if ($engine.ProductState($product) -eq 5) { throw 'MSI is still registered.' }
    foreach ($path in @($registration, $menu, $desktop, $settings, $icons, $queueDir, $cache, $program, "$installDir\tools", "$installDir\licenses")) {
        if (Test-Path -LiteralPath $path) { throw "Uninstall left $path" }
    }
}

foreach ($path in @($registration, $installDir, $menu, $desktop, $settings, $icons, $queueDir, $cache, $download)) {
    if (Test-Path -LiteralPath $path) { throw "Refusing to replace existing $path" }
}
[void][IO.Directory]::CreateDirectory((Split-Path -Parent $download))
Set-Content -LiteralPath $download -Value 'keep'
# Reproduce an upgrade between two CI builds with the same MSI version.
# Stand in for an older unversioned app without downloading a previous build.
$previous = Join-Path $env:RUNNER_TEMP ('previous-' + [guid]::NewGuid().ToString('N'))
$payload = Join-Path $previous 'payload'
foreach ($file in Get-ChildItem -LiteralPath $portable -Recurse -File) {
    $dest = Join-Path $payload ($file.FullName.Substring($portable.Length + 1))
    [void][IO.Directory]::CreateDirectory((Split-Path -Parent $dest))
    [IO.File]::WriteAllText($dest, 'previous build')
}
& "$PSScriptRoot\build-installer.ps1" -Bundle $payload -Destination $previous -Version $version
Invoke-Msi '/i' -Package (Join-Path $previous 'ytdlp-gui-windows-amd64.msi')
if ([IO.File]::ReadAllText($program) -ne 'previous build') { throw 'Missing previous build fixture.' }
$oldCommand = (Get-ItemProperty -LiteralPath $registration).UninstallString
$oldProduct = $oldCommand.Substring($oldCommand.Length - 38)
# Make the unversioned file look modified, as it did on the affected PC.
[IO.File]::SetLastWriteTimeUtc($program, [DateTime]::UtcNow.AddHours(8))
[void][IO.Directory]::CreateDirectory($settings)
$preferences = Join-Path $settings 'preferences.json'
[IO.File]::WriteAllText($preferences, '{}')

# Verify the installed EXE and tools byte for byte, including the icon before first launch.
Invoke-Msi '/i' -CheckProgress
Assert-Installation -StartMenu $true -DesktopIcon $false
if ($oldProduct -eq $product -or $engine.ProductState($oldProduct) -eq 5) { throw 'Previous product still installed.' }
if ([IO.File]::ReadAllText($preferences) -ne '{}') { throw 'Upgrade lost user preferences.' }
Write-Output 'Same-version upgrade replaced the old executable and preserved preferences.'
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
$partial = Join-Path $cache ('partials\' + ('b' * 32))
foreach ($dir in @($settings, $icons, $queueDir, $partial, $staging)) { [void][IO.Directory]::CreateDirectory($dir) }
$state = @("$queueDir\queue.json", "$queueDir\queue.lock", "$partial\movie.mp4.part",
    "$settings\preferences.json", "$icons\icon.png", "$cache\updates\current.json",
    (Join-Path $cache ('updates\' + ('a' * 64) + '.zip')), "$staging\file")
foreach ($path in $state) { Set-Content -LiteralPath $path -Value 'test' }
$sentinel = Join-Path $installDir 'unrelated.txt'
Set-Content -LiteralPath $sentinel -Value 'keep'
Invoke-Msi '/i' @('REINSTALL=ALL', 'REINSTALLMODE=omus', 'STARTMENUSHORTCUT=0', 'DESKTOPSHORTCUT=1')
Assert-Installation -StartMenu $false -DesktopIcon $true
foreach ($path in $state) { if (!(Test-Path -LiteralPath $path)) { throw "Repair removed $path" } }
Uninstall-App -KeepFolder $true
if ((Get-Content -LiteralPath $sentinel -Raw).Trim() -ne 'keep') { throw 'Uninstall changed user data.' }
Write-Output 'Per-user MSI, shortcut icons, progress dialog, Installed apps registration, all shortcut choices, repair and cleanup passed.'
