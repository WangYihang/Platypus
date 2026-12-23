//! The checks. The texts have their Chinese in the web UI, by id: see
//! docs/contributing/translations.md.

use crate::probe::{Probe, Setting};

/// SecurityFinding is what a check found; the check adds its own id and category.
pub struct SecurityFinding {
    pub id: &'static str,
    pub severity: &'static str,
    pub title: &'static str,
    pub description: &'static str,
    pub remediation: &'static str,
    pub evidence: String,
}

pub enum Judged {
    Found(Vec<SecurityFinding>),
    /// There is nothing to judge on such a host.
    NotApplicable,
    NotKnown(String),
}

use Judged::{Found, NotApplicable, NotKnown};

pub struct Check {
    pub id: &'static str,
    pub category: &'static str,
    /// The part of the script it needs.
    pub part: &'static str,
    pub title: &'static str,
    pub description: &'static str,
    pub judge: fn(&Probe) -> Judged,
}

pub const CHECKS: &[Check] = &[
    Check {
        id: "windows.defender",
        category: "system",
        part: "defender",
        title: "Microsoft Defender protects the host",
        description: "Looks at real-time protection and at the age of the definitions. Not judged where another antivirus has registered. A desktop without any is reported. Where Defender is passive or not installed, or stopped on Windows Server, Windows does not say whether another one runs, so the result is not known.",
        judge: defender,
    },
    Check {
        id: "windows.firewall",
        category: "network",
        part: "firewall",
        title: "The Windows firewall is on",
        description: "Looks at the profiles for domain, private and public networks: whether each is on, and whether it blocks what no rule allows. What a policy sets counts before what the host sets.",
        judge: firewall,
    },
    Check {
        id: "windows.rdp",
        category: "network",
        part: "rdp",
        title: "Remote desktop asks who it is first",
        description: "If remote desktop is on, it should ask for the login before it opens a session (network level authentication). That remote desktop is on is not a finding.",
        judge: rdp,
    },
    Check {
        id: "windows.smb1",
        category: "network",
        part: "smb1",
        title: "File sharing refuses SMBv1",
        description: "Looks at whether the host still offers its shares over the first version of the protocol.",
        judge: smb1,
    },
    Check {
        id: "windows.administrators",
        category: "accounts",
        part: "administrators",
        title: "Administrators are named one by one",
        description: "Looks for groups that hold nearly everybody, such as Everyone, Authenticated Users or Domain Users, in the local group Administrators. Members of other groups of the domain are not looked up. Skipped on domain controllers, which have no local groups.",
        judge: administrators,
    },
    Check {
        id: "windows.guest",
        category: "accounts",
        part: "guest",
        title: "The guest account is off",
        description: "Looks at the built-in guest account, by its number and not its name. Skipped on domain controllers.",
        judge: guest,
    },
    Check {
        id: "windows.autologon",
        category: "accounts",
        part: "autologon",
        title: "Nobody is logged on automatically",
        description: "Looks at whether Windows logs an account on when it starts, and whether the registry has a password for that. The password itself is not collected.",
        judge: autologon,
    },
    Check {
        id: "windows.uac",
        category: "system",
        part: "uac",
        title: "Programs ask before they become administrator",
        description: "Looks at whether User Account Control is on, and whether it asks administrators.",
        judge: uac,
    },
    Check {
        id: "windows.bitlocker",
        category: "system",
        part: "bitlocker",
        title: "The system drive of a portable device is encrypted",
        description: "Looks at the BitLocker protection of the system drive. A drive that is not encrypted is only reported on laptops and tablets; protection that is suspended is reported everywhere. Other drives are not looked at.",
        judge: bitlocker,
    },
];

const NOT_READ: &str = "Windows did not say";

fn not_read() -> Judged {
    NotKnown(NOT_READ.into())
}

const DAY: i64 = 86_400;
/// How Defender itself registers.
const DEFENDER: &str = "{D68DDC3A-831F-4FAE-9E44-DA132C1ACF46}";
/// Start of a service that is turned off.
const DISABLED: Option<i64> = Some(4);

fn defender(p: &Probe) -> Judged {
    let Some(d) = &p.defender else {
        return not_read();
    };
    let other = |guid: &String| !guid.eq_ignore_ascii_case(DEFENDER);
    if d.registered.iter().flatten().any(other) {
        return NotApplicable;
    }
    if p.product == "WinNT" && d.registered.is_some() && d.start.is_some() && !d.running {
        return Found(vec![SecurityFinding {
            id: "windows.defender.off",
            severity: "high",
            title: "No antivirus protects the host",
            description: "Microsoft Defender does not run, and no other antivirus has registered with Windows. Malware that gets onto the host can run.",
            remediation: "If the host has an antivirus that does not register with Windows, nothing is to be done. Otherwise turn Defender on under Windows Security, Virus & threat protection. If it does not stay on, look for a policy that turns it off (`HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows Defender`).",
            evidence: format!("the service WinDefend is not running (Start = {}), and no other antivirus is registered", d.start.unwrap_or_default()),
        }]);
    }
    let passive = d.forced_passive == Some(1) || d.passive.get().is_some_and(|v| v != 0);
    if d.start.is_none() || !d.running || passive || d.off.get() == Some(1) {
        let state = match d.start {
            None => "not installed",
            Some(_) if passive && d.running => "passive",
            Some(_) => "not running",
        };
        return NotKnown(format!(
            "Defender is {state}, and Windows does not say whether another antivirus runs"
        ));
    }
    let mut found = vec![];
    if d.realtime_off.get() == Some(1) {
        found.push(SecurityFinding {
            id: "windows.defender.realtime_off",
            severity: "high",
            title: "Real-time protection of Microsoft Defender is off",
            description: "Defender is the antivirus of this host, but does not look at files and programs when they are opened. Malware that gets onto the host can run.",
            remediation: "Turn it on: `Set-MpPreference -DisableRealtimeMonitoring $false`. If the evidence names a policy, change it there, as a change on the host does not last. If another antivirus protects the host, set Defender to passive mode or uninstall it, so that it is clear which one is in charge.",
            evidence: d.realtime_off.say("DisableRealtimeMonitoring"),
        });
    }
    match d.signatures_unix {
        Some(at) if p.now_unix - at > 7 * DAY => found.push(SecurityFinding {
            id: "windows.defender.signatures_old",
            severity: "medium",
            title: "The definitions of Microsoft Defender are old",
            description: "Defender gets new definitions several times a day. With old ones it does not recognise recent malware.",
            remediation: "Run `Update-MpSignature` and look at its error if it fails. Check that the host reaches Microsoft or the server its updates come from.",
            evidence: format!("last updated {} days ago", (p.now_unix - at) / DAY),
        }),
        None if found.is_empty() => return NotKnown("the age of the definitions is not known".into()),
        _ => {}
    }
    Found(found)
}

fn firewall(p: &Probe) -> Judged {
    let Some(f) = p.firewall.as_ref().filter(|f| f.profiles.len() == 3) else {
        return not_read();
    };
    let profiles = || ["domain", "private", "public"].iter().zip(&f.profiles);
    let says = |name: &str, setting: &Setting, key: &str| format!("{name}: {}", setting.say(key));
    let (mut off, mut open, mut unknown) = (vec![], vec![], None);
    if !f.running {
        off.push("the service mpssvc is not running".to_string());
    }
    for (name, profile) in profiles() {
        match profile.enable_firewall.get() {
            Some(0) => off.push(says(name, &profile.enable_firewall, "EnableFirewall")),
            None => unknown = Some(name),
            // Without a value it blocks.
            _ if profile.default_inbound_action.get() == Some(0) => {
                open.push(says(
                    name,
                    &profile.default_inbound_action,
                    "DefaultInboundAction",
                ));
            }
            _ => {}
        }
    }
    let mut found = vec![];
    if !off.is_empty() {
        found.push(SecurityFinding {
            id: "windows.firewall.off",
            severity: "medium",
            title: "The Windows firewall is off",
            description: "On networks of that profile, every port a program opens can be reached, unless something in front of the host blocks it.",
            remediation: "Do not lock yourself out: first see that rules allow remote desktop or whatever you manage the host with, from your network (`Get-NetFirewallRule -Enabled True -Direction Inbound`), and have a console at hand. Then turn it on: `Set-NetFirewallProfile -Profile Domain,Private,Public -Enabled True`. If the evidence names a policy, change it there, as a change on the host does not last.",
            evidence: off.join("\n"),
        });
    }
    if !open.is_empty() {
        found.push(SecurityFinding {
            id: "windows.firewall.inbound_allowed",
            severity: "medium",
            title: "The Windows firewall lets everything in",
            description: "The firewall is on, but on networks of that profile it allows incoming connections that no rule is about. It then protects no more than one that is off.",
            remediation: "Do not lock yourself out: first see that rules allow remote desktop or whatever you manage the host with, from your network, and have a console at hand. Then set `Set-NetFirewallProfile -Profile Domain,Private,Public -DefaultInboundAction Block`. If the evidence names a policy, change it there, as a change on the host does not last.",
            evidence: open.join("\n"),
        });
    }
    match unknown {
        Some(name) if found.is_empty() => {
            NotKnown(format!("the state of the profile {name} is not known"))
        }
        _ => Found(found),
    }
}

fn rdp(p: &Probe) -> Judged {
    let Some(r) = &p.rdp else { return not_read() };
    match (r.denied.get(), r.nla.get()) {
        (Some(0), Some(0)) => Found(vec![SecurityFinding {
            id: "windows.rdp.no_nla",
            severity: "medium",
            title: "Remote desktop opens a session before the login",
            description: "Without network level authentication, whoever reaches the port gets a login screen and the code behind it. Flaws such as BlueKeep could be used there without a password.",
            remediation: "Keep your session open, set \"Allow connections only from computers running Remote Desktop with Network Level Authentication\" (`UserAuthentication` = 1), and test a second login before you close it. Accounts whose password has expired cannot log in this way: have a console at hand. If the evidence names a policy, change it there.",
            evidence: format!("{}\n{}", r.denied.say("fDenyTSConnections"), r.nla.say("UserAuthentication")),
        }]),
        (Some(0), None) => not_read(),
        (None, _) => not_read(),
        _ => Found(vec![]),
    }
}

fn smb1(p: &Probe) -> Judged {
    let Some(s) = &p.smb1 else { return not_read() };
    if s.start.is_none() || s.start == DISABLED || !s.driver || s.value == Some(0) {
        return Found(vec![]);
    }
    let value = s
        .value
        .map_or("not set, which means on".into(), |v| v.to_string());
    Found(vec![SecurityFinding {
        id: "windows.smb1.server_on",
        severity: "medium",
        title: "The host shares files over SMBv1",
        description: "The first version of the protocol has no protection against someone in between, and worms such as WannaCry spread through it. Microsoft has not installed it by default since 2017.",
        remediation: "Find out whether an old device still needs it: turn on `Set-SmbServerConfiguration -AuditSmb1Access $true` and look at the log Microsoft-Windows-SMBServer/Audit for some days. Then turn it off with `Set-SmbServerConfiguration -EnableSMB1Protocol $false`, which needs no restart.",
        evidence: format!("srv.sys is installed, SMB1 = {value}"),
    }])
}

/// Groups that hold nearly everybody, by SID, as their names differ by language.
fn everybody(sid: &str) -> Option<&'static str> {
    let of_a_domain = |rid: &str| sid.starts_with("S-1-5-21-") && sid.ends_with(rid);
    Some(match sid {
        "S-1-1-0" => "Everyone",
        "S-1-5-2" => "Network",
        "S-1-5-4" => "Interactive",
        "S-1-5-7" => "Anonymous Logon",
        "S-1-5-11" => "Authenticated Users",
        "S-1-5-32-546" => "Guests",
        _ if of_a_domain("-513") => "Domain Users",
        _ if of_a_domain("-514") => "Domain Guests",
        _ if of_a_domain("-515") => "Domain Computers",
        _ => return None,
    })
}

fn administrators(p: &Probe) -> Judged {
    if p.domain_controller() {
        return NotApplicable;
    }
    // The built-in administrator cannot be removed, so nobody means not read.
    let Some(members) = p.administrators.as_ref().filter(|m| !m.is_empty()) else {
        return not_read();
    };
    let broad: Vec<String> = members
        .iter()
        .filter_map(|sid| Some(format!("{} ({sid})", everybody(sid)?)))
        .collect();
    if broad.is_empty() {
        return Found(vec![]);
    }
    Found(vec![SecurityFinding {
        id: "windows.administrators.everybody",
        severity: "high",
        title: "Nearly everybody is an administrator",
        description: "A group that holds nearly all accounts is a member of Administrators. Whoever has any account, or takes one over, controls the host.",
        remediation: "Add the accounts or the group that really administer the host, and test a login with one of them. Then remove the group from Administrators: `Remove-LocalGroupMember -SID S-1-5-32-544 -Member <SID from the evidence>`. If it comes back, a policy of the domain adds it.",
        evidence: broad.join("\n"),
    }])
}

fn guest(p: &Probe) -> Judged {
    if p.domain_controller() {
        return NotApplicable;
    }
    match p.guest_on {
        None => not_read(),
        Some(false) => Found(vec![]),
        Some(true) => Found(vec![SecurityFinding {
            id: "windows.guest.enabled",
            severity: "medium",
            title: "The guest account is on",
            description: "It has no password by default, so people without an account may get to shares or a session, and nobody can tell who they were.",
            remediation: "Give those who need access an account of their own. Then turn it off: `Get-LocalUser | Where-Object SID -like '*-501' | Disable-LocalUser`.",
            evidence: "the account with the SID that ends in -501 is enabled".into(),
        }]),
    }
}

fn autologon(p: &Probe) -> Judged {
    let Some(a) = &p.autologon else {
        return not_read();
    };
    let on = a.on.trim() == "1";
    let state = format!("AutoAdminLogon = {}", if on { "1" } else { "off" });
    if a.password {
        return Found(vec![SecurityFinding {
            id: "windows.autologon.password",
            severity: "high",
            title: "The registry has a password in clear text",
            description: "It is there to log an account on automatically. Every user of the host can read it, and so can whoever gets a backup or the disk.",
            remediation: "Remove the value `DefaultPassword` below `HKLM\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon` and change the password of the account, as it may be known. If the host has to log on by itself, set that up with Autologon of Sysinternals, which stores the password encrypted, and use an account with few rights.",
            evidence: format!("DefaultPassword is set (its value was not collected), {state}"),
        }]);
    }
    if on {
        return Found(vec![SecurityFinding {
            id: "windows.autologon.on",
            severity: "low",
            title: "Windows logs an account on by itself",
            description: "Whoever gets to the screen, or restarts the host, has the session of that account without a password.",
            remediation: "If nothing needs it, set `AutoAdminLogon` below `HKLM\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion\\Winlogon` to 0, and run programs that must always run as a service. For a kiosk, use an account with few rights.",
            evidence: state,
        }]);
    }
    Found(vec![])
}

fn uac(p: &Probe) -> Judged {
    let Some(u) = &p.uac else { return not_read() };
    match (u.enabled, u.prompt) {
        (None, _) => not_read(),
        (Some(0), _) => Found(vec![SecurityFinding {
            id: "windows.uac.off",
            severity: "medium",
            title: "User Account Control is off",
            description: "Every program that an administrator starts, also a browser or an attachment, has all rights at once.",
            remediation: "Set `EnableLUA` below `HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Policies\\System` to 1, or the policy \"Run all administrators in Admin Approval Mode\", and restart. Try it on one host first: old programs may count on it being off.",
            evidence: "EnableLUA = 0".into(),
        }]),
        (_, Some(0)) => Found(vec![SecurityFinding {
            id: "windows.uac.no_prompt",
            severity: "low",
            title: "Programs become administrator without a question",
            description: "User Account Control is on, but programs of an administrator get all rights without anybody seeing it.",
            remediation: "Set the policy \"Behavior of the elevation prompt for administrators\" to ask for consent (`ConsentPromptBehaviorAdmin` = 5, the default).",
            evidence: "ConsentPromptBehaviorAdmin = 0".into(),
        }]),
        _ => Found(vec![]),
    }
}

/// The cases of SMBIOS that people carry around: portable, laptop, notebook,
/// sub-notebook, tablet, convertible, detachable.
const PORTABLE: &[i64] = &[8, 9, 10, 14, 30, 31, 32];

fn bitlocker(p: &Probe) -> Judged {
    let Some(b) = &p.bitlocker else {
        return not_read();
    };
    let portable = b.enclosure.is_some_and(|e| PORTABLE.contains(&e));
    // Of the property System.Volume.BitLockerProtection of the shell.
    match b.protection {
        // On, and being encrypted.
        Some(1 | 3) => Found(vec![]),
        Some(5) => Found(vec![SecurityFinding {
            id: "windows.bitlocker.suspended",
            severity: "low",
            title: "BitLocker protection is suspended",
            description: "The drive is encrypted, but its key lies on it in clear text, so whoever has the drive can read it. Firmware updates suspend the protection, usually until the next restart.",
            remediation: "If no update is under way, turn it on again: `Resume-BitLocker -MountPoint C:`. See first that the recovery key is stored outside the host.",
            evidence: "BitLocker protection of the system drive: suspended".into(),
        }]),
        Some(0 | 2 | 4) if portable => Found(vec![SecurityFinding {
            id: "windows.bitlocker.off",
            severity: "medium",
            title: "The system drive of a portable device is not encrypted",
            description: "Whoever finds or steals the device can read everything on it, including stored logins.",
            remediation: "Turn BitLocker on, and store the recovery key outside the device first (in the domain, in Entra ID or in a password store): without it the data is lost when the hardware changes.",
            evidence: format!("BitLocker protection of the system drive: off, case of type {}", b.enclosure.unwrap_or_default()),
        }]),
        _ if b.enclosure.is_none() => {
            NotKnown("the kind of case is not known, so neither is whether this is a portable device".into())
        }
        _ if portable => NotKnown("the protection of the system drive is not known".into()),
        _ => NotApplicable,
    }
}
