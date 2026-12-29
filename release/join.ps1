# Puts nlink into ~\.nlink\bin and that folder on your PATH. No administrator.
#
#   iex "& { $(irm @RELAY@/install.ps1) }"
#
# With the code of an invitation it accepts that, and does no more than it needs: no account, and nothing outside ~\.nlink.
#
#   iex "& { $(irm @RELAY@/join.ps1) } CODE [--name NAME]"
#
# or in two steps, to read this first and to keep the code out of the history:
#
#   irm @RELAY@/join.ps1 -OutFile join.ps1
#   $env:NLINK_INVITE = Get-Content file-with-the-code
#   powershell -ExecutionPolicy Bypass -File join.ps1
#
# On Linux, on a Mac and in Git Bash there is @RELAY@/install instead.
#
# This file must stay ASCII without a BOM, and within what Windows PowerShell 5.1 knows. It must not call exit, which
# would close the window of whoever runs it with iex; and what it sets must stay inside its own block.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # 5.1 downloads many times slower while it draws the bar

    $sums = @'
@SUMS@
'@
    # Not Get-FileHash: 5.1 does not find it when it was started from a newer PowerShell.
    $sha256 = {
        $in = [IO.File]::OpenRead($args[0])
        $by = [Security.Cryptography.SHA256]::Create()
        try { -join ($by.ComputeHash($in) | ForEach-Object { $_.ToString('x2') }) } finally { $in.Dispose(); $by.Dispose() }
    }
    # Not [RuntimeInformation]: the PSReadLine that Windows comes with puts an empty one in its place in every window.
    # Not $env:PROCESSOR_ARCHITECTURE: that is this process's, not the computer's.
    $system = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
    $arch = switch ((Get-ItemProperty -LiteralPath $system).PROCESSOR_ARCHITECTURE) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "nlink: there is no program for $_ here, only for x64 and Arm64" }
    }
    $own = "nlink-windows-$arch"
    $bin = Join-Path $env:USERPROFILE '.nlink\bin'
    $program = Join-Path $bin 'nlink.exe'
    # Downloads one program, unless the right one is there. This computer's own is tried first.
    $get = {
        param($file, $program)
        $want = ($sums -split "`r?`n" | Where-Object { $_.EndsWith("  $file") }) -replace ' .*'
        if (-not $want) { throw "nlink: this script does not know $file" }
        if ((Test-Path -LiteralPath $program) -and (& $sha256 $program) -eq $want) { return }
        $new = Join-Path $bin ('.new-' + [guid]::NewGuid().ToString('N'))
        [void][IO.Directory]::CreateDirectory($new)
        try {
            try { Invoke-WebRequest -UseBasicParsing "@RELAY@/$file.gz" -OutFile "$new\gz" }
            catch { throw "nlink: could not download @RELAY@/$file.gz: $_" }
            $from = $to = $null
            try {
                $from = New-Object IO.Compression.GZipStream([IO.File]::OpenRead("$new\gz"), [IO.Compression.CompressionMode]::Decompress)
                $to = [IO.File]::Create("$new\nlink.exe")
                $from.CopyTo($to)
            } catch { throw 'nlink: the download is damaged: try again' }
            finally {
                if ($to) { $to.Dispose() }
                if ($from) { $from.Dispose() }
            }
            if ((& $sha256 "$new\nlink.exe") -ne $want) {
                throw 'nlink: the download is not the program this script was made for: try again'
            }
            if ($file -eq $own) {
                & "$new\nlink.exe" --version | Out-Null
                if ($LASTEXITCODE -ne 0) { throw 'nlink: the program does not run here' }
            }
            # One that is running cannot be written over, but it can be moved out of the way.
            if (Test-Path -LiteralPath $program) { [IO.File]::Move($program, "$new.old") }
            [IO.File]::Move("$new\nlink.exe", $program)
        } finally {
            Remove-Item -LiteralPath $new -Recurse -Force -ErrorAction SilentlyContinue
            Get-ChildItem -LiteralPath $bin -Filter '.new-*.old' -Force | Remove-Item -Force -ErrorAction SilentlyContinue
        }
    }
    & $get $own $program
    Write-Host "$(& $program --version)  $program"
    if ($args.Count -gt 0 -or $env:NLINK_INVITE) {
        & $program join @args --relay "@RELAY@"
        if ($LASTEXITCODE -ne 0) { throw 'nlink: join failed' }
        return
    }
    foreach ($other in 'nlink-linux-amd64', 'nlink-linux-arm64', 'nlink-mac-amd64', 'nlink-mac-arm64') { # for nlink add
        & $get $other (Join-Path $bin $other)
    }
    # Read and written as it is stored: [Environment] would replace the %NAMES% in it with what they are now.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    try {
        $path = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        if (($path -split ';') -notcontains $bin) {
            $key.SetValue('Path', ($path.TrimEnd(';') + ';' + $bin).TrimStart(';'), 'ExpandString')
            [Environment]::SetEnvironmentVariable('NLINK_INSTALLED', $null, 'User') # no change; it tells Windows to look
            Write-Host 'Added it to your PATH'
        }
    } finally { $key.Dispose() }
    if (($env:Path -split ';') -notcontains $bin) { $env:Path = $env:Path.TrimEnd(';') + ';' + $bin }
    Write-Host "`nNext:`n`n  nlink config"
} @args
