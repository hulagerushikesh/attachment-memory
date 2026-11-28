# Installs Attachment Memory on Windows.
#
#   irm https://raw.githubusercontent.com/hulagerushikesh/attachment-memory/main/install.ps1 | iex
#
# It downloads one program file for this computer from the project's GitHub
# releases, checks it against the published checksum, puts it in
# %USERPROFILE%\.attachment-memory\bin, and connects it to Claude Code (your
# settings are backed up first).
# Undo with: & "$env:USERPROFILE\.attachment-memory\bin\attachment-memory.exe" remove claude-code

$ErrorActionPreference = 'Stop'
$Version = '0.3.0'
$Repo = 'hulagerushikesh/attachment-memory'

$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "attachment-memory_${Version}_windows_${arch}.exe"
$base = if ($env:AM_DOWNLOAD_BASE) { $env:AM_DOWNLOAD_BASE } else { "https://github.com/$Repo/releases/download/v$Version" }
$home_ = if ($env:AM_HOME) { $env:AM_HOME } else { Join-Path $env:USERPROFILE '.attachment-memory' }
$dir = Join-Path $home_ 'bin'
New-Item -ItemType Directory -Force -Path $dir | Out-Null

$tmp = Join-Path $dir ".install-$PID.exe"
$sums = Join-Path $dir ".install-$PID.sums"
try {
    Write-Host "Downloading Attachment Memory $Version for windows/$arch..."
    Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $tmp
    Invoke-WebRequest -UseBasicParsing -Uri "$base/checksums.txt" -OutFile $sums

    $want = (Get-Content $sums | Where-Object { ($_ -split '\s+')[1] -in @($asset, "*$asset") } | ForEach-Object { ($_ -split '\s+')[0] }) | Select-Object -First 1
    $got = (Get-FileHash -Algorithm SHA256 $tmp).Hash.ToLower()
    if (-not $want -or $want.ToLower() -ne $got) {
        throw 'the download did not match its published checksum, so it was thrown away'
    }
    Write-Host 'Checksum matches.'

    $bin = Join-Path $dir 'attachment-memory.exe'
    Move-Item -Force $tmp $bin
    & $bin setup claude-code
    Write-Host ''
    Write-Host "Installed to $bin"
    Write-Host "Check it any time with: & `"$bin`" doctor"
}
finally {
    Remove-Item -ErrorAction SilentlyContinue $tmp, $sums
}
