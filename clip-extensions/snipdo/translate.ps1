param([string]$PLAIN_TEXT)

if ([string]::IsNullOrWhiteSpace($PLAIN_TEXT)) { return }

# The installer records the actual directory, including custom locations.
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\app.sotto'
$dir = (Get-ItemProperty -LiteralPath $key -ErrorAction SilentlyContinue).InstallLocation
if (!$dir) { $dir = Join-Path $env:LOCALAPPDATA 'Programs\Sotto' }
$exe = Join-Path $dir 'Sotto.exe'
if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    Write-Error 'Sotto.exe not found'
    return
}

$start = New-Object System.Diagnostics.ProcessStartInfo
$start.FileName = $exe
$start.Arguments = '--translate-stdin'
$start.UseShellExecute = $false
$start.RedirectStandardInput = $true
$start.CreateNoWindow = $true

# Send UTF-8 independent of the console code page. A cold launch stays resident.
$process = [System.Diagnostics.Process]::Start($start)
try {
    $bytes = [System.Text.Encoding]::UTF8.GetBytes($PLAIN_TEXT)
    $process.StandardInput.BaseStream.Write($bytes, 0, $bytes.Length)
} finally {
    $process.StandardInput.BaseStream.Close()
    $process.Dispose()
}
