$ErrorActionPreference = 'Stop'
# An agent that was started from PowerShell 7 hands on its modules, which do not
# load here.
$env:PSModulePath = "$PSHOME\Modules"
[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false
# Words of Windows depend on its language, so errors leave as numbers.
$out = @{ errors = @{} }
function Try-To($what, [scriptblock]$do) {
  try { . $do } catch {
    $x = $_.Exception
    while ($x.InnerException) { $x = $x.InnerException }
    $out.errors[$what] = '0x{0:X8}' -f $x.HResult
  }
}
$hklm = [Microsoft.Win32.RegistryKey]::OpenBaseKey('LocalMachine', 'Registry64')
# Nothing if there is no such key or value; without the right to read it fails.
function Value($path, $name) {
  $key = $hklm.OpenSubKey($path)
  if ($key) { $key.GetValue($name) } else { $null }
}
# A value of another type fails here, so that it costs its part alone.
function Number($path, $name) {
  $v = Value $path $name
  if ($null -ne $v -and $v -isnot [int]) { throw (New-Object InvalidCastException) }
  $v
}
$epoch = [DateTime]'1970-01-01'
function Unix($utc) { if ($utc) { [int64][Math]::Max([double]0, ([DateTime]$utc - $epoch).TotalSeconds) } }
