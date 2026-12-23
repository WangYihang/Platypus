# Settings leave this script as numbers, and accounts as SIDs. For each setting
# "policy" is what a policy sets and "local" what the host has of its own.
$policies = 'SOFTWARE\Policies\Microsoft'
$services = 'SYSTEM\CurrentControlSet\Services'
function Setting($name, $policy, $local) { @{ policy = Number $policy $name; local = Number $local $name } }
function Running($service) { [int](Get-Service -Name $service).Status -eq 4 }

$out.now_unix = Unix ([DateTime]::UtcNow)
Try-To 'product' { $out.product = [string](Value 'SYSTEM\CurrentControlSet\Control\ProductOptions' 'ProductType') }

Try-To 'defender' {
  $d = @{ start = Number "$services\WinDefend" 'Start' }
  if ($null -ne $d.start) {
    $own = 'SOFTWARE\Microsoft\Windows Defender'
    $d.running = Running 'WinDefend'
    $d.realtime_off = Setting 'DisableRealtimeMonitoring' "$policies\Windows Defender\Real-Time Protection" "$own\Real-Time Protection"
    $d.off = Setting 'DisableAntiSpyware' "$policies\Windows Defender" $own
    $d.passive = Setting 'PassiveMode' "$policies\Windows Defender" $own
    $d.forced_passive = Number "$policies\Windows Advanced Threat Protection" 'ForceDefenderPassiveMode'
    $updated = Value "$own\Signature Updates" 'AVSignatureApplied'
    if ($updated) { $d.signatures_unix = Unix ([DateTime]::FromFileTimeUtc([BitConverter]::ToInt64($updated, 0))) }
    # Only desktops have this list.
    $others = $hklm.OpenSubKey('SOFTWARE\Microsoft\Security Center\Provider\Av')
    if ($others) { $d.registered = @($others.GetSubKeyNames()) }
  }
  $out.defender = $d
}

Try-To 'firewall' {
  $rules = "$services\SharedAccess\Parameters\FirewallPolicy"
  $gpo = "$policies\WindowsFirewall"
  # By number: domain, private, public. A policy calls the second one Private
  # or Standard, by its age.
  $places = @(
    @("$gpo\DomainProfile", "$rules\Mdm\DomainProfile", "$rules\DomainProfile"),
    @("$gpo\PrivateProfile", "$gpo\StandardProfile", "$rules\Mdm\StandardProfile", "$rules\StandardProfile"),
    @("$gpo\PublicProfile", "$rules\Mdm\PublicProfile", "$rules\PublicProfile"))
  $profiles = foreach ($keys in $places) {
    $p = @{}
    foreach ($name in 'EnableFirewall', 'DefaultInboundAction') {
      $set = @($keys[0..($keys.Count - 2)] | ForEach-Object { Number $_ $name } | Where-Object { $null -ne $_ })
      $p[$name] = @{ policy = $(if ($set.Count) { $set[0] } else { $null }); local = Number $keys[-1] $name }
    }
    $p
  }
  $out.firewall = @{ running = Running 'mpssvc'; profiles = @($profiles) }
}

Try-To 'rdp' {
  $ts = "$policies\Windows NT\Terminal Services"
  $server = 'SYSTEM\CurrentControlSet\Control\Terminal Server'
  $out.rdp = @{
    denied = Setting 'fDenyTSConnections' $ts $server
    nla = Setting 'UserAuthentication' $ts "$server\WinStations\RDP-Tcp"
  }
}

Try-To 'smb1' {
  $out.smb1 = @{
    start = Number "$services\LanmanServer" 'Start'
    value = Number "$services\LanmanServer\Parameters" 'SMB1'
    driver = Test-Path "$env:SystemRoot\System32\drivers\srv.sys"
  }
}

Try-To 'uac' {
  $system = 'SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System'
  $out.uac = @{ enabled = Number $system 'EnableLUA'; prompt = Number $system 'ConsentPromptBehaviorAdmin' }
}

Try-To 'autologon' {
  $logon = 'SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon'
  # Whether there is a password, never the password.
  $out.autologon = @{ on = [string](Value $logon 'AutoAdminLogon'); password = [bool](Value $logon 'DefaultPassword') }
}

Try-To 'bitlocker' {
  $b = @{ enclosure = Number 'SYSTEM\HardwareConfig\Current' 'EnclosureType' }
  $drive = (New-Object -ComObject Shell.Application).NameSpace("$env:SystemDrive\")
  if ($drive) { $b.protection = $drive.Self.ExtendedProperty('System.Volume.BitLockerProtection') }
  $out.bitlocker = $b
}

# A domain controller has the accounts of the domain, and none of its own.
if ($out.product -ne 'LanmanNT') {
  function Sid($entry) { (New-Object Security.Principal.SecurityIdentifier ([byte[]]$entry.InvokeGet('objectSid')), 0).Value }
  Try-To 'administrators' {
    $name = (New-Object Security.Principal.SecurityIdentifier 'S-1-5-32-544').Translate([Security.Principal.NTAccount]).Value.Split('\')[-1]
    $group = [ADSI]"WinNT://$env:COMPUTERNAME/$name,group"
    $out.administrators = @($group.Invoke('Members') | ForEach-Object { Sid ([ADSI]$_) })
  }
  Try-To 'guest' {
    $accounts = ([ADSI]"WinNT://$env:COMPUTERNAME,computer").Children
    [void]$accounts.SchemaFilter.Add('user')
    foreach ($account in $accounts) {
      if ((Sid $account) -notlike '*-501') { continue }
      $out.guest_on = -not ($account.InvokeGet('UserFlags') -band 2)
      break
    }
  }
}
