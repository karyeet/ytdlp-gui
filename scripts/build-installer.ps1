# Build with Windows' own Cabinet and Windows Installer APIs. No tool downloads.
[CmdletBinding()]
param(
    [string]$Bundle = 'bundle',
    [string]$Destination = 'dist',
    [string]$Version = '0.0.0'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($Version -notmatch '^\d{1,3}\.\d{1,3}\.\d{1,5}$' -or
    ([version]$Version).Major -gt 255 -or ([version]$Version).Minor -gt 255 -or
    ([version]$Version).Build -gt 65535) { throw 'Invalid MSI version' }

$bundleDir = (Resolve-Path -LiteralPath $Bundle).ProviderPath
$destinationDir = (Resolve-Path -LiteralPath $Destination).ProviderPath
$work = [IO.Path]::Combine([IO.Path]::GetTempPath(), 'ytgui-' + [guid]::NewGuid().ToString('N'))
$msi = Join-Path $work 'ytdlp-gui-windows-amd64.msi'
$engine = New-Object -ComObject WindowsInstaller.Installer
$database = $null

function Close-Object($Object) {
    if ($Object) { [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($Object) }
}

# IDT is the tab-separated table format accepted by Windows Installer.
function Add-Table($Name, $Columns, $Types, $Keys, [string[]]$Rows) {
    $lines = @($Columns, $Types, "$Name~$Keys") + $Rows
    $path = Join-Path $work "$Name.idt"
    [IO.File]::WriteAllText($path, (($lines -join "`r`n").Replace('~', "`t") + "`r`n"), [Text.Encoding]::ASCII)
    $database.Import([string]$work, "$Name.idt")
}

function Add-Payload {
    # Only the files shipped in the tested portable ZIP may enter the cabinet.
    $files = @(
        'ytdlp-gui.exe', 'NOTICE.txt', 'SHA2-256SUMS', 'SHA2-256SUMS.sig',
        'tools\yt-dlp.zip', 'tools\deno.exe', 'tools\ffmpeg.exe', 'tools\ffprobe.exe',
        'licenses\Deno.txt', 'licenses\FFmpeg.txt', 'licenses\LAME.txt',
        'licenses\LAME-notice.txt', 'licenses\yt-dlp.txt', 'licenses\yt-dlp-GPLv3.txt'
    )
    $cab = @('.OPTION EXPLICIT', '.Set CabinetNameTemplate=payload.cab', '.Set DiskDirectoryTemplate=.',
        '.Set Cabinet=on', '.Set Compress=on', '.Set CompressionType=MSZIP', '.Set MaxDiskSize=0',
        '.Set MaxCabinetSize=0', '.Set MaxDiskFileCount=0')
    $rows = foreach ($i in 0..($files.Length - 1)) {
        $name = $files[$i]
        $source = Get-Item -LiteralPath (Join-Path $bundleDir $name)
        if ($source.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unexpected link $name" }
        $component = switch (Split-Path -Parent $name) {
            'tools' { 'Tools' }
            'licenses' { 'Licenses' }
            default { 'Application' }
        }
        $sequence = $i + 1
        $id = "File$sequence"
        Copy-Item -LiteralPath $source.FullName -Destination (Join-Path $work $id)
        $cab += $id
        "$id~$component~F$sequence|$($source.Name)~$($source.Length)~~~512~$sequence"
    }
    [IO.File]::WriteAllLines((Join-Path $work 'package.ddf'), [string[]]$cab, [Text.Encoding]::ASCII)
    $process = Start-Process -FilePath "$env:SystemRoot\System32\makecab.exe" -ArgumentList '/F package.ddf' `
        -WorkingDirectory $work -WindowStyle Hidden -PassThru -Wait
    if ($process.ExitCode) { throw "MakeCab failed ($($process.ExitCode))" }
    Add-Table File 'File~Component_~FileName~FileSize~Version~Language~Attributes~Sequence' 's72~s72~l255~i4~S72~S20~I2~i2' File $rows
    Add-Table Media 'DiskId~LastSequence~DiskPrompt~Cabinet~VolumeLabel~Source' 'i2~i4~L64~S255~S32~S72' DiskId "1~$($files.Length)~~#payload.cab~~"
    Add-Stream 'INSERT INTO `_Streams` (`Name`, `Data`) VALUES (?, ?)' 'payload.cab'
}

function Add-Stream($Query, $File) {
    $view = $database.OpenView($Query)
    $record = $engine.CreateRecord(2)
    $record.StringData(1) = $File
    $record.SetStream(2, [string](Join-Path $work $File))
    $view.Execute($record)
    $view.Close()
    Close-Object $record
    Close-Object $view
}

function Add-Cleanup {
    # Embed the helper in the MSI so an uninstall never executes a file from
    # the user-writable installation directory. Type 1538 is a commit action
    # (1024 + 512 + EXE 2) running as the installing user.
    go build -mod=readonly -trimpath -ldflags '-s -w -H=windowsgui' -o (Join-Path $work 'Cleanup.exe') ./cmd/cleanup
    if ($LASTEXITCODE) { throw 'Could not build uninstall helper.' }
    Add-Table Binary 'Name~Data' 's72~v0' Name @()
    Add-Stream 'INSERT INTO `Binary` (`Name`, `Data`) VALUES (?, ?)' 'Cleanup.exe'
    Add-Table CustomAction 'Action~Type~Source~Target' 's72~i2~S72~S255' Action 'CleanUserData~1538~Cleanup.exe~--uninstall'
}

function Add-Product {
    $upgrade = '{94CE889C-6333-434B-8E94-F4A5CA2B0612}'
    $product = [guid]::NewGuid().ToString('B').ToUpperInvariant()
    # ALLUSERS is deliberately absent. The installation is scoped to HKCU.
    Add-Table Property 'Property~Value' 's72~l0' Property @(
        'ProductName~yt-dlp GUI', 'Manufacturer~karyeet', 'ProductLanguage~1033',
        "ProductCode~$product", "ProductVersion~$Version", "UpgradeCode~$upgrade",
        'INSTALLLEVEL~1', 'ARPNOMODIFY~1', 'ARPSYSTEMCOMPONENT~1', 'DefaultUIFont~Normal',
        # CI builds can share a version. Always replace the packaged files,
        # even if Windows considers an unversioned EXE locally modified.
        'REINSTALLMODE~amus', 'STARTMENUSHORTCUT~1',
        'SecureCustomProperties~STARTMENUSHORTCUT;DESKTOPSHORTCUT;OLDPRODUCTS;NEWPRODUCTS')
    Add-Table Upgrade 'UpgradeCode~VersionMin~VersionMax~Language~Attributes~Remove~ActionProperty' `
        's38~S20~S20~S255~i4~S255~s72' 'UpgradeCode~VersionMin~VersionMax~Language~Attributes' @(
            "$upgrade~~$Version~~512~~OLDPRODUCTS", "$upgrade~$Version~~~2~~NEWPRODUCTS")
    Add-Table LaunchCondition 'Condition~Description' 's255~l255' Condition @(
        'VersionNT64~This app requires 64-bit Windows.',
        'Installed OR NOT NEWPRODUCTS~A newer version of yt-dlp GUI is installed.')
    Add-Table Directory 'Directory~Directory_Parent~DefaultDir' 's72~S72~l255' Directory @(
        'TARGETDIR~~SourceDir', 'LocalAppDataFolder~TARGETDIR~.', 'Programs~LocalAppDataFolder~Programs',
        'APPDIR~Programs~YTDLPGUI|yt-dlp GUI', 'ToolsDir~APPDIR~tools', 'LicensesDir~APPDIR~licenses',
        'ProgramMenuFolder~TARGETDIR~.', 'DesktopFolder~TARGETDIR~.')
    Add-Table Feature 'Feature~Feature_Parent~Title~Description~Display~Level~Directory_~Attributes' `
        's38~S38~L64~L255~I2~i2~S72~i2' Feature 'Main~~yt-dlp GUI~~1~1~APPDIR~0'
    # Component GUIDs are stable across versions. Each uses a per-user registry key path.
    Add-Table Component 'Component~ComponentId~Directory_~Attributes~Condition~KeyPath' `
        's72~S38~s72~i2~S255~S72' Component @(
        'Application~{99B474F6-3790-484B-B5C7-BA2405765541}~APPDIR~260~~ApplicationKey',
        'Tools~{71F342A3-782B-4F1C-880C-D7FA682F5352}~ToolsDir~260~~ToolsKey',
        'Licenses~{D0692FBC-DCDC-4439-938B-40546CC6462F}~LicensesDir~260~~LicensesKey',
        'StartMenu~{E46CC8A4-29DB-4EAF-A08A-8167CA232D0C}~ProgramMenuFolder~260~STARTMENUSHORTCUT=1~StartMenuKey',
        'Desktop~{E719EB44-EDC7-40D5-B50B-024D71E3BE4E}~DesktopFolder~260~DESKTOPSHORTCUT=1~DesktopKey')
    $components = 'Application','Tools','Licenses','StartMenu','Desktop'
    Add-Table FeatureComponents 'Feature_~Component_' 's38~s72' 'Feature_~Component_' ($components | ForEach-Object { "Main~$_" })
    # Publish one explicit per-user Installed apps entry. ARPSYSTEMCOMPONENT
    # hides the implicit MSI listing on systems that would also display it.
    $uninstall = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\karyeet.ytdlp-gui'
    $registry = @($components | ForEach-Object { "$($_)Key~1~Software\karyeet\yt-dlp GUI\Installer~$_~1~$_" })
    $registry += @(
        "AppName~1~$uninstall~DisplayName~[ProductName]~Application",
        "AppVersion~1~$uninstall~DisplayVersion~[ProductVersion]~Application",
        "AppPublisher~1~$uninstall~Publisher~[Manufacturer]~Application",
        "AppIcon~1~$uninstall~DisplayIcon~[#File1]~Application",
        "AppLocation~1~$uninstall~InstallLocation~[APPDIR]~Application",
        "AppNoModify~1~$uninstall~NoModify~#1~Application",
        "AppUninstall~1~$uninstall~UninstallString~`"[System64Folder]msiexec.exe`" /x [ProductCode]~Application")
    Add-Table Registry 'Registry~Root~Key~Name~Value~Component_' 's72~i2~l255~L255~L0~s72' Registry $registry
    Add-Table RemoveFile 'FileKey~Component_~FileName~DirProperty~InstallMode' 's72~s72~L255~s72~i2' FileKey @(
        'RemoveTools~Tools~~ToolsDir~2', 'RemoveLicenses~Licenses~~LicensesDir~2', 'RemoveApp~Application~~APPDIR~2')
    Add-Table Shortcut 'Shortcut~Directory_~Name~Component_~Target~Arguments~Description~Hotkey~Icon_~IconIndex~ShowCmd~WkDir' `
        's72~s72~l128~s72~s72~S255~L255~I2~S72~I2~I2~S72' Shortcut @(
        'StartMenu~ProgramMenuFolder~YTDLPGUI|yt-dlp GUI~StartMenu~[#File1]~~~~~~1~APPDIR',
        'DesktopLink~DesktopFolder~YTDLPGUI|yt-dlp GUI~Desktop~[#File1]~~~~~~1~APPDIR')
}

function Add-Dialogs {
    Add-Table TextStyle 'TextStyle~FaceName~Size~Color~StyleBits' 's72~s32~i2~I4~I2' TextStyle @(
        'Normal~Segoe UI~9~~', 'Title~Segoe UI~13~~1')
    Add-Table CheckBox 'Property~Value' 's72~S64' Property @('STARTMENUSHORTCUT~1','DESKTOPSHORTCUT~1')
    Add-Table Dialog 'Dialog~HCentering~VCentering~Width~Height~Attributes~Title~Control_First~Control_Default~Control_Cancel' `
        's72~i2~i2~i2~i2~i4~L128~s50~S50~S50' Dialog @(
        'Setup~50~50~320~168~7~yt-dlp GUI Setup~MenuShortcut~Install~Cancel',
        # Visible and minimizable, without the modal bit that would block ExecuteAction.
        'Progress~50~50~320~104~5~yt-dlp GUI Setup~Heading~~',
        'Finished~50~50~320~90~7~yt-dlp GUI Setup~Close~Close~Close')
    Add-Table Control 'Dialog_~Control~Type~X~Y~Width~Height~Attributes~Property~Text~Control_Next~Help' `
        's72~s50~s20~i2~i2~i2~i2~i4~S50~L0~S50~L50' 'Dialog_~Control' @(
        'Setup~Heading~Text~14~12~292~22~3~~{&Title}Install yt-dlp GUI~~',
        'Setup~Info~Text~14~41~292~30~3~~Install for your Windows account. Choose where to add shortcuts.~~',
        'Setup~MenuShortcut~CheckBox~14~77~286~18~3~STARTMENUSHORTCUT~Add to the &Start menu~Shortcut~',
        'Setup~Shortcut~CheckBox~14~99~286~18~3~DESKTOPSHORTCUT~Create a &desktop shortcut~Install~',
        'Setup~Install~PushButton~158~133~70~22~3~~&Install~Cancel~',
        'Setup~Cancel~PushButton~236~133~70~22~3~~Cancel~MenuShortcut~',
        'Progress~Heading~Text~14~12~292~22~3~~{&Title}Installing yt-dlp GUI~~',
        'Progress~Status~Text~14~40~292~18~3~~Preparing to install...~~',
        'Progress~Bar~ProgressBar~14~64~292~16~1~~~~',
        'Finished~Info~Text~14~15~292~30~3~~yt-dlp GUI has been installed for your Windows account.~~',
        'Finished~Close~PushButton~236~54~70~22~3~~&Finish~Close~')
    Add-Table EventMapping 'Dialog_~Control_~Event~Attribute' 's72~s50~s50~s50' 'Dialog_~Control_~Event' @(
        'Progress~Bar~SetProgress~Progress', 'Progress~Status~ActionText~Text')
    Add-Table ControlEvent 'Dialog_~Control_~Event~Argument~Condition~Ordering' 's72~s50~s50~s255~S255~I2' `
        'Dialog_~Control_~Event~Argument~Condition' @(
        # An unchecked checkbox clears its property. Pass an explicit zero to override the MSI default.
        'Setup~Install~[STARTMENUSHORTCUT]~0~NOT STARTMENUSHORTCUT~1',
        'Setup~Install~EndDialog~Return~1~2','Setup~Cancel~EndDialog~Exit~1~1','Finished~Close~EndDialog~Return~1~1')
    $start = @('FindRelatedProducts~~25','LaunchConditions~~100','CostInitialize~~800','FileCost~~900','CostFinalize~~1000')
    $columns = 'Action~Condition~Sequence'
    $types = 's72~S255~I2'
    # Collect both shortcut choices before CostFinalize evaluates component conditions.
    Add-Table InstallUISequence $columns $types Action ($start + @(
        'Setup~NOT Installed AND NOT REMOVE~950','Progress~NOT Installed AND NOT REMOVE~960',
        'ExecuteAction~~1300','Finished~NOT Installed AND NOT REMOVE~-1'))
    Add-Table InstallExecuteSequence $columns $types Action ($start + @(
        'InstallValidate~~1400','InstallInitialize~~1500','RemoveExistingProducts~OLDPRODUCTS~1510',
        'ProcessComponents~~1600','UnpublishFeatures~~1800','RemoveShortcuts~~3200',
        'RemoveRegistryValues~~2600','RemoveFiles~~3500','RemoveFolders~~3600',
        'CreateFolders~~3700','InstallFiles~~4000','CreateShortcuts~~4500','WriteRegistryValues~~5000',
        'RegisterUser~~6000','RegisterProduct~~6100','PublishFeatures~~6300','PublishProduct~~6400',
        'CleanUserData~Installed AND REMOVE="ALL" AND NOT UPGRADINGPRODUCTCODE~6500','InstallFinalize~~6600'))
}

[void][IO.Directory]::CreateDirectory($work)
try {
    $database = $engine.OpenDatabase([string]$msi, 3)
    $summary = $database.SummaryInformation(20)
    $summary.Property(2) = 'Installation Database'
    $summary.Property(3) = 'yt-dlp GUI'
    $summary.Property(4) = 'karyeet'
    $summary.Property(7) = 'x64;1033'
    $summary.Property(9) = [guid]::NewGuid().ToString('B').ToUpperInvariant()
    $summary.Property(14) = 500
    $summary.Property(15) = 10  # Compressed files (2), limited privileges (8).
    $summary.Persist()
    Close-Object $summary
    Add-Product
    Add-Dialogs
    Add-Payload
    Add-Cleanup
    $database.Commit()
    Close-Object $database
    $database = $null
    Copy-Item -LiteralPath $msi -Destination $destinationDir
} catch {
    $detail = $engine.LastErrorRecord()
    if ($detail) { Write-Warning ($detail.FormatText()) }
    throw
} finally {
    Close-Object $database
    $expected = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\')
    if ((Split-Path -Parent $work) -eq $expected -and (Split-Path -Leaf $work) -match '^ytgui-[a-f0-9]{32}$') {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}
