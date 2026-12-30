package core

import (
	"encoding/base64"
	"strings"

	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/shellquote"
)

// This file holds the PowerShell (Windows) install-script rendering, split
// out of install_script.go to keep each file under the length limit.

// renderInstallScriptPS1ForPlatforms is the PowerShell script for Windows, for
// ?os=windows. It does what the POSIX script does, with the same check of the
// sha256, and stays as short.
func renderInstallScriptPS1ForPlatforms(r *enrollment.ConsumeResult, pins installPins, distributorHost string, forceInsecureDownload bool, platforms []ManifestArtifact) string {
	host, port := splitHostPort(r.ServerEndpoint)
	base := "https://" + distributorHost
	lines := []string{
		"# Platypus agent bootstrap (Windows / PowerShell).",
		"# One-shot enrollment; the download token is burnt on first hit.",
		"$ErrorActionPreference = 'Stop'",
		// Windows PowerShell redraws its progress bar for every chunk,
		// which makes the download in a console many times slower.
		"$ProgressPreference = 'SilentlyContinue'",
		// Windows PowerShell 5.1 starts with TLS 1.0, which the ingress
		// refuses with a misleading error. The one-liner sets this too, but
		// the script may be pasted without it.
		"[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12",
		"$AgentHost = " + shellquote.PowerShell(host),
		"$AgentPort = " + shellquote.PowerShell(port),
		"$AgentToken = " + shellquote.PowerShell(r.PATPlaintext),
		"$AgentServerKey = " + shellquote.PowerShell(pins.ServerKey),
		"$DistBase  = " + shellquote.PowerShell(base),
	}
	if pins.TLSCAPEM != "" {
		lines = append(lines,
			"$env:PLATYPUS_TLS_CA = "+shellquote.PowerShell(base64.StdEncoding.EncodeToString([]byte(pins.TLSCAPEM))),
		)
	}
	// caPinned: a server CA is carried and the download is verified, so Windows
	// PowerShell 5.1 sets the callback and the download block gains a fallback
	// to the system roots (W1). $PlatypusCAPinned drives that fallback at run
	// time; it stays false on PowerShell 7, which does not set the callback.
	caPinned := pins.TLSCAPEM != "" && !forceInsecureDownload
	if caPinned {
		lines = append(lines, "$PlatypusCAPinned = $false")
	}
	lines = append(lines, ps1TLSValidation(pins, forceInsecureDownload)...)
	lines = append(lines, ps1PlatformDetectionLines(resolveSupportedTargets(platforms))...)
	lines = append(lines,
		"$Bin = Join-Path $env:TEMP (\"platypus-agent-\" + [Guid]::NewGuid().ToString('N') + \".exe\")",
		"$Url = \"$DistBase/v1/artifacts/windows/$Arch/latest\"",
		// Try Invoke-WebRequest first (works on every supported PS
		// version), fall through to Start-BitsTransfer (built-in
		// since Windows 7) when IWR fails — useful when corporate
		// proxies block IWR but allow BITS.
		"$DownloadOk = $false",
	)
	if caPinned {
		// Set the callback here, right before the download, and restore it in a
		// finally below — so a script that stops earlier never leaves the
		// session's certificate callback changed, and the restore runs whether
		// the download succeeds, fails, or throws under $ErrorActionPreference
		// 'Stop' (W1).
		lines = append(lines,
			"if ($PlatypusCAPinned) { [PlatypusServerCA]::On([Convert]::FromBase64String($env:PLATYPUS_TLS_CA)) }",
			"try {",
		)
	}
	lines = append(lines,
		"try {",
		"  Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Bin",
		"  $DownloadOk = $true",
		"} catch {",
	)
	if forceInsecureDownload {
		// No Start-BitsTransfer here: BITS ignores the callback that accepts
		// the certificate, so it would only replace the error of
		// Invoke-WebRequest with a misleading one.
		lines = append(lines,
			"  Write-Error \"Invoke-WebRequest failed in force-insecure mode: $($_.Exception.Message)\"; exit 1",
		)
	} else if caPinned {
		// A proxy in front may serve a public certificate the pinned CA does not
		// vouch for, so on PS 5.1 Invoke-WebRequest fails through the callback
		// though the system roots would accept it. Rather than lean on BITS
		// (which locked-down WinRM/Ansible sessions often block), restore the
		// previous callback — the default .NET validation, which checks the name
		// against the system roots — and try once more; the carried CA stays the
		// first choice, as on Unix. BITS (system trust store) is the last resort.
		// The sha256 is checked whichever path ran. The callback is always put
		// back as it was found.
		lines = append(lines,
			"  $FirstErr = $_.Exception.Message",
			"  if ($PlatypusCAPinned) {",
			"    Write-Warning \"Invoke-WebRequest failed with the pinned CA: $FirstErr. Retrying against the system roots...\"",
			"    [System.Net.ServicePointManager]::ServerCertificateValidationCallback = $PlatypusPrevTLSCallback",
			"    try { Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $Bin; $DownloadOk = $true } catch { $FirstErr = $_.Exception.Message }",
			"  }",
			"  if (-not $DownloadOk) {",
			"    Write-Warning \"Invoke-WebRequest failed: $FirstErr. Trying Start-BitsTransfer...\"",
			"    try { Start-BitsTransfer -Source $Url -Destination $Bin -ErrorAction Stop; $DownloadOk = $true }",
			"    catch { Write-Error \"Start-BitsTransfer also failed: $($_.Exception.Message)\" }",
			"  }",
		)
	} else {
		// Verified against the system roots already (a public certificate, or
		// PowerShell 7's own store): the only reasons IWR fails here are
		// network-level, so BITS is the one fallback.
		lines = append(lines,
			"  Write-Warning \"Invoke-WebRequest failed: $($_.Exception.Message). Trying Start-BitsTransfer...\"",
			"  try { Start-BitsTransfer -Source $Url -Destination $Bin -ErrorAction Stop; $DownloadOk = $true }",
			"  catch { Write-Error \"Start-BitsTransfer also failed: $($_.Exception.Message)\" }",
		)
	}
	lines = append(lines, "}")
	if caPinned {
		// Close the outer try and restore the session's certificate callback in
		// a finally, so it is left as it was found whichever path ran and even
		// if the download block threw (W1).
		lines = append(lines,
			"} finally {",
			"  if ($PlatypusCAPinned) { [System.Net.ServicePointManager]::ServerCertificateValidationCallback = $PlatypusPrevTLSCallback }",
			"}",
		)
	}
	lines = append(lines,
		"if (-not $DownloadOk) { Write-Error 'platypus: no working downloader on this Windows host'; exit 1 }",
	)
	lines = append(lines, ps1ChecksumLines(platforms)...)
	lines = append(lines,
		// An agent that does not know the option would ignore it.
		"if ($env:PLATYPUS_LOOK_ONLY -and -not ((& $Bin --help | Out-String).Contains('PLATYPUS_LOOK_ONLY'))) { Remove-Item -Force -LiteralPath $Bin; Write-Error 'platypus: this version of the agent cannot be set to look only; nothing was installed'; exit 1 }",
		// As administrator the agent becomes a service: it copies itself
		// and goes on without this console. For anybody else it says that it
		// ends with the window, if it starts at all.
		"$Service = @()",
		"if (([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { $Service = '--service', 'install' }",
		// Like the POSIX script, the token goes to the agent in the environment
		// and not as an argument. This session does not keep it.
		"$env:PLATYPUS_INSTALL_TOKEN = $AgentToken",
		// The key with "=", as it may start with "-"; in quotes, as PowerShell
		// does not expand every bare word that starts with "-".
		"try { & $Bin @Service --server \"${AgentHost}:${AgentPort}\" \"--server-key=$AgentServerKey\" } finally { Remove-Item Env:PLATYPUS_INSTALL_TOKEN -ErrorAction SilentlyContinue }",
		"$Code = $LASTEXITCODE",
		"Remove-Item -Force -LiteralPath $Bin -ErrorAction SilentlyContinue",
		"if ($Code) { exit $Code }",
	)
	return strings.Join(lines, "\r\n") + "\r\n"
}

// ps1ChecksumLines checks the downloaded $Bin against the sha256 the
// manifest lists for windows/$Arch, embedded in the script, and
// deletes it and stops on a mismatch or when none is listed.
func ps1ChecksumLines(platforms []ManifestArtifact) []string {
	lines := []string{"$WantSha256 = ''"}
	for _, a := range platforms {
		sum, ok := artifactSHA256(a)
		if !ok || a.OS != "windows" {
			continue
		}
		lines = append(lines, "if ($Arch -eq "+shellquote.PowerShell(a.Arch)+") { $WantSha256 = "+shellquote.PowerShell(sum)+" }")
	}
	return append(lines,
		"if (-not $WantSha256) { Remove-Item -Force -LiteralPath $Bin; Write-Error \"platypus: the server lists no sha256 for windows/$Arch; refusing to run an unverified agent binary\"; exit 1 }",
		"$GotSha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $Bin).Hash.ToLowerInvariant()",
		"if ($GotSha256 -ne $WantSha256) { Remove-Item -Force -LiteralPath $Bin; Write-Error \"platypus: sha256 mismatch for the downloaded agent (got $GotSha256, want $WantSha256); not running it\"; exit 1 }",
	)
}

// PS1AcceptAnyCert makes Windows PowerShell 5.1 accept any certificate. The
// callback is compiled, as .NET calls it on a thread without a runspace, where
// a script block fails. It has neither `$` nor `"`, so that it can be pasted
// into cmd.exe too.
const PS1AcceptAnyCert = "Add-Type 'public class PlatypusAnyCert{public static void On(){System.Net.ServicePointManager.ServerCertificateValidationCallback=delegate{return true;};}}';[PlatypusAnyCert]::On()"

// ps1ServerCACmdSafe is the Windows PowerShell 5.1 class that accepts a
// certificate only if the system or the given CA vouches for it, and only for
// the right name. It is the one-liner form of ps1TLSValidation's compiled
// class: on a single line and with neither `$` nor `"`, so the whole install
// command can be pasted into cmd.exe. The class is compiled for the same
// reason as PS1AcceptAnyCert (.NET calls the callback off the runspace).
//
// Its name differs from ps1TLSValidation's PlatypusServerCA on purpose: the
// one-liner fetches and runs the install script in the same process (iwr |
// iex), so both class definitions are compiled in that one process. Two
// Add-Type of the same class name throw, and $ErrorActionPreference='Stop' in
// the served script would then end the whole run.
const ps1ServerCACmdSafe = "Add-Type 'using System;using System.Net;using System.Net.Security;using System.Security.Cryptography.X509Certificates;public class PlatypusServerCACmd{public static void On(byte[] pem){var ca=new X509Certificate2(pem);ServicePointManager.ServerCertificateValidationCallback=delegate(object s,X509Certificate cert,X509Chain chain,SslPolicyErrors err){if(cert==null||(err&SslPolicyErrors.RemoteCertificateNameMismatch)!=0)return false;var ch=new X509Chain();ch.ChainPolicy.ExtraStore.Add(ca);ch.ChainPolicy.RevocationMode=X509RevocationMode.NoCheck;ch.ChainPolicy.VerificationFlags=X509VerificationFlags.AllowUnknownCertificateAuthority;if(!ch.Build(new X509Certificate2(cert)))return false;foreach(var e in ch.ChainElements){if(e.Certificate.Thumbprint==ca.Thumbprint)return true;}return false;};}}'"

// PS1ServerCAInline returns the Windows PowerShell 5.1 snippet that trusts the
// given CA (base64 DER-or-PEM bytes) for the server's certificate. It carries
// no `$` and no `"`, so it survives a paste into cmd.exe. The CA is a base64
// literal, which has only characters that need no quoting.
func PS1ServerCAInline(base64CA string) string {
	return ps1ServerCACmdSafe + ";[PlatypusServerCACmd]::On([Convert]::FromBase64String('" + base64CA + "'))"
}

// ps1TLSValidation sets how the download checks the certificate: not at all
// when the operator chose that; with the server's own CA, by the system or
// that CA, for the name asked for; else by the system alone. PowerShell 7 does
// not use ServicePointManager.
func ps1TLSValidation(pins installPins, forceInsecureDownload bool) []string {
	switch {
	case forceInsecureDownload:
		return []string{
			"Write-Warning 'insecure download mode forced by install command selection; skipping TLS verification on agent download'",
			"if ($PSVersionTable.PSVersion.Major -ge 6) { $PSDefaultParameterValues['Invoke-WebRequest:SkipCertificateCheck'] = $true } else { " + PS1AcceptAnyCert + " }",
		}
	case pins.TLSCAPEM != "":
		// Compiled for the same reason as PS1AcceptAnyCert. Define the class and
		// save the previous callback here, but set the callback only just before
		// the download (the download block calls On()), so a script that stops
		// before the download never leaves the session's callback changed. The
		// saved callback is what the download block restores — to retry against
		// the system roots, and to leave the session as it was found.
		return []string{
			"if ($PSVersionTable.PSVersion.Major -lt 6) {",
			"$PlatypusPrevTLSCallback = [System.Net.ServicePointManager]::ServerCertificateValidationCallback",
			"Add-Type @'",
			ps1ServerCAClass,
			"'@",
			"$PlatypusCAPinned = $true",
			"}",
		}
	default:
		return nil
	}
}

// ps1ServerCAClass is the C# of the served script's PlatypusServerCA, the class
// Windows PowerShell 5.1 uses to trust the server's CA for the agent download.
// Its name is deliberately not the command one-liner's PlatypusServerCACmd: the
// one-liner's `iwr | iex` runs both class definitions in the same process, and
// two Add-Type of one name throw under $ErrorActionPreference='Stop'.
const ps1ServerCAClass = `using System.Net; using System.Net.Security; using System.Security.Cryptography.X509Certificates;
public class PlatypusServerCA {
  public static void On(byte[] pem) {
    var ca = new X509Certificate2(pem);
    ServicePointManager.ServerCertificateValidationCallback = delegate(object s, X509Certificate cert, X509Chain chain, SslPolicyErrors err) {
      if (cert == null || (err & SslPolicyErrors.RemoteCertificateNameMismatch) != 0) return false;
      var ch = new X509Chain();
      ch.ChainPolicy.ExtraStore.Add(ca);
      ch.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;
      ch.ChainPolicy.VerificationFlags = X509VerificationFlags.AllowUnknownCertificateAuthority;
      if (!ch.Build(new X509Certificate2(cert))) return false;
      foreach (var e in ch.ChainElements) if (e.Certificate.Thumbprint == ca.Thumbprint) return true;
      return false;
    };
  }
}`
