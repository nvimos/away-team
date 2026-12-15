# Interactive test runner for the input-hook probe (TASK-337).
# Project Director-gated: runs the hook logger and AutoHotkey scripts.
# All temporary output goes under $env:TEMP.
# -Real (make research-probe real=1) adds the real key/click reference steps,
# which wait for the Project Director; without it the run needs no input.
param([switch]$Real)

$ErrorActionPreference = "Stop"

# Key codes are never assumed from a layout (QWERTY, Dvorak, Colemak, custom):
# the calibration step below measures them first (see Measure-KeyMap).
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

# --- build hook logger and input box ---
$boxExe = Join-Path $env:TEMP "away-probe-inputbox.exe"
# the input box is GUI-subsystem: as a console binary it opens a terminal
# window whose title (its path) also matches the box title
foreach ($b in @(@($hookExe, './tool/probe/hooks/cmd/hooks', ''), @($boxExe, './tool/probe/inputbox/cmd/inputbox', '-H=windowsgui'))) {
    go build "-ldflags=$($b[2])" -o $b[0] $b[1]
    if ($LASTEXITCODE -ne 0) { Write-Host "go build failed for $($b[1]) (exit $LASTEXITCODE)"; exit $LASTEXITCODE }
    Write-Host "Built: $($b[0])"
}
Write-Host ""

# --- input box: the send target (tool/probe/inputbox), replaces Notepad ---
# AHK scripts activate it by window class ($boxWin), which nothing else shares.
# It logs the keys it receives to <name>.keys and writes its final text to
# <name>.txt when the stop file appears.
$boxTitle = "away-probe-input"
$boxWin   = "ahk_class AwayProbeInputBox"
function Start-InputBox($name) {
    $script:box = @{
        keys = Join-Path $tmp "$name.keys"
        text = Join-Path $tmp "$name.txt"
        stop = Join-Path $tmp "$name.box-stop"
    }
    $a = "-title $boxTitle -duration 60s -keys `"$($box.keys)`" -text `"$($box.text)`" -stop `"$($box.stop)`""
    $script:box.proc = Start-Process $boxExe -ArgumentList $a -PassThru
    for ($i = 0; $i -lt 50; $i++) {
        if ((Test-Path $box.keys) -and (Select-String -Path $box.keys -Pattern "`tready`t" -Quiet)) { return }
        Start-Sleep -Milliseconds 100
    }
    Write-Host "  inputbox-not-ready $($box.keys)"
}

# Stops the input box and returns its final text ($null if it wrote none).
function Stop-InputBox {
    New-Item -ItemType File -Path $box.stop -Force | Out-Null
    if (-not $box.proc.WaitForExit(5000)) { $box.proc | Stop-Process -Force; Write-Host "  inputbox-killed $($box.keys)" }
    Remove-Item $box.stop -ErrorAction SilentlyContinue
    if (Test-Path $box.text) { return (Get-Content $box.text -Raw) }
    return $null
}

# vk codes of the WM_KEYDOWN lines the input box received
function Get-BoxKeyDowns {
    @(Get-Content $box.keys | Where-Object { $_ -match "`tWM_KEYDOWN`t" } | ForEach-Object { ($_ -split "`t")[2] })
}

# Calibration: send the test characters into the input box and record which
# vk each one arrives as (the WM_KEYDOWN before its WM_CHAR). Returns a map
# char -> vk in the logger's format (0x47); exits if a character is missing.
function Measure-KeyMap([string]$chars) {
    Start-InputBox "calibrate"
    Run-Ahk @"
#Requires AutoHotkey v2.0
Sleep 300
WinActivate "$boxWin"
WinWaitActive "$boxWin",, 3
SendInput "{Raw}$chars"
Sleep 300
"@ "calibrate"
    $text = Stop-InputBox
    $map = @{}
    $lastVk = $null
    foreach ($line in Get-Content $box.keys) {
        $f = $line -split "`t"
        if ($f[1] -eq 'WM_KEYDOWN') { $lastVk = $f[2] }
        elseif ($f[1] -eq 'WM_CHAR' -and $lastVk) {
            $map[[string][char][Convert]::ToInt32($f[2], 16)] = $lastVk
            $lastVk = $null
        }
    }
    $missing = @($chars.ToCharArray() | Where-Object { -not $map.ContainsKey([string]$_) })
    Write-Host ("Calibration: sent [{0}], box got [{1}]" -f $chars, $text)
    Write-Host ("  " + (($chars.ToCharArray() | ForEach-Object { "$_=$($map[[string]$_])" }) -join ' '))
    if ($missing.Count) {
        Write-Host "  calibration-failed missing: $($missing -join ''); see $($box.keys)"
        exit 1
    }
    return $map
}

# Runs one AHK script with a hard 15 s timeout. Each run keeps its script and
# output in $tmp\ahk\<nn>-<name>.{ahk,out,err} for inspection; /ErrorStdOut
# sends script errors to the .err file instead of a blocking dialog.
$ahkRun = 0
$ahkDir = Join-Path $tmp "ahk"
New-Item -ItemType Directory -Path $ahkDir -Force | Out-Null
function Run-Ahk($content, $name, $timeoutSec = 15) {
    $script:ahkRun++
    $base = Join-Path $ahkDir ("{0:d2}-{1}" -f $script:ahkRun, ($name -replace '[^\w-]', '_'))
    Set-Content -Path "$base.ahk" -Value $content
    $proc = Start-Process $ahk -ArgumentList "/ErrorStdOut `"$base.ahk`"" -PassThru -NoNewWindow `
        -RedirectStandardOutput "$base.out" -RedirectStandardError "$base.err"
    $failure = $null
    if (-not $proc.WaitForExit($timeoutSec * 1000)) {
        $proc | Stop-Process -Force
        $failure = "timeout ${timeoutSec}s"
    } elseif ($proc.ExitCode -ne 0) {
        $failure = "exit $($proc.ExitCode)"
    } elseif ((Get-Item "$base.err").Length -gt 0) {
        $failure = "stderr"
    }
    if ($failure) {
        Add-Content "$base.err" "away-probe: $failure"
        Write-Host ("  ahk-failed {0} ({1}): {2}.err" -f $name, $failure, $base)
    }
}

function Start-Hook($duration = 120, $name = "hooks") {
    # one log per question, so a later question cannot overwrite an earlier log
    $log = Join-Path $tmp "$name.log"
    $script:hookLog = $log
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
    return $script:hookLog
}

function Wait-RealInput($what) {
    if ($Real) {
        Write-Host "Now $what for reference, then press Enter here."
        Read-Host "Enter to stop logger" | Out-Null
    } else {
        Write-Host "  skipped real-input reference (make research-probe real=1 to include)"
    }
}

# measured key codes for every character Q3/Q5 send (no layout assumed)
$keyMap = Measure-KeyMap "abcdef123"
Write-Host ""

# ============================================================
Write-Host "============================================================"
Write-Host " Q3 - Keyboard injected flag (all AHK send modes)"
Write-Host "============================================================"
Write-Host "The hook logger will run. AutoHotkey sends one key per mode:"
Write-Host "  SendInput -> a, SendEvent -> b, SendPlay -> c, Send -> d,"
Write-Host "  Send {Raw} -> e, SendText -> f"
if ($Real) { Write-Host "Then press a REAL key (e.g. z) for the hardware reference." }
Write-Host "Do not touch the keyboard until prompted."
Write-Host ""
$hookProc = Start-Hook 120 "q3"

Start-InputBox "q3"

# AHK v2 has no SendRaw: Send "{Raw}..." replaces it.
$modes = [ordered]@{
    'SendInput' = @{ key = 'a'; cmd = 'SendInput "a"' }
    'SendEvent' = @{ key = 'b'; cmd = 'SendEvent "b"' }
    'SendPlay'  = @{ key = 'c'; cmd = 'SendPlay "c"' }
    'Send'      = @{ key = 'd'; cmd = 'Send "d"' }
    'SendRaw'   = @{ key = 'e'; cmd = 'Send "{Raw}e"' }
    'SendText'  = @{ key = 'f'; cmd = 'SendText "f"' }
}
foreach ($m in $modes.Keys) {
    $cmd = $modes[$m].cmd
    Write-Host "  running $cmd"
    $content = @"
#Requires AutoHotkey v2.0
Sleep 300
WinActivate "$boxWin"
WinWaitActive "$boxWin",, 3
$cmd
Sleep 300
"@
    Run-Ahk $content "q3-$m"
    Start-Sleep -Seconds 1
}

Write-Host ""
Wait-RealInput "press a REAL hardware key (e.g. z)"

$q3Log = Stop-Hook $hookProc
$q3Text = Stop-InputBox
Write-Host ""
Write-Host "Q3 input box text: [$q3Text]"
Write-Host "Q3 results (WM_KEYDOWN lines):"
$keyDowns = @(Get-Content $q3Log | Where-Object { $_ -match "`tkey`tWM_KEYDOWN" })
# Expected vk is the calibrated one (Send "d" is 0x47 when d sits on the
# G key). SendText sends VK_PACKET (0xe7), not the letter.
# SendPlay is blocked on current Windows, so no key-down is expected.
$vkMap = [ordered]@{}
foreach ($m in $modes.Keys) {
    $vk = if ($m -eq 'SendText') { '0xe7' } else { $keyMap[$modes[$m].key] }
    $vkMap[$vk] = "$m ($($modes[$m].key))"
}
foreach ($vk in $vkMap.Keys) {
    # prefer the injected line: a real key typed during the run can share the vk
    $hits = @($keyDowns | Where-Object { ($_ -split "`t")[4] -eq $vk })
    $line = @($hits | Where-Object { ($_ -split "`t")[3] -eq 'true' }) + $hits | Select-Object -First 1
    if ($line) {
        $f = $line -split "`t"
        Write-Host ("  {0,-15} vk={1,-5} injected={2,-5} flags={3}" -f $vkMap[$vk], $vk, $f[3], $f[9])
    } elseif ($vkMap[$vk] -like 'SendPlay*') {
        Write-Host ("  {0,-15} vk={1,-5} (none, expected: SendPlay is blocked on Windows)" -f $vkMap[$vk], $vk)
    } else {
        Write-Host ("  {0,-15} vk={1,-5} (no WM_KEYDOWN captured)" -f $vkMap[$vk], $vk)
    }
}
$other = @($keyDowns | Where-Object { -not ($vkMap.Keys -contains ($_ -split "`t")[4]) })
if ($Real) {
    # hardware reference: real keys only (injected=false)
    $hw = @($other | Where-Object { ($_ -split "`t")[3] -eq 'false' })
    Write-Host ""
    Write-Host ("  hardware-reference key lines: {0}" -f $hw.Count)
    foreach ($line in ($hw | Select-Object -First 10)) {
        $f = $line -split "`t"
        Write-Host ("    vk={0} injected={1} flags={2}" -f $f[4], $f[3], $f[9])
    }
}
$stray = @($other | Where-Object { ($_ -split "`t")[3] -eq 'true' })
if ($stray.Count) {
    Write-Host ("  unexpected injected key-downs: {0}" -f (($stray | ForEach-Object { ($_ -split "`t")[4] }) -join ', '))
}
Write-Host ""

# ============================================================
Write-Host "============================================================"
Write-Host " Q4 - Mouse injected flag"
Write-Host "============================================================"
Write-Host "The hook logger will run. AutoHotkey performs clicks:"
Write-Host "  Click, Click (Right), Send {Click}"
if ($Real) { Write-Host "Then perform a REAL mouse click for reference." }
Write-Host ""
$hookProc = Start-Hook 120 "q4"

$clicks = @('Click', 'Click "Right"', 'Send "{Click}"')
foreach ($c in $clicks) {
    Write-Host "  running $c"
    $content = @"
#Requires AutoHotkey v2.0
Sleep 300
$c
Sleep 300
"@
    Run-Ahk $content "q4-$c"
    Start-Sleep -Seconds 1
}

Write-Host ""
Wait-RealInput "perform a REAL mouse click"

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
Write-Host "  baseline (no hook) and installed (hook), captures the input box"
Write-Host "  text and keys, and compares order/completeness."
Write-Host ""

$seqScript = @"
#Requires AutoHotkey v2.0
Sleep 300
WinActivate "$boxWin"
WinWaitActive "$boxWin",, 3
SendInput "abc123{Enter}"
Sleep 500
"@

# --- baseline (no hook) ---
Write-Host "Q5 baseline: starting input box, sending sequence (no hook)..."
Start-InputBox "q5-baseline"
Run-Ahk $seqScript "q5-baseline"
$baseText = Stop-InputBox
$baseBoxKeys = Get-BoxKeyDowns
Write-Host "  baseline text: [$baseText]"

# --- installed (hook) ---
Write-Host "Q5 installed: starting hook logger + input box, sending sequence..."
$hookProc = Start-Hook 60 "q5"
Start-InputBox "q5-installed"
Run-Ahk $seqScript "q5-installed"
$instText = Stop-InputBox
$instBoxKeys = Get-BoxKeyDowns
$instLog  = Stop-Hook $hookProc

# key-down sequences: what the hook saw and what the input box received
$instKeys = @(Get-Content $instLog | Where-Object { $_ -match "`tkey`tWM_KEYDOWN" } | ForEach-Object { ($_ -split "`t")[4] })
Write-Host "  installed text: [$instText]"
Write-Host ""

# abc123{Enter} in the calibrated vk codes; Enter is VK_RETURN on every layout
$expectedVks = @('a','b','c','1','2','3' | ForEach-Object { $keyMap[$_] }) + '0xd'
$expectedStr = $expectedVks -join ','
$hookStr     = $instKeys -join ','
$boxBaseStr  = $baseBoxKeys -join ','
$boxInstStr  = $instBoxKeys -join ','

$normBase  = "$baseText" -replace "`r`n", "`n" -replace "`r", "`n"
$normInst  = "$instText" -replace "`r`n", "`n" -replace "`r", "`n"
$checks = [ordered]@{
    'text baseline==installed' = ($normBase -eq $normInst)
    'text is abc123 + newline' = ($normInst -eq "abc123`n")
    'hook saw expected keys'   = ($hookStr -eq $expectedStr)
    'box got expected keys'    = ($boxInstStr -eq $expectedStr)
    'box keys same as baseline' = ($boxInstStr -eq $boxBaseStr)
}

Write-Host "Q5 comparison:"
Write-Host "  expected      : $expectedStr"
Write-Host "  hook saw      : $hookStr"
Write-Host "  box baseline  : $boxBaseStr"
Write-Host "  box installed : $boxInstStr"
foreach ($k in $checks.Keys) { Write-Host ("  {0,-26}: {1}" -f $k, $checks[$k]) }
if ($checks.Values -notcontains $false) {
    Write-Host "  RESULT: PASS"
} else {
    Write-Host "  RESULT: FAIL"
    foreach ($k in $checks.Keys) { if (-not $checks[$k]) { Write-Host "    - $k" } }
}
Write-Host ""

# --- cleanup ---
Write-Host "Temp output kept at: $tmp"
Write-Host "Done. Review logs there if needed; remove the folder when finished."