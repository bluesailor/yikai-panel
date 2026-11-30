param(
    [Parameter(Mandatory = $true)][string]$Exe,
    [Parameter(Mandatory = $true)][string]$Output,
    [string]$Label = 'preview',
    [ValidateSet('native', '96')][string]$Dpi = 'native',
    [ValidateSet('light', 'dark')][string]$Theme = 'light',
    [int]$FontSize = 10
)
# Opens the panel window against a throwaway root that holds only a
# configuration file with sample projects, takes screenshots of the window at
# its normal and maximized size and of two dialogs, and switches the language
# while the window is open. No service is started and nothing outside
# $Output is read or written. -Dpi 96 runs the panel DPI-unaware, which is
# the layout it produces on a display at 100 % scaling.
$ErrorActionPreference = 'Stop'
$Exe = [IO.Path]::GetFullPath($Exe)
$Output = [IO.Path]::GetFullPath($Output)
$taskRoot = Join-Path $Output ("root-$Label")
$taskShots = Join-Path $Output 'screenshots'
if (Test-Path -LiteralPath $taskRoot) { Remove-Item -LiteralPath $taskRoot -Recurse -Force }
New-Item -ItemType Directory -Force (Join-Path $taskRoot 'config'), $taskShots | Out-Null

$taskNames = @('Corporate site', 'Shop demo', 'Blog', 'Landing page', 'Documentation', 'Intranet', 'API sandbox', 'Legacy forum', 'Campaign 2026', 'Staging copy')
$taskSites = @()
for ($i = 0; $i -lt $taskNames.Count; $i++) {
    $taskDomain = ('site{0:d2}.localhost' -f ($i + 1))
    $taskSites += [ordered]@{
        adminPath = ''; adminPathRecordedAt = $null; adminPathSource = ''; certificateSource = 'auto'
        database = @('mysql80', 'sqlite', 'mysql80', 'none')[$i % 4]; databaseName = $taskDomain.Replace('.', '_')
        databasePassword = $null; databaseUser = $null
        directory = (Join-Path $taskRoot "wwwroot\$taskDomain"); domain = $taskDomain; enabled = $true
        extensionsOff = $null; extensionsOn = $null; fastCgiPort = 29100 + $i; httpPort = 28081 + $i
        https = ($i -eq 1); httpsPort = $(if ($i -eq 1) { 28443 } else { 0 }); id = $taskDomain.Replace('.', '_'); php = @('8.6', '8.5', '8.4')[$i % 3]
        portPinned = $false; rewriteRules = $null; starred = ($i -eq 0 -or $i -eq 3)
        template = @('yikaicms', 'wordpress', 'php')[$i % 3]; title = $taskNames[$i]
    }
}
[ordered]@{
    autoInstallCms = $true; autoStart = $false; cmsAdminPassword = 'preview'; cmsAdminUser = 'admin'
    cmsPackageUrl = ''; codeFont = 'Consolas'; codeFontSize = 10; dbFastCgiPort = 29084; dbManagerPort = 28878
    fontSize = $FontSize; lanAccess = $false; language = 'en'; minimizeToTray = $false
    mysql57Password = $null; mysql57Port = 23307; mysql57PortPinned = $false
    mysql80Password = $null; mysql80Port = 23306; mysql80PortPinned = $false
    mysqlActive = 'mysql80'; mysqlPassword = 'preview'; mysqlUser = 'root'; phpDefault = '8.6'; phpPoolSize = 4
    phpPools = @{}; root = $taskRoot; schemaVersion = 2; sharedHttpPort = 0; sidebarWidth = 360
    sites = $taskSites; theme = $Theme; webServer = 'nginx'
    windowHeight = $null; windowMaximized = $false; windowWidth = $null
} | ConvertTo-Json -Depth 6 | ForEach-Object { [IO.File]::WriteAllText((Join-Path $taskRoot 'config\panel.json'), $_, [Text.UTF8Encoding]::new($false)) }

Add-Type -AssemblyName System.Drawing
Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Drawing;
using System.Runtime.InteropServices;
using System.Text;
public static class PanelPreview {
    delegate bool EnumProc(IntPtr h, IntPtr l);
    [StructLayout(LayoutKind.Sequential)] public struct RECT { public int L, T, R, B; }
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr p, EnumProc f, IntPtr l);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
    [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out RECT r);
    [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint flags);
    [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int cmd);
    [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr after, int x, int y, int w, int hgt, uint flags);
    [DllImport("user32.dll")] public static extern IntPtr SendMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] public static extern bool PostMessage(IntPtr h, uint m, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] static extern IntPtr GetParent(IntPtr h);
    [DllImport("user32.dll")] static extern int GetDlgCtrlID(IntPtr h);
    [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr GetWindowDpiAwarenessContext(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr SetThreadDpiAwarenessContext(IntPtr c);
    [DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr h);
    [DllImport("user32.dll")] static extern IntPtr GetMenu(IntPtr h);
    [DllImport("user32.dll")] static extern int GetMenuItemCount(IntPtr m);
    [DllImport("user32.dll")] static extern IntPtr GetSubMenu(IntPtr m, int i);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetMenuString(IntPtr m, uint i, StringBuilder s, int n, uint flags);
    [DllImport("dwmapi.dll")] static extern int DwmGetWindowAttribute(IntPtr h, int a, out RECT r, int size);
    static void Menu(IntPtr m, List<string> found) {
        for (int i = 0; i < GetMenuItemCount(m); i++) {
            var s = new StringBuilder(256); GetMenuString(m, (uint)i, s, 256, 0x400); found.Add(s.ToString());
            IntPtr sub = GetSubMenu(m, i); if (sub != IntPtr.Zero) Menu(sub, found);
        }
    }
    public static string[] MenuTexts(IntPtr h) { var found = new List<string>(); Menu(GetMenu(h), found); return found.ToArray(); }
    static string Class(IntPtr h) { var s = new StringBuilder(256); GetClassName(h, s, 256); return s.ToString(); }
    public static string Text(IntPtr h) { var s = new StringBuilder(1024); GetWindowText(h, s, 1024); return s.ToString(); }
    public static IntPtr[] Windows(uint pid, string classPart) {
        var found = new List<IntPtr>();
        EnumWindows(delegate(IntPtr h, IntPtr l) { uint p; GetWindowThreadProcessId(h, out p); if (p == pid && IsWindowVisible(h) && Class(h).Contains(classPart)) found.Add(h); return true; }, IntPtr.Zero);
        return found.ToArray();
    }
    // "class|left|top|width|height|text" for every visible child.
    public static string[] Children(IntPtr parent) {
        var found = new List<string>();
        EnumChildWindows(parent, delegate(IntPtr h, IntPtr l) { if (IsWindowVisible(h)) { RECT r; GetWindowRect(h, out r); found.Add(Class(h) + "|" + r.L + "|" + r.T + "|" + (r.R - r.L) + "|" + (r.B - r.T) + "|" + Text(h).Replace("\r", " ").Replace("\n", " ")); } return true; }, IntPtr.Zero);
        return found.ToArray();
    }
    public static IntPtr Child(IntPtr parent, string className, string text) {
        IntPtr result = IntPtr.Zero;
        EnumChildWindows(parent, delegate(IntPtr h, IntPtr l) { if (IsWindowVisible(h) && Class(h) == className && (text == null || Text(h) == text)) { result = h; return false; } return true; }, IntPtr.Zero);
        return result;
    }
    public static void Click(IntPtr button) { PostMessage(button, 0x00F5, IntPtr.Zero, IntPtr.Zero); }
    public static void SelectCombo(IntPtr combo, int index) {
        SendMessage(combo, 0x014E, (IntPtr)index, IntPtr.Zero);
        PostMessage(GetParent(combo), 0x0111, (IntPtr)((1 << 16) | (GetDlgCtrlID(combo) & 0xFFFF)), combo);
    }
    public static void MatchDpi(IntPtr h) { SetThreadDpiAwarenessContext(GetWindowDpiAwarenessContext(h)); }
    public static void Capture(IntPtr h, string path) {
        MatchDpi(h);
        RECT r; GetWindowRect(h, out r);
        using (var bitmap = new Bitmap(r.R - r.L, r.B - r.T)) {
            using (var g = Graphics.FromImage(bitmap)) { IntPtr dc = g.GetHdc(); PrintWindow(h, dc, 2); g.ReleaseHdc(dc); }
            // Drop the invisible resize border around the window.
            RECT f; Rectangle crop = new Rectangle(0, 0, bitmap.Width, bitmap.Height);
            if (DwmGetWindowAttribute(h, 9, out f, 16) == 0 && f.R - f.L > 0 && f.R - f.L <= bitmap.Width && f.B - f.T <= bitmap.Height && f.L >= r.L && f.T >= r.T)
                crop = new Rectangle(f.L - r.L, f.T - r.T, f.R - f.L, f.B - f.T);
            using (var cut = bitmap.Clone(crop, bitmap.PixelFormat)) cut.Save(path, System.Drawing.Imaging.ImageFormat.Png);
        }
    }
}
'@

function Wait-Until([scriptblock]$Test, [string]$What, [int]$Seconds = 20) {
    $taskDeadline = (Get-Date).AddSeconds($Seconds)
    while ((Get-Date) -lt $taskDeadline) {
        $taskValue = & $Test
        if ($taskValue) { return $taskValue }
        Start-Sleep -Milliseconds 200
    }
    throw "Timed out waiting for $What"
}
function Get-Captions([IntPtr]$Window) {
    [PanelPreview]::Children($Window) | ForEach-Object { $taskParts = $_.Split('|', 6); if ($taskParts[0] -in 'Button', 'Static' -and $taskParts[5].Trim()) { $taskParts[5] } }
}

$taskReport = [ordered]@{ label = $Label; exe = $Exe; dpiMode = $Dpi; theme = $Theme; fontSize = $FontSize; screenshots = @(); language = @(); dialogs = @() }
$taskOld = $env:__COMPAT_LAYER
if ($Dpi -eq '96') { $env:__COMPAT_LAYER = 'DPIUNAWARE' }
try { $taskProcess = Start-Process -FilePath $Exe -ArgumentList '--root', "`"$taskRoot`"", '--no-autostart' -PassThru } finally { $env:__COMPAT_LAYER = $taskOld }
try {
    $taskMain = Wait-Until { [PanelPreview]::Windows($taskProcess.Id, 'MainWindow') | Select-Object -First 1 } 'the panel window'
    [PanelPreview]::MatchDpi($taskMain)
    $taskReport.windowDpi = [PanelPreview]::GetDpiForWindow($taskMain)
    $taskShot = {
        param($Window, $Name)
        Start-Sleep -Milliseconds 700
        $taskFile = Join-Path $taskShots "$Label-$Name.png"
        [PanelPreview]::Capture($Window, $taskFile)
        $taskRect = New-Object PanelPreview+RECT
        [void][PanelPreview]::GetWindowRect($Window, [ref]$taskRect)
        $taskReport.screenshots += [ordered]@{ name = $Name; file = $taskFile; width = $taskRect.R - $taskRect.L; height = $taskRect.B - $taskRect.T }
    }
    & $taskShot $taskMain 'normal'
    $taskReport.normalControls = @([PanelPreview]::Children($taskMain))
    [void][PanelPreview]::ShowWindow($taskMain, 3)
    & $taskShot $taskMain 'maximized'
    $taskReport.maximizedControls = @([PanelPreview]::Children($taskMain))
    [void][PanelPreview]::ShowWindow($taskMain, 9)
    # Smallest size the window accepts.
    [void][PanelPreview]::SetWindowPos($taskMain, [IntPtr]::Zero, 0, 0, 200, 200, 0x6)
    & $taskShot $taskMain 'minimum'
    $taskReport.minimumControls = @([PanelPreview]::Children($taskMain))

    # Language: every caption must change with the selection, without a restart.
    $taskCombo = [PanelPreview]::Child($taskMain, 'ComboBox', $null)
    $taskSeen = @{}
    foreach ($taskChoice in @(@(2, 'ja'), @(0, 'zh'), @(1, 'en'))) {
        [PanelPreview]::SelectCombo($taskCombo, $taskChoice[0])
        Start-Sleep -Milliseconds 300
        [void](Wait-Until { [PanelPreview]::IsWindowEnabled($taskMain) } 'the language change')
        & $taskShot $taskMain ("language-" + $taskChoice[1])
        $taskCaptions = @(Get-Captions $taskMain) + @([PanelPreview]::MenuTexts($taskMain))
        $taskSeen[$taskChoice[1]] = $taskCaptions
        $taskSaved = (Get-Content -LiteralPath (Join-Path $taskRoot 'config\panel.json') -Raw -Encoding UTF8 | ConvertFrom-Json).language
        $taskReport.language += [ordered]@{ language = $taskChoice[1]; saved = $taskSaved; title = [PanelPreview]::Text($taskMain); captions = $taskCaptions }
    }
    # A caption that reads the same in two languages was not refreshed, unless it is a name.
    $taskReport.sameInJapaneseAndEnglish = @($taskSeen['ja'] | Where-Object { $taskSeen['en'] -contains $_ })
    $taskReport.sameInChineseAndEnglish = @($taskSeen['zh'] | Where-Object { $taskSeen['en'] -contains $_ })

    foreach ($taskDialog in @(@('new', 'New project', 'New / connect project'), @('install', 'Install application', 'Install application'))) {
        $taskButton = [IntPtr]::Zero
        foreach ($taskText in $taskDialog[1..2]) { if ($taskButton -eq [IntPtr]::Zero) { $taskButton = [PanelPreview]::Child($taskMain, 'Button', $taskText) } }
        if ($taskButton -eq [IntPtr]::Zero) { $taskReport.dialogs += [ordered]@{ name = $taskDialog[0]; error = 'button not found' }; continue }
        [PanelPreview]::Click($taskButton)
        $taskWindow = Wait-Until { [PanelPreview]::Windows($taskProcess.Id, 'Dialog') | Select-Object -First 1 } "the $($taskDialog[0]) dialog"
        & $taskShot $taskWindow ("dialog-" + $taskDialog[0])
        $taskChoices = @()
        foreach ($taskLine in [PanelPreview]::Children($taskWindow)) { if ($taskLine.StartsWith('ComboBox|')) { $taskChoices += $taskLine } }
        $taskReport.dialogs += [ordered]@{ name = $taskDialog[0]; title = [PanelPreview]::Text($taskWindow); captions = @(Get-Captions $taskWindow); controls = @([PanelPreview]::Children($taskWindow)) }
        [void][PanelPreview]::PostMessage($taskWindow, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
        [void](Wait-Until { -not ([PanelPreview]::Windows($taskProcess.Id, 'Dialog')) } 'the dialog to close')
    }
    [void][PanelPreview]::PostMessage($taskMain, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero)
    [void]$taskProcess.WaitForExit(8000)
} finally {
    if (!$taskProcess.HasExited) { Stop-Process -Id $taskProcess.Id -Force }
}
$taskReportFile = Join-Path $Output "$Label.json"
$taskReport | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $taskReportFile -Encoding UTF8
$taskReport.screenshots | ForEach-Object { '{0,-22} {1}x{2}' -f $_.name, $_.width, $_.height }
"window dpi: $($taskReport.windowDpi)"
"report: $taskReportFile"
