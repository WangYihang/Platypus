# Only numbers leave this script, but for the titles of updates. The dates of
# Windows Update are in UTC and do not say so.
$current = 'SOFTWARE\Microsoft\Windows\CurrentVersion'
$policy = 'SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate'

Try-To 'build' {
  $nt = 'SOFTWARE\Microsoft\Windows NT\CurrentVersion'
  $out.build = "$(Value $nt 'CurrentBuildNumber').$(Value $nt 'UBR')"
}
Try-To 'reboot' {
  $keys = "$current\Component Based Servicing\RebootPending", "$current\WindowsUpdate\Auto Update\RebootRequired"
  $out.reboot = @($keys | Where-Object { $hklm.OpenSubKey($_) })
}
Try-To 'settings' {
  $out.service_start = Number 'SYSTEM\CurrentControlSet\Services\wuauserv' 'Start'
  $out.no_auto_update = Number "$policy\AU" 'NoAutoUpdate'
  $out.au_options = Number "$policy\AU" 'AUOptions'
  if ((Number "$policy\AU" 'UseWUServer') -eq 1) { $out.wsus = [string](Value $policy 'WUServer') }
}
Try-To 'automatic' {
  $au = New-Object -ComObject Microsoft.Update.AutoUpdate
  $out.level = $au.Settings.NotificationLevel
  $out.searched_unix = Unix $au.Results.LastSearchSuccessDate
}
Try-To 'updates' {
  # Without the service every call fails, and only after a while.
  if ($out.service_start -eq 4) { $out.errors.updates = '0x80070422'; return }
  $searcher = (New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher()
  # The newest that is not one of the daily definitions of the antivirus.
  $n = [Math]::Min($searcher.GetTotalHistoryCount(), 1000)
  if ($n -gt 0) {
    foreach ($h in $searcher.QueryHistory(0, $n)) {
      if ($h.Operation -ne 1 -or $h.ResultCode -notin 2, 3) { continue }
      if (@($h.Categories | ForEach-Object { $_.CategoryID }) -contains 'e0789628-ce08-4437-be74-2495b842f43b') { continue }
      $out.installed_unix = Unix $h.Date
      break
    }
  }
  # Only what Windows found before. Where it has never searched, it would ask
  # Microsoft in spite of this.
  $searcher.Online = $false
  if ($out.searched_unix) {
    # This can take minutes on a slow host: what is known so far comes first.
    $out.result = -1
    ConvertTo-Json -Compress -Depth 5 -InputObject $out
    $found = $searcher.Search("IsInstalled=0 and IsHidden=0 and Type='Software' and BrowseOnly=0")
    $out.result = $found.ResultCode
    # Nothing missing is also the answer where the results were deleted since.
    $out.cached = $found.Updates.Count -gt 0 -or $searcher.Search('IsInstalled=1').Updates.Count -gt 0
    $out.updates = @(foreach ($u in $found.Updates) {
      @{ title = $u.Title; severity = $u.MsrcSeverity; kb = @($u.KBArticleIDs | ForEach-Object { "$_" })
         categories = @($u.Categories | ForEach-Object { $_.CategoryID }) }
    })
  }
}
