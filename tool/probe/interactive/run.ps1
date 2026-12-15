# Interactive test runner for the input-hook probe (TASK-337).
# Project Director-gated: runs the hook logger and AutoHotkey scripts.
# All temporary output goes under $env:TEMP.

$ErrorActionPreference = "Stop"
$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..\..")
Set-Location $repoRoot

$hookExe = Join-Path $env:TEMP "away-probe-hooks.exe"
$tmp     = Join-Path $env:TEMP "away-probe-interactive"
if (Test-Path $tmp) { Remove-Item $tmp -Recurse -Force }
New-Item -ItemType Directory -Path $tmp | Out-Null

# --- detect AutoHotkey ---
$ahk = $null
$candidates = @(
    "C:\Program Files\AutoHotkey\v2\AutoHotkey64.exe",
    "C:\Program Files\AutoHotkey\v2\AutoHotkey.exe",
    "C:\Program Files\AutoHotkey\AutoHotkey.exe",
    "C:\Program Files (x86)\AutoHotkey\AutoHotkey.exe"
)
foreach ($c in $candidates) { if (Test-Path $c) { $ahk = $c; break } }
if (-not $ahk) { try { $ahk = (Get-Command AutoHotkey.exe -ErrorAction Stop).Source } catch { } }
if (-not $ahk) {
    Write-Host "AutoHotkey not found in known locations or PATH."
    Write-Host "Install AutoHotkey v2, then run manually:"
    Write-Host "  go build -o `"$hookExe`" ./tool/probe/hooks/cmd/hooks"
    Write-Host "  & `"$hookExe`" -duration 60s -out `"$tmp\hooks.log`""
    exit 1
}
Write-Host "AutoHotkey: $ahk"
Write-Host "Repo root:   $repoRoot"
Write-Host "Temp dir:    $tmp"
Write-Host ""

# --- build hook logger ---
Push-Location $repoRoot
go build -o $hookExe ./tool/probe/hooks/cmd/hooks
$buildEc = $LASTEXITCODE
Pop-Location
if ($buildEc -ne 0) { Write-Host "go build failed (exit $buildEc)"; exit $buildEc }
Write-Host "Built: $hookExe"
Write-Host ""

function Start-FreshNotepad {
    Get-Process Notepad -ErrorAction SilentlyContinue | Stop-Process -Force
    Start-Sleep -Seconds 1
    Start-Process "C:\Windows\System32\notepad.exe" | Out-Null
    Start-Sleep -Seconds 2
    return (Get-Process Notepad | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1)
}

function Get-NotepadText($proc) {
    Add-Type -AssemblyName UIAutomationClient
    $root = [System.Windows.Automation.AutomationElement]::RootElement
    $cond = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $proc.Id)
    $win  = $root.FindFirst([System.Windows.Automation.TreeScope]::Children, $cond)
    $all  = $win.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
    foreach ($e in $all) {
        if ($e.Current.ControlType.ProgrammaticName -match 'Document') {
            $vp = $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern)
            return $vp.Current.Value
        }
    }
    return ""
}

function Run-Ahk($content, $timeout = 3) {
    $p = Join-Path $tmp "run.ahk"
    Set-Content -Path $p -Value $content
    $proc = Start-Process $ahk -ArgumentList "`"$p`"" -PassThru
    Start-Sleep -Seconds $timeout
    if (-not $proc.HasExited) { $proc | Stop-Process -Force; Start-Sleep -Milliseconds 200 }
}

function Start-Hook($duration = 120) {
    $log = Join-Path $tmp "hooks.log"
    $stop = Join-Path $tmp "hooks.stop"
    if (Test-Path $log) { Remove-Item $log }
    if (Test-Path $stop) { Remove-Item $stop }
    $proc = Start-Process $hookExe -ArgumentList "-duration ${duration}s -out `"$log`" -stop `"$stop`"" -PassThru
    Start-Sleep -Seconds 2
    return $proc
}

function Stop-Hook($proc) {
    $stop = Join-Path $tmp "hooks.stop"
    if ($proc -and -not $proc.HasExited) {
        # Ask for a clean exit first; force-kill only as a fallback.
        New-Item -ItemType File -Path $stop -Force | Out-Null
        if (-not $proc.WaitForExit(3000)) { $proc | Stop-Process -Force }
    }
    if (Test-Path $stop) { Remove-Item $stop }
    return (Join-Path $tmp "hooks.log")
}

# ============================================================
Write-Host "============================================================"
Write-Host " Q3 - Keyboard injected flag (all AHK send modes)"
Write-Host "============================================================"
Write-Host "The hook logger will run. AutoHotkey sends one key per mode:"
Write-Host "  SendInput -> a, SendEvent -> b, SendPlay -> c, Send -> d,"
Write-Host "  SendRaw -> e, SendText -> f"
Write-Host "Then press a REAL key (e.g. z) for the hardware reference."
Write-Host "Do not touch the keyboard until prompted."
Write-Host ""
$hookProc = Start-Hook 120

# ensure a target window exists for the sends
Start-FreshNotepad | Out-Null

$modes = [ordered]@{
    'SendInput' = 'a'
    'SendEvent' = 'b'
    'SendPlay'  = 'c'
    'Send'      = 'd'
    'SendRaw'   = 'e'
    'SendText'  = 'f'
}
foreach ($m in $modes.Keys) {
    $key = $modes[$m]
    Write-Host "  running $m -> $key"
    $content = @"
#Requires AutoHotkey v2.0
Sleep 300
if WinExist("ahk_exe Notepad.exe")
    WinActivate
Sleep 300
$m "$key"
Sleep 300
"@
    Run-Ahk $content 3
    Start-Sleep -Seconds 1
}

Write-Host ""
Write-Host "Now press a REAL hardware key (e.g. z) for reference, then press Enter here."
Read-Host "Enter to stop logger" | Out-Null

$q3Log = Stop-Hook $hookProc
Write-Host ""
Write-Host "Q3 results (WM_KEYDOWN lines):"
$keyDowns = @(Get-Content $q3Log | Where-Object { $_ -match "`tkey`tWM_KEYDOWN" })
$vkMap = [ordered]@{
    '0x41' = 'SendInput (a)'
    '0x42' = 'SendEvent (b)'
    '0x43' = 'SendPlay (c)'
    '0x44' = 'Send (d)'
    '0x45' = 'SendRaw (e)'
    '0x46' = 'SendText (f)'
}
foreach ($vk in $vkMap.Keys) {
    $line = $keyDowns | Where-Object { ($_ -split "`t")[4] -eq $vk } | Select-Object -First 1
    if ($line) {
        $f = $line -split "`t"
        Write-Host ("  {0,-18} injected={1,-5} flags={2}" -f $vkMap[$vk], $f[3], $f[9])
    } else {
        Write-Host ("  {0,-18} (no WM_KEYDOWN captured)" -f $vkMap[$vk])
    }
}
# hardware reference: real keys only (injected=false); injected leftovers are not hardware
$hw = $keyDowns | Where-Object { $f = $_ -split "`t"; -not ($vkMap.Keys -contains $f[4]) -and $f[3] -eq 'false' }
Write-Host ""
Write-Host ("  hardware-reference key lines: {0}" -f @($hw).Count)
foreach ($line in ($hw | Select-Object -First 10)) {
    $f = $line -split "`t"
    Write-Host ("    vk={0} injected={1} flags={2}" -f $f[4], $f[3], $f[9])
}
Write-Host ""

# ============================================================
Write-Host "============================================================"
Write-Host " Q4 - Mouse injected flag"
Write-Host "============================================================"
Write-Host "The hook logger will run. AutoHotkey performs clicks:"
Write-Host "  Click, Click (Right), Send {Click}"
Write-Host "Then perform a REAL mouse click for reference."
Write-Host ""
$hookProc = Start-Hook 120

$clicks = @('Click', 'Click "Right"', 'Send "{Click}"')
foreach ($c in $clicks) {
    Write-Host "  running $c"
    $content = @"
#Requires AutoHotkey v2.0
Sleep 300
$c
Sleep 300
"@
    Run-Ahk $content 2
    Start-Sleep -Seconds 1
}

Write-Host ""
Write-Host "Now perform a REAL mouse click for reference, then press Enter here."
Read-Host "Enter to stop logger" | Out-Null

$q4Log = Stop-Hook $hookProc
Write-Host ""
Write-Host "Q4 results (mouse button-down lines):"
$mouseDowns = @(Get-Content $q4Log | Where-Object { $_ -match "`tmouse`tWM_.*BUTTONDOWN" })
Write-Host ("  captured {0} button-down events" -f $mouseDowns.Count)
foreach ($line in ($mouseDowns | Select-Object -First 20)) {
    $f = $line -split "`t"
    Write-Host ("    {0,-14} injected={1,-5} flags={2}" -f $f[2], $f[3], $f[9])
}
Write-Host ""

# ============================================================
Write-Host "============================================================"
Write-Host " Q5 - Hook interaction (baseline vs installed)"
Write-Host "============================================================"
Write-Host "Runs the same AHK SendInput sequence twice:"
Write-Host "  baseline (no hook) and installed (hook), captures Notepad text"
Write-Host "  and compares order/completeness."
Write-Host ""

$seqScript = @"
#Requires AutoHotkey v2.0
Sleep 500
if WinExist("ahk_exe Notepad.exe")
    WinActivate
Sleep 500
Send "^a{Delete}"
Sleep 200
SendInput "abc123{Enter}"
Sleep 500
"@

# --- baseline (no hook) ---
Write-Host "Q5 baseline: starting Notepad, sending sequence (no hook)..."
$baseProc = Start-FreshNotepad
Run-Ahk $seqScript 4
Start-Sleep -Seconds 2
$baseText = Get-NotepadText $baseProc
Write-Host "  baseline text: [$baseText]"

# --- installed (hook) ---
Write-Host "Q5 installed: starting hook logger + Notepad, sending sequence..."
$hookProc = Start-Hook 60
$instProc = Start-FreshNotepad
Run-Ahk $seqScript 4
Start-Sleep -Seconds 2
$instText = Get-NotepadText $instProc
$instLog  = Stop-Hook $hookProc

# parse key-down sequence (WM_KEYDOWN only)
$instKeys = @(Get-Content $instLog | Where-Object { $_ -match "`tkey`tWM_KEYDOWN" } | ForEach-Object { ($_ -split "`t")[4] })
Write-Host "  installed text: [$instText]"
Write-Host "  installed key-down vk sequence: $($instKeys -join ', ')"
Write-Host ""

# ^a{Delete} clear (LCtrl, A, Delete), then abc123{Enter}; logger format: lowercase, no padding
$expectedVks = @('0xa2','0x41','0x2e','0x41','0x42','0x43','0x31','0x32','0x33','0xd')
$expectedStr = $expectedVks -join ','
$actualStr   = $instKeys -join ','

$normBase = $baseText -replace "`r`n", "`n" -replace "`r", "`n"
$normInst = $instText -replace "`r`n", "`n" -replace "`r", "`n"
$textMatch = ($normBase -eq $normInst) -and ($normBase -match 'abc123')
$orderOk   = ($actualStr -eq $expectedStr)

Write-Host "Q5 comparison:"
Write-Host "  expected vk sequence : $expectedStr"
Write-Host "  actual   vk sequence : $actualStr"
Write-Host "  text baseline==installed : $($normBase -eq $normInst)"
Write-Host "  text contains abc123     : $($normBase -match 'abc123')"
Write-Host "  key order/completeness   : $orderOk"
if ($textMatch -and $orderOk) {
    Write-Host "  RESULT: PASS"
} else {
    Write-Host "  RESULT: FAIL"
    if (-not ($normBase -eq $normInst)) { Write-Host "    - baseline and installed text differ" }
    if (-not ($normBase -match 'abc123')) { Write-Host "    - text does not contain abc123" }
    if (-not $orderOk) {
        Write-Host "    - key sequence mismatch (missing/dropped/reordered keys)"
        # show diff-ish
        Write-Host "      expected: $expectedStr"
        Write-Host "      actual  : $actualStr"
    }
}
Write-Host ""

# --- cleanup ---
Get-Process Notepad -ErrorAction SilentlyContinue | Stop-Process -Force
Write-Host "Temp output kept at: $tmp"
Write-Host "Done. Review logs there if needed; remove the folder when finished."