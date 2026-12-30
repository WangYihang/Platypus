# Self-contained install end-to-end for Windows (Windows PowerShell 5.1 or
# PowerShell 7). Run ELEVATED: as administrator the install command registers
# the service platypus-agent (internal/core/install_script_ps1.go:140), which is
# exactly the path this test exercises — service_windows.go sets the look-only
# mark before the first start, and that had never run on real Windows.
#
# It stands up a trial server, runs the REAL install one-liner, and checks:
#   - look-only install -> host online and look-only;
#   - Restart-Service platypus-agent -> host comes back, still look-only;
#   - teardown (--service remove) deletes the service and C:\ProgramData\Platypus\agent.
# Artifacts must already be built (run build-artifacts.sh first, e.g. via bash on
# the runner); $OutDir defaults to build/install-e2e under the repo.
param(
  [int]$Port = 19443,
  [string]$OutDir = "$PSScriptRoot\..\..\build\install-e2e"
)
$ErrorActionPreference = "Stop"
$ProgramFilesBin = Join-Path $env:ProgramFiles "Platypus\platypus-agent.exe"
$ServiceData     = Join-Path $env:ProgramData "Platypus\agent"

function Fail($m){ Write-Error "install-e2e FAIL: $m"; exit 1 }
function Ok($m){ Write-Host "  ok: $m" }

# PS 5.1 has no -SkipCertificateCheck; accept the trial's self-signed cert.
Add-Type 'public class PlatypusAnyCert{public static void On(){System.Net.ServicePointManager.ServerCertificateValidationCallback=delegate{return true;};}}'
[PlatypusAnyCert]::On()
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$Base = "https://127.0.0.1:$Port/api/v1"
function Api($method,$path,$body,$tok){
  $h=@{}; if($tok){$h["Authorization"]="Bearer $tok"}
  $args=@{ Method=$method; Uri="$Base$path"; Headers=$h; UseBasicParsing=$true }
  if($body -ne $null){ $args["Body"]=($body|ConvertTo-Json -Compress); $args["ContentType"]="application/json" }
  return Invoke-RestMethod @args
}

$srv = Join-Path $OutDir "platypus-server.exe"
if(-not (Test-Path $srv)){ Fail "no server at $srv — run build-artifacts.sh first" }
$data = Join-Path $OutDir "data"
Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $data "platypus.db"),(Join-Path $data "bootstrap.secret")
$env:PLATYPUS_DEV="1"; $env:PLATYPUS_DATA_DIR=$data
$env:PLATYPUS_LISTEN="0.0.0.0:$Port"; $env:PLATYPUS_EXTERNAL_ADDR="127.0.0.1:$Port"
$server = Start-Process -FilePath $srv -PassThru -WindowStyle Hidden -RedirectStandardError (Join-Path $OutDir "server.log") -RedirectStandardOutput (Join-Path $OutDir "server.out")
try {
  $secretFile = Join-Path $data "bootstrap.secret"
  for($i=0; $i -lt 60 -and -not (Test-Path $secretFile); $i++){ Start-Sleep -Milliseconds 500 }
  if(-not (Test-Path $secretFile)){ Fail "no bootstrap secret; see $OutDir\server.log" }
  $secret = (Get-Content $secretFile -Raw).Trim()
  $tok = (Api POST "/auth/bootstrap" @{secret=$secret;username="root";password="install e2e 42"} $null).session_token
  $proj = (Api GET "/projects" $null $tok).projects[0].id
  $iss = Api POST "/projects/$proj/install-artifacts" @{target_os="windows";target_arch="amd64";ttl_seconds=3600;max_uses=9;server_endpoint="127.0.0.1:$Port";auto_approve=$true} $tok
  $cmd = $iss.install_commands_strict.powershell

  # Case: look-only install as administrator -> service, online, look-only.
  Write-Host "case: look-only install (service)"
  $env:PLATYPUS_LOOK_ONLY="1"
  Invoke-Expression $cmd
  if(-not (Get-Service platypus-agent -ErrorAction SilentlyContinue)){ Fail "service platypus-agent was not created (are you elevated?)" }
  function OnlineLookOnly(){
    for($i=0; $i -lt 30; $i++){
      $hs = (Api GET "/projects/$proj/hosts" $null $tok).hosts
      foreach($h in $hs){ if($h.online -and $h.look_only){ return $true } }
      Start-Sleep -Seconds 1
    }
    return $false
  }
  if(-not (OnlineLookOnly)){ Fail "host did not come online look-only" }
  Ok "host online and look_only=true; service platypus-agent present"

  # Case: restart the service -> comes back, still look-only.
  Write-Host "case: restart service"
  Restart-Service platypus-agent
  if(-not (OnlineLookOnly)){ Fail "host did not return look-only after Restart-Service" }
  Ok "host back online and still look-only after Restart-Service"
}
finally {
  # Teardown: remove the service and its data (ProgramData, not a user ~/.platypus).
  if(Test-Path $ProgramFilesBin){ & $ProgramFilesBin --service remove | Out-Null }
  if(Get-Service platypus-agent -ErrorAction SilentlyContinue){ Fail "teardown left the service" } else { Ok "service removed" }
  if(Test-Path $ServiceData){ Fail "teardown left $ServiceData" } else { Ok "service data removed" }
  if($server -and -not $server.HasExited){ Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue }
}
Write-Host "install-e2e PASS (windows/amd64)"
