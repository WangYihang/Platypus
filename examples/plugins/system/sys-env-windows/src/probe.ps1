$ErrorActionPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$agent = (Get-CimInstance Win32_Process -Filter "ProcessId=$PID").ParentProcessId
$process = Get-Process -Id $agent
$hku = [Microsoft.Win32.Registry]::Users
$users = @(foreach ($sid in $hku.GetSubKeyNames()) {
  if ($sid -notmatch '^S-[\d-]+$') { continue }
  $key = $hku.OpenSubKey("$sid\Environment")
  if (-not $key) { continue }
  $variables = @{}
  foreach ($n in $key.GetValueNames()) {
    if ($n) { $variables[$n] = [string]$key.GetValue($n, '', 'DoNotExpandEnvironmentNames') }
  }
  $name = $null
  try { $name = (New-Object Security.Principal.SecurityIdentifier $sid).Translate([Security.Principal.NTAccount]).Value } catch {}
  @{ sid = $sid; name = $name; variables = $variables }
})
ConvertTo-Json -Compress -Depth 5 -InputObject @{
  pid = [int]$agent; name = $process.ProcessName; path = $process.Path
  process = [Environment]::GetEnvironmentVariables('Process')
  machine = [Environment]::GetEnvironmentVariables('Machine')
  users = $users
}
