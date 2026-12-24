// sys-security v3 — real implementation. Walks /proc + /etc + /sys
// + the standard binary directories directly via host_fs_*; the
// agent-side host_security_scan + host_list_security_checks are no
// longer in the path.
//
// The checks:
//
//   - kernel.version      parse /proc/sys/kernel/osrelease, compare
//                         against the 5.10 LTS floor.
//   - ssh.config          parse /etc/ssh/sshd_config for risky
//                         settings (PermitRootLogin yes,
//                         PasswordAuthentication yes,
//                         PermitEmptyPasswords yes, X11Forwarding yes).
//   - sysctl.posture      read a curated set of /proc/sys keys (10
//                         keys covering kptr_restrict, dmesg_restrict,
//                         unprivileged_bpf, rp_filter, accept/send
//                         redirects, tcp_syncookies, fs.protected_*,
//                         fs.suid_dumpable) and flag any that diverge
//                         from the recommended hardened value.
//   - fs.path_writable    stat each PATH directory + the standard
//                         fallback set; flag world-writable + non-
//                         sticky directories (the LPE classic).
//   - fs.suid_outliers    listdir each binary directory, flag SUID/
//                         SGID files outside a tight allowlist of
//                         well-known distro helpers. Capped at 20 000
//                         visited entries.
//   - kernel.mitigations  read every file under
//                         /sys/devices/system/cpu/vulnerabilities/,
//                         flag any whose body does not start with
//                         "Mitigation:" / "Not affected".
//   - integrity.*         see integrity.rs.
//
// Capabilities: fs.read of /proc, /etc, /sys, /usr, /usr/local, /bin,
// /sbin, /snap/bin, /opt.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

mod integrity;

use extism_pdk::*;
use serde::{Deserialize, Serialize};
use shell::remedy;

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_read(path: String) -> Json<Envelope>;
    fn host_fs_listdir_page(req: String) -> Json<Envelope>;
    fn host_fs_stat(path: String) -> Json<Envelope>;
    fn host_fs_readlink(path: String) -> Json<Envelope>;
}

// ---- host logging ----
//
// host_log is the agent's plugin log (shown per plugin in the UI). It
// takes (level: i32, msg offset: i64), which #[host_fn] cannot
// express (it passes every argument as a memory offset), so it is
// declared as a raw import.
#[cfg(target_arch = "wasm32")]
#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_log(level: i32, msg: u64) -> i32;
}

#[cfg(target_arch = "wasm32")]
const LOG_LEVEL_WARN: i32 = 2;

// log_host_error records why a host call failed instead of silently
// returning no data. A missing file is normal (the plugin probes
// optional paths, and processes exit mid-walk), so ENOENT is not
// logged. Each distinct message is logged once per plugin instance,
// up to 256 messages, so walking /proc cannot flood the log.
#[cfg(target_arch = "wasm32")]
fn log_host_error(call: &str, path: &str, error: &str) {
    use std::cell::RefCell;
    use std::collections::HashSet;
    thread_local! {
        static LOGGED: RefCell<HashSet<String>> = RefCell::new(HashSet::new());
    }
    if error.contains("no such file or directory") {
        return;
    }
    let msg = format!("{} {}: {}", call, path, error);
    let first = LOGGED.with(|logged| {
        let mut logged = logged.borrow_mut();
        logged.len() < 256 && logged.insert(msg.clone())
    });
    if !first {
        return;
    }
    if let Ok(mem) = Memory::from_bytes(msg.as_bytes()) {
        unsafe {
            host_log(LOG_LEVEL_WARN, mem.offset());
        }
        mem.free();
    }
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

#[derive(Deserialize)]
struct DirEntryJSON {
    name: String,
    #[serde(default)]
    is_dir: bool,
    // The host folds POSIX SUID/SGID/sticky bits into the low 12 of
    // mode (see internal/agent/plugin/host_fs.go:posixMode), so a
    // value of 0o4755 means "rwxr-xr-x + setuid".
    #[serde(default)]
    mode: u32,
}

// ---- response shapes (mirrors v2pb encodings) -------------------

#[derive(Serialize)]
struct SecurityFinding {
    id: String,
    #[serde(rename = "checkId")]
    check_id: String,
    category: String,
    severity: String,
    title: String,
    description: String,
    evidence: String,
    remediation: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    references: Vec<String>,
}

#[derive(Serialize)]
struct CheckResult {
    id: String,
    category: String,
    status: String, // "ok" | "skipped" | "error"
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "elapsedMs", skip_serializing_if = "is_zero_u64")]
    elapsed_ms: u64,
    #[serde(rename = "findingCount", skip_serializing_if = "is_zero_u32")]
    finding_count: u32,
}

#[derive(Serialize)]
struct ScanResponse {
    findings: Vec<SecurityFinding>,
    checks: Vec<CheckResult>,
    #[serde(rename = "startedAtUnix", skip_serializing_if = "is_zero_i64")]
    started_at_unix: i64,
    #[serde(rename = "elapsedMs", skip_serializing_if = "is_zero_u64")]
    elapsed_ms: u64,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Serialize)]
struct AvailableCheck {
    id: String,
    category: String,
    applicable: bool,
    title: String,
    description: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    references: Vec<String>,
}

#[derive(Serialize)]
struct ListResponse {
    checks: Vec<AvailableCheck>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Deserialize)]
struct ScanRequest {
    // protojson encodes proto field check_ids as camelCase
    // checkIds. Accept both — operators may hand-craft requests in
    // snake_case directly via the REST API.
    #[serde(default, alias = "check_ids")]
    #[serde(rename = "checkIds")]
    check_ids: Vec<String>,
    #[serde(default)]
    categories: Vec<String>,
}

fn is_zero_u32(x: &u32) -> bool { *x == 0 }
fn is_zero_u64(x: &u64) -> bool { *x == 0 }
fn is_zero_i64(x: &i64) -> bool { *x == 0 }

// ---- registered checks ------------------------------------------

#[cfg(target_arch = "wasm32")]
struct Check {
    id: &'static str,
    category: &'static str,
    title: &'static str,
    description: &'static str,
    run: fn() -> (Vec<SecurityFinding>, bool),
}

#[cfg(target_arch = "wasm32")]
const CHECKS: &[Check] = &[
    Check {
        id: "kernel.version",
        category: "kernel",
        title: "Kernel version is recent",
        description: "Hosts on a kernel older than 5.10 are missing several years of CVE fixes; kernel.org has ended support for every older line. This check parses /proc/sys/kernel/osrelease.",
        run: check_kernel_version,
    },
    Check {
        id: "kernel.mitigations",
        category: "kernel",
        title: "CPU vulnerability mitigations active",
        description: "Reads each file under /sys/devices/system/cpu/vulnerabilities/ and flags any whose first token is not 'Mitigation:' or 'Not affected'. Catches Spectre/Meltdown/MDS/L1TF/etc. running with mitigations disabled (often via mitigations=off boot flag).",
        run: check_kernel_mitigations,
    },
    Check {
        id: "ssh.config",
        category: "ssh",
        title: "SSH server config posture",
        description: "Reads /etc/ssh/sshd_config and flags risky settings: PermitRootLogin yes, PasswordAuthentication yes, PermitEmptyPasswords yes, X11Forwarding yes.",
        run: check_ssh_config,
    },
    Check {
        id: "sysctl.posture",
        category: "sysctl",
        title: "Sysctl hardening posture",
        description: "Reads a curated set of /proc/sys keys (kptr_restrict, dmesg_restrict, unprivileged_bpf_disabled, rp_filter, accept_redirects, send_redirects, tcp_syncookies, fs.protected_hardlinks/symlinks, fs.suid_dumpable). One finding per misaligned key.",
        run: check_sysctl_posture,
    },
    Check {
        id: "fs.path_writable",
        category: "filesystem",
        title: "World-writable directories on PATH",
        description: "Stats each PATH directory (plus the standard fallback set /usr/local/sbin, /usr/local/bin, /usr/sbin, /usr/bin, /sbin, /bin, /snap/bin) and flags any that are world-writable AND non-sticky — the textbook setup for an unprivileged user to swap out a binary that root will later invoke.",
        run: check_fs_path_writable,
    },
    Check {
        id: "fs.suid_outliers",
        category: "filesystem",
        title: "Unexpected setuid/setgid binaries",
        description: "Lists /usr/bin, /usr/sbin, /usr/local/bin, /usr/local/sbin, /bin, /sbin, /opt and flags setuid/setgid binaries not on the allowlist of well-known distro helpers. Capped at 20,000 visited entries.",
        run: check_fs_suid_outliers,
    },
    Check {
        id: "integrity.hidden_process",
        category: "integrity",
        title: "The process list is complete",
        description: "Compares the processes of the control groups in /sys/fs/cgroup with the list of /proc that ps and top read. One that is left out of the list although it runs is reported. A kernel that hides a process in both places is not noticed.",
        run: || integrity::run(integrity::hidden_process),
    },
    Check {
        id: "integrity.hidden_module",
        category: "integrity",
        title: "The list of kernel modules is complete",
        description: "Compares /proc/modules, which lsmod reads, with /sys/module. A module that is loaded according to only one of them is reported. One that hides from both is not noticed.",
        run: || integrity::run(integrity::hidden_module),
    },
    Check {
        id: "integrity.mount_over_process",
        category: "integrity",
        title: "No mount covers a process",
        description: "Reads the mounts of the host and reports one on /proc/<pid> or below it: programs then see what is mounted there instead of the process.",
        run: || integrity::run(integrity::mount_over_process),
    },
];

// ---- entry points -----------------------------------------------

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_security_checks(_: ()) -> FnResult<String> {
    let checks: Vec<AvailableCheck> = CHECKS
        .iter()
        .map(|c| AvailableCheck {
            id: c.id.to_string(),
            category: c.category.to_string(),
            applicable: true,
            title: c.title.to_string(),
            description: c.description.to_string(),
            references: Vec::new(),
        })
        .collect();
    Ok(serde_json::to_string(&ListResponse {
        checks,
        error: String::new(),
    })?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn security_scan(req: Json<ScanRequest>) -> FnResult<String> {
    let want = &req.0.check_ids;
    let want_cats = &req.0.categories;
    let mut findings = Vec::new();
    let mut results = Vec::new();
    for c in CHECKS {
        if !want.is_empty() && !want.iter().any(|w| w == c.id) {
            continue;
        }
        if !want_cats.is_empty() && !want_cats.iter().any(|w| w == c.category) {
            continue;
        }
        let (mut fs, applicable) = (c.run)();
        let status = if applicable { "ok" } else { "skipped" };
        let count = fs.len() as u32;
        results.push(CheckResult {
            id: c.id.to_string(),
            category: c.category.to_string(),
            status: status.to_string(),
            error: String::new(),
            elapsed_ms: 0,
            finding_count: count,
        });
        findings.append(&mut fs);
    }
    Ok(serde_json::to_string(&ScanResponse {
        findings,
        checks: results,
        started_at_unix: 0,
        elapsed_ms: 0,
        error: String::new(),
    })?)
}

// ============================================================
// kernel.version
// ============================================================

#[cfg(target_arch = "wasm32")]
fn check_kernel_version() -> (Vec<SecurityFinding>, bool) {
    let raw = match read_string("/proc/sys/kernel/osrelease") {
        Some(s) => s.trim().to_string(),
        None => return (Vec::new(), false), // not on linux
    };
    (kernel_findings(&raw), true)
}

fn kernel_findings(osrelease: &str) -> Vec<SecurityFinding> {
    let (major, minor) = parse_kernel_major_minor(osrelease);
    let outdated = (major, minor) < (5, 10);
    if !outdated {
        return Vec::new();
    }
    vec![SecurityFinding {
        id: "kernel.version.outdated".to_string(),
        check_id: "kernel.version".to_string(),
        category: "kernel".to_string(),
        severity: "medium".to_string(),
        title: format!("Kernel {} is older than 5.10", osrelease),
        description: "Linux 5.10 is from December 2020, and kernel.org has ended support for every older line. A distribution may still send updates for its own older kernel: look at its support, not only at the number.".to_string(),
        evidence: format!("/proc/sys/kernel/osrelease = {}", osrelease),
        remediation: "If the distribution still sends updates for this kernel, install them and leave it at that. If not, back up the host, upgrade to a release that ships a 5.10+ kernel, and reboot.".to_string(),
        references: Vec::new(),
    }]
}

fn parse_kernel_major_minor(s: &str) -> (u32, u32) {
    let mut parts = s.split('.');
    let major: u32 = parts.next().and_then(|v| v.parse().ok()).unwrap_or(0);
    let minor: u32 = parts.next().and_then(|v| v.parse().ok()).unwrap_or(0);
    (major, minor)
}

// ============================================================
// kernel.mitigations
// ============================================================

#[cfg(target_arch = "wasm32")]
fn check_kernel_mitigations() -> (Vec<SecurityFinding>, bool) {
    const ROOT: &str = "/sys/devices/system/cpu/vulnerabilities";
    let mut names = Vec::new();
    let listed = for_each_dir_entry(ROOT, MAX_DIR_ENTRIES, |e| {
        if !e.is_dir {
            names.push(e.name);
        }
        true
    });
    if !listed {
        return (Vec::new(), false); // /sys not exposed (containers)
    }
    // The listing comes in filesystem order; report in name order.
    names.sort_unstable();
    let mut out = Vec::new();
    for name in names {
        if let Some(body) = read_string(&format!("{}/{}", ROOT, name)) {
            out.extend(mitigation_findings(&name, &body));
        }
    }
    (out, true)
}

// mitigation_findings is the pure decision layer. The kernel writes
// one of these shapes per vulnerability file:
//   "Not affected"
//   "Mitigation: <details>"
//   "Vulnerable[: <details>]"
//   "Vulnerable; <details>"
// The first two are fine; anything else is a finding.
fn mitigation_findings(name: &str, body: &str) -> Vec<SecurityFinding> {
    let trimmed = body.trim();
    if trimmed.is_empty() {
        return Vec::new();
    }
    if trimmed.starts_with("Not affected") || trimmed.starts_with("Mitigation:") {
        return Vec::new();
    }
    vec![SecurityFinding {
        id: format!("kernel.mitigations.{}", name),
        check_id: "kernel.mitigations".to_string(),
        category: "kernel".to_string(),
        severity: "high".to_string(),
        title: format!("CPU vulnerability '{}' not mitigated", name),
        description: "The kernel reports this CPU vulnerability as exploitable on this host. Common cause: the operator passed `mitigations=off` on the kernel command line, or the microcode update needed for the mitigation isn't installed.".to_string(),
        evidence: format!("/sys/devices/system/cpu/vulnerabilities/{} = {}", name, trimmed),
        remediation: "Remove `mitigations=off` (and any per-vuln overrides like `nospectre_v2`) from the kernel cmdline; install the latest microcode package; reboot.".to_string(),
        references: vec!["https://www.kernel.org/doc/html/latest/admin-guide/hw-vuln/index.html".to_string()],
    }]
}

// ============================================================
// ssh.config
// ============================================================

#[cfg(target_arch = "wasm32")]
fn check_ssh_config() -> (Vec<SecurityFinding>, bool) {
    let raw = match read_string("/etc/ssh/sshd_config") {
        Some(s) => s,
        None => return (Vec::new(), false), // sshd not installed / unreadable
    };
    (sshd_config_findings(&raw), true)
}

fn sshd_config_findings(raw: &str) -> Vec<SecurityFinding> {
    let mut findings = Vec::new();
    for line in raw.lines() {
        let line = line.split('#').next().unwrap_or("").trim();
        if line.is_empty() {
            continue;
        }
        let mut parts = line.split_whitespace();
        let key = parts.next().unwrap_or("");
        let val = parts.next().unwrap_or("");
        match (key, val) {
            ("PermitRootLogin", "yes") => findings.push(SecurityFinding {
                id: "ssh.permit_root_login".to_string(),
                check_id: "ssh.config".to_string(),
                category: "ssh".to_string(),
                severity: "high".to_string(),
                title: "SSH server allows root login".to_string(),
                description: "PermitRootLogin yes lets anyone with the root password (or root SSH key) authenticate as root directly. Best practice: log in as a non-root user + use sudo.".to_string(),
                evidence: "/etc/ssh/sshd_config: PermitRootLogin yes".to_string(),
                remediation: "Set PermitRootLogin to \"no\" (or \"prohibit-password\") in /etc/ssh/sshd_config and restart sshd. First make sure that another user can log in and use sudo, or that root has a key for \"prohibit-password\". Keep your session open until a new login works.".to_string(),
                references: Vec::new(),
            }),
            ("PasswordAuthentication", "yes") => findings.push(SecurityFinding {
                id: "ssh.password_authentication".to_string(),
                check_id: "ssh.config".to_string(),
                category: "ssh".to_string(),
                severity: "medium".to_string(),
                title: "SSH server allows password authentication".to_string(),
                description: "Password auth is brute-forceable. Public-key authentication has no such failure mode and is the recommended posture for production hosts.".to_string(),
                evidence: "/etc/ssh/sshd_config: PasswordAuthentication yes".to_string(),
                remediation: "Give every user an SSH key and try it, set PasswordAuthentication to \"no\" in /etc/ssh/sshd_config, and restart sshd. Keep your session open until a new login works.".to_string(),
                references: Vec::new(),
            }),
            ("PermitEmptyPasswords", "yes") => findings.push(SecurityFinding {
                id: "ssh.permit_empty_passwords".to_string(),
                check_id: "ssh.config".to_string(),
                category: "ssh".to_string(),
                severity: "critical".to_string(),
                title: "SSH server allows empty passwords".to_string(),
                description: "PermitEmptyPasswords yes lets accounts with no password set log in via SSH with no auth at all.".to_string(),
                evidence: "/etc/ssh/sshd_config: PermitEmptyPasswords yes".to_string(),
                remediation: "Give the accounts without a password a key or a password, or they can no longer log in. Then set PermitEmptyPasswords to \"no\" in /etc/ssh/sshd_config and restart sshd.".to_string(),
                references: Vec::new(),
            }),
            ("X11Forwarding", "yes") => findings.push(SecurityFinding {
                id: "ssh.x11_forwarding".to_string(),
                check_id: "ssh.config".to_string(),
                category: "ssh".to_string(),
                severity: "low".to_string(),
                title: "SSH X11 forwarding enabled".to_string(),
                description: "X11Forwarding yes lets programs on this host reach the X display of the user who connects. Whoever controls this host can then attack that display, and may read keystrokes and the screen there if the user's client trusts it (ForwardX11Trusted).".to_string(),
                evidence: "/etc/ssh/sshd_config: X11Forwarding yes".to_string(),
                remediation: "Set X11Forwarding to \"no\" in /etc/ssh/sshd_config unless your operators rely on remote X11 apps.".to_string(),
                references: Vec::new(),
            }),
            _ => {}
        }
    }
    findings
}

// ============================================================
// sysctl.posture
// ============================================================

struct SysctlExpectation {
    key: &'static str,
    want: &'static [&'static str],
    severity: &'static str,
    title: &'static str,
    desc: &'static str,
    fix: &'static str,
}

const SYSCTL_EXPECTATIONS: &[SysctlExpectation] = &[
    SysctlExpectation {
        key: "kernel.kptr_restrict",
        want: &["2"],
        severity: "medium",
        title: "Kernel pointers not hidden from everyone",
        desc: "With kernel.kptr_restrict=0 the kernel does not hide its addresses in /proc, it only hashes them. With 1 it hides them from unprivileged processes, but not from those with CAP_SYSLOG; with 2 from everyone. Known addresses weaken KASLR.",
        fix: "Set kernel.kptr_restrict=2 in /etc/sysctl.d/99-hardening.conf and run sysctl --system.",
    },
    SysctlExpectation {
        key: "kernel.dmesg_restrict",
        want: &["1"],
        severity: "low",
        title: "dmesg readable by unprivileged users",
        desc: "kernel.dmesg_restrict=0 lets any local user read kernel ring buffer contents (often leaks pointers, KASLR offsets, and driver state).",
        fix: "Set kernel.dmesg_restrict=1 in /etc/sysctl.d/99-hardening.conf.",
    },
    SysctlExpectation {
        key: "kernel.unprivileged_bpf_disabled",
        // Both turn it off. 1 cannot be undone until a reboot, 2 can.
        want: &["1", "2"],
        severity: "high",
        title: "Unprivileged eBPF enabled",
        desc: "kernel.unprivileged_bpf_disabled=0 leaves a recurring CVE-class privilege escalation surface (CVE-2021-3490, CVE-2022-23222, …).",
        fix: "Set kernel.unprivileged_bpf_disabled=2 unless you specifically need it for an eBPF userspace tool that runs unprivileged. An admin can change 2 again; 1 stays until a reboot.",
    },
    SysctlExpectation {
        key: "net.ipv4.conf.all.rp_filter",
        // 1 = strict, 2 = loose; both enforce reverse-path filtering.
        want: &["1", "2"],
        severity: "medium",
        title: "Reverse path filtering disabled",
        desc: "net.ipv4.conf.all.rp_filter=0 allows spoofed source addresses to reach local services on multi-homed hosts.",
        fix: "Set net.ipv4.conf.all.rp_filter=1 (strict mode), or 2 if the host has several networks, a VPN or asymmetric routes: there, 1 can cut off connections, yours included.",
    },
    SysctlExpectation {
        key: "net.ipv4.conf.all.accept_redirects",
        want: &["0"],
        severity: "medium",
        title: "ICMP redirects accepted",
        desc: "Accepting ICMP redirects lets a local attacker rewrite the host's routing table.",
        fix: "Set net.ipv4.conf.all.accept_redirects=0 and net.ipv6.conf.all.accept_redirects=0.",
    },
    SysctlExpectation {
        key: "net.ipv4.conf.all.send_redirects",
        want: &["0"],
        severity: "low",
        title: "Sending ICMP redirects",
        desc: "Hosts that aren't routers shouldn't emit ICMP redirects; doing so leaks topology information.",
        fix: "Set net.ipv4.conf.all.send_redirects=0.",
    },
    SysctlExpectation {
        key: "net.ipv4.tcp_syncookies",
        want: &["1", "2"],
        severity: "low",
        title: "TCP SYN cookies disabled",
        desc: "SYN cookies are the primary defense against SYN-flood denial of service.",
        fix: "Set net.ipv4.tcp_syncookies=1.",
    },
    SysctlExpectation {
        key: "fs.protected_hardlinks",
        want: &["1"],
        severity: "medium",
        title: "Hardlink protection disabled",
        desc: "fs.protected_hardlinks=0 enables a class of /tmp race-condition privilege escalations.",
        fix: "Set fs.protected_hardlinks=1.",
    },
    SysctlExpectation {
        key: "fs.protected_symlinks",
        want: &["1"],
        severity: "medium",
        title: "Symlink protection disabled",
        desc: "fs.protected_symlinks=0 enables symlink-attack TOCTOU bugs in setuid programs and /tmp consumers.",
        fix: "Set fs.protected_symlinks=1.",
    },
    SysctlExpectation {
        key: "fs.suid_dumpable",
        want: &["0"],
        severity: "medium",
        title: "Setuid binaries write core dumps",
        desc: "fs.suid_dumpable!=0 lets crashed setuid programs leave core files containing privileged memory state.",
        fix: "Set fs.suid_dumpable=0.",
    },
];

#[cfg(target_arch = "wasm32")]
fn check_sysctl_posture() -> (Vec<SecurityFinding>, bool) {
    // Cheap applicability probe: if /proc/sys is not exposed (e.g.
    // restricted container), skip the whole check.
    if read_string("/proc/sys/kernel/osrelease").is_none() {
        return (Vec::new(), false);
    }
    let mut findings = Vec::new();
    for e in SYSCTL_EXPECTATIONS {
        let path = sysctl_path(e.key);
        let got = match read_string(&path) {
            Some(v) => normalize_sysctl(&v),
            None => continue, // missing keys are common on minimal containers
        };
        findings.extend(sysctl_finding(e, &got));
    }
    (findings, true)
}

fn sysctl_path(key: &str) -> String {
    format!("/proc/sys/{}", key.replace('.', "/"))
}

// normalize_sysctl collapses whitespace-separated tokens to a single
// space-joined string so equality comparisons are meaningful for
// multi-value sysctls (e.g. kernel.printk).
fn normalize_sysctl(raw: &str) -> String {
    raw.split_whitespace().collect::<Vec<_>>().join(" ")
}

fn sysctl_finding(e: &SysctlExpectation, got: &str) -> Vec<SecurityFinding> {
    if e.want.iter().any(|w| *w == got) {
        return Vec::new();
    }
    vec![SecurityFinding {
        id: format!("sysctl.{}", e.key),
        check_id: "sysctl.posture".to_string(),
        category: "sysctl".to_string(),
        severity: e.severity.to_string(),
        title: e.title.to_string(),
        description: e.desc.to_string(),
        evidence: format!("{} = {} (expected {})", e.key, got, e.want.join(" or ")),
        remediation: e.fix.to_string(),
        references: Vec::new(),
    }]
}

// ============================================================
// fs.path_writable
// ============================================================

#[cfg(target_arch = "wasm32")]
fn check_fs_path_writable() -> (Vec<SecurityFinding>, bool) {
    // Read /proc/1/environ to discover the live PATH (host's PID 1).
    // Falls back to the static fallback set if /proc/1 isn't readable.
    let mut paths: Vec<String> = parse_path_env(&read_string("/proc/1/environ").unwrap_or_default());
    paths.extend(PATH_FALLBACK.iter().map(|p| p.to_string()));

    let mut findings = Vec::new();
    for d in &distinct_dirs(paths, read_link) {
        let entry = match stat_entry(d) {
            Some(e) => e,
            None => continue,
        };
        if !entry.is_dir {
            continue;
        }
        if entry.mode & 0o002 == 0 {
            continue;
        }
        // World-writable + sticky (1777) is the /tmp pattern and is
        // intentional; flag only the non-sticky case.
        if entry.mode & 0o1000 != 0 {
            continue;
        }
        findings.push(path_writable_finding(d, entry.mode));
    }
    (findings, true)
}

fn path_writable_finding(dir: &str, mode: u32) -> SecurityFinding {
    SecurityFinding {
        id: "fs.path_writable".to_string(),
        check_id: "fs.path_writable".to_string(),
        category: "filesystem".to_string(),
        severity: "critical".to_string(),
        title: "World-writable directory on PATH".to_string(),
        description: "Any local user can replace binaries in this directory. The next time root (or any other account) invokes a command that resolves here, it executes attacker-controlled code.".to_string(),
        evidence: format!("{} mode={:04o}", dir, mode),
        remediation: remedy("chmod o-w {path}; investigate how the directory got created with this mode (often a packaging bug or a misconfigured deploy script).", dir),
        references: Vec::new(),
    }
}

// PATH_FALLBACK is the static directory list a hardened distro layout
// is expected to use. Mirrors candidatePathDirs() in the legacy Go
// implementation.
const PATH_FALLBACK: &[&str] = &[
    "/usr/local/sbin",
    "/usr/local/bin",
    "/usr/sbin",
    "/usr/bin",
    "/sbin",
    "/bin",
    "/snap/bin",
];

// parse_path_env extracts PATH= from a NUL-separated /proc/<pid>/environ
// blob.
fn parse_path_env(environ: &str) -> Vec<String> {
    for entry in environ.split('\0') {
        if let Some(rest) = entry.strip_prefix("PATH=") {
            let mut seen: Vec<String> = Vec::new();
            for p in rest.split(':') {
                if p.is_empty() {
                    continue;
                }
                if !seen.iter().any(|x| x == p) {
                    seen.push(p.to_string());
                }
            }
            return seen;
        }
    }
    Vec::new()
}

// stat_entry stats one path (host_fs_stat: name, is_dir, mode). The
// agent resolves symlinks before its allowlist check, so the mode is
// the target's. None when the path is absent, not allowed or
// unreadable.
#[cfg(target_arch = "wasm32")]
fn stat_entry(path: &str) -> Option<DirEntryJSON> {
    let env: Envelope = unsafe { host_fs_stat(path.to_string()).ok()?.0 };
    if !env.ok {
        log_host_error("fs_stat", path, &env.error);
        return None;
    }
    serde_json::from_value(env.data).ok()
}

// read_link returns the target of a symlink, None for anything else.
#[cfg(target_arch = "wasm32")]
fn read_link(path: &str) -> Option<String> {
    let env: Envelope = unsafe { host_fs_readlink(path.to_string()).ok()?.0 };
    Some(env.data.get("target")?.as_str()?.to_string())
}

// distinct_dirs follows the symlinks among dirs and returns each directory
// once: /sbin is /usr/sbin on most distributions, and /usr/sbin is
// /usr/bin on some.
fn distinct_dirs(
    dirs: impl IntoIterator<Item = String>,
    read_link: impl Fn(&str) -> Option<String>,
) -> Vec<String> {
    let mut out: Vec<String> = Vec::new();
    for mut dir in dirs {
        // The limit ends a loop of links.
        for _ in 0..8 {
            let Some(target) = read_link(&dir) else { break };
            dir = link_target(&dir, &target);
        }
        if !out.contains(&dir) {
            out.push(dir);
        }
    }
    out
}

// link_target is the absolute path that a symlink at path points to.
fn link_target(path: &str, target: &str) -> String {
    let parent = path.rsplit_once('/').map_or("", |(parent, _)| parent);
    let full = if target.starts_with('/') { target.to_string() } else { format!("{parent}/{target}") };
    let mut parts: Vec<&str> = Vec::new();
    for part in full.split('/') {
        match part {
            "" | "." => {}
            ".." => {
                parts.pop();
            }
            _ => parts.push(part),
        }
    }
    format!("/{}", parts.join("/"))
}

// ============================================================
// fs.suid_outliers
// ============================================================

const SUID_SCAN_ROOTS: &[&str] = &[
    "/usr/bin",
    "/usr/sbin",
    "/usr/local/bin",
    "/usr/local/sbin",
    "/bin",
    "/sbin",
    "/opt",
];

const SUID_SCAN_CAP: usize = 20_000;

// SUID_ALLOWLIST is the set of binary base names that legitimately
// ship as setuid/setgid on common Linux distros. Anything else
// surfaces for operator review.
const SUID_ALLOWLIST: &[&str] = &[
    "chage", "chfn", "chsh", "crontab", "expiry",
    "fusermount", "fusermount3", "gpasswd", "mount",
    "newgidmap", "newgrp", "newuidmap", "passwd",
    "pkexec", "ping", "ping6", "pmount", "pumount",
    "sg", "ssh-agent", "ssh-keysign", "su", "sudo",
    "sudoedit", "sudo_logsrvd", "umount",
    "polkit-agent-helper-1", "dbus-daemon-launch-helper",
    "unix_chkpwd", "Xorg.wrap",
    "pam_timestamp_check", "utempter", "write", "wall",
    "doas",
];

// SUID_PACKAGED is more programs that distributions install with such a
// bit, and the modes they give them (seen on Debian, Ubuntu, Rocky Linux,
// Fedora, openSUSE, Arch and Alpine). With another mode they are
// reported. The package databases cannot say it: that of dpkg has no
// modes.
const SUID_PACKAGED: &[(&str, &[u32])] = &[
    ("at", &[0o4755, 0o6755]),
    ("dotlockfile", &[0o2755]),
    ("ksu", &[0o4755]),
    ("ksu.mit", &[0o4755]),
    ("pam_extrausers_chkpwd", &[0o2755]),
    ("postdrop", &[0o2555, 0o2755]),
    ("postlog", &[0o2755]),
    ("postqueue", &[0o2555, 0o2755]),
    ("screen", &[0o2755]),
    ("unix2_chkpwd", &[0o4755]),
    ("userhelper", &[0o4711]),
];

// is_packaged: packages of a distribution install nothing in /usr/local
// and /opt.
fn is_packaged(path: &str, name: &str, mode: u32) -> bool {
    !path.starts_with("/usr/local/")
        && !path.starts_with("/opt/")
        && SUID_PACKAGED
            .iter()
            .any(|(n, modes)| *n == name && modes.contains(&(mode & 0o7777)))
}

#[cfg(target_arch = "wasm32")]
fn check_fs_suid_outliers() -> (Vec<SecurityFinding>, bool) {
    let mut findings = Vec::new();
    let mut visited: usize = 0;

    'outer: for root in &distinct_dirs(SUID_SCAN_ROOTS.iter().map(|r| r.to_string()), read_link) {
        let mut stack: Vec<String> = vec![root.clone()];
        while let Some(dir) = stack.pop() {
            if visited >= SUID_SCAN_CAP {
                break 'outer;
            }
            // The listing itself stops at the scan cap, so a huge
            // directory is never read past what the scan can use.
            for_each_dir_entry(&dir, SUID_SCAN_CAP - visited, |e| {
                visited += 1;
                if visited >= SUID_SCAN_CAP {
                    return false;
                }
                let path = format!("{}/{}", dir, e.name);
                if e.is_dir {
                    // /opt commonly nests one level deep; cap at 4
                    // levels under each scan root to keep runtime
                    // bounded on pathological filesystems.
                    if depth_below(root, &path) < 4 {
                        stack.push(path);
                    }
                    return true;
                }
                if let Some(f) = suid_outlier_finding(&path, &e.name, e.mode) {
                    findings.push(f);
                }
                true
            });
        }
    }
    // Listings come in filesystem order; report in path order.
    sort_by_evidence(&mut findings);
    (findings, true)
}

// sort_by_evidence orders findings by their evidence, which starts
// with the path, so output does not depend on directory order.
fn sort_by_evidence(findings: &mut [SecurityFinding]) {
    findings.sort_by(|a, b| a.evidence.cmp(&b.evidence));
}

fn depth_below(root: &str, path: &str) -> usize {
    let rel = path.strip_prefix(root).unwrap_or(path);
    rel.matches('/').count()
}

fn suid_outlier_finding(path: &str, name: &str, mode: u32) -> Option<SecurityFinding> {
    // Mode comes from the host's posixMode helper: SUID=0o4000,
    // SGID=0o2000.
    let setuid = mode & 0o4000 != 0;
    let setgid = mode & 0o2000 != 0;
    if !setuid && !setgid {
        return None;
    }
    if SUID_ALLOWLIST.iter().any(|allowed| *allowed == name) || is_packaged(path, name, mode) {
        return None;
    }
    let bit = if setuid { "setuid" } else { "setgid" };
    Some(SecurityFinding {
        id: "fs.suid_outlier".to_string(),
        check_id: "fs.suid_outliers".to_string(),
        category: "filesystem".to_string(),
        severity: "medium".to_string(),
        title: format!("Unexpected {} binary", bit),
        description: "This binary carries a privileged-execution bit but is not on the agent's allowlist of well-known distro setuid programs. Attacker-installed or vendor-bundled setuid binaries are a common privilege-escalation vector and worth a human review.".to_string(),
        evidence: format!("{} mode={:04o}", path, mode),
        remediation: "Confirm the binary is expected (often it's a SUID helper from a third-party package). If not needed, remove the bit with `chmod u-s` / `chmod g-s` or uninstall the package.".to_string(),
        references: Vec::new(),
    })
}

// ============================================================
// host helpers (wasm-only — pure code can be tested on the host)
// ============================================================

#[cfg(target_arch = "wasm32")]
fn read_string(path: &str) -> Option<String> {
    let env: Envelope = unsafe { host_fs_read(path.to_string()).ok()?.0 };
    if !env.ok {
        log_host_error("fs_read", path, &env.error);
        return None;
    }
    env.data.as_str().map(|s| s.to_string())
}

// ---------- paginated directory listing ----------
//
// host_fs_listdir_page returns one page of a directory,
// {"entries": [...], "next_cursor": "...", "order": "..."}, with
// next_cursor empty on the last page. Walking a directory a page at a
// time keeps this plugin's memory bounded by the page size rather than
// by how many entries happen to be on disk.
//
// Walks ask for filesystem order (ORDER_FS): the agent keeps the
// directory open for the rest of this plugin call and pages straight
// from readdir, so a full walk reads each entry once instead of
// re-reading the directory for every page. An agent without it ignores
// the field and pages in name order; the cursor is opaque either way,
// so the same loop works against both.

const LISTDIR_PAGE_SIZE: usize = 1000;

// MAX_DIR_ENTRIES caps how many entries one directory walk visits
// outside the SUID scan, which has its own SUID_SCAN_CAP. Past it the
// listing is truncated rather than failing.
const MAX_DIR_ENTRIES: usize = 10_000;

// ORDER_FS is the "order" value asking for filesystem order; pages
// served that way carry it back.
const ORDER_FS: &str = "fs";

#[derive(Serialize)]
struct ListdirPageRequest<'a> {
    path: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    cursor: &'a str,
    limit: usize,
    #[serde(skip_serializing_if = "str::is_empty")]
    order: &'a str,
    // close releases the filesystem-order listing `cursor` names.
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    close: bool,
}

#[derive(Deserialize)]
struct ListdirPage<T> {
    // A named default fn, unlike a bare `default`, does not make serde
    // require T: Default.
    #[serde(default = "Vec::new")]
    entries: Vec<T>,
    #[serde(default)]
    next_cursor: String,
    // "fs" on filesystem-order pages; empty from agents that only page
    // in name order.
    #[serde(default)]
    order: String,
}

// walk_dir_pages runs the paging loop. `fetch(cursor, limit)` returns
// one page; `visit` sees each entry in the page's order and returns
// false to stop. At most `max_entries` entries are visited, and the
// last page asks only for what is left, so the returned cursor resumes
// right after the last visited entry ("" once the directory is
// exhausted or `visit` stopped the walk). A failed fetch returns its
// error; entries from earlier pages have already been visited by then.
//
// When a walk stops before the end of a filesystem-order listing,
// `fetch(cursor, 0)` releases the agent's open directory (a real page
// is never asked for with limit 0). The cursor returned then only
// means "there was more": a filesystem-order cursor dies with the
// plugin call anyway.
fn walk_dir_pages<T>(
    max_entries: usize,
    mut fetch: impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    mut visit: impl FnMut(T) -> bool,
) -> Result<String, String> {
    let mut cursor = String::new();
    let mut streaming = false;
    let mut seen = 0usize;
    loop {
        let limit = LISTDIR_PAGE_SIZE.min(max_entries.saturating_sub(seen));
        if limit == 0 {
            release_listing(&mut fetch, &cursor, streaming);
            return Ok(cursor);
        }
        let page = fetch(&cursor, limit)?;
        streaming = page.order == ORDER_FS;
        for e in page.entries.into_iter().take(limit) {
            seen += 1;
            if !visit(e) {
                release_listing(&mut fetch, &page.next_cursor, streaming);
                return Ok(String::new());
            }
        }
        // An empty or unchanged cursor ends the walk; the second guards
        // against looping forever on a cursor that does not advance.
        if page.next_cursor.is_empty() || page.next_cursor == cursor {
            return Ok(String::new());
        }
        cursor = page.next_cursor;
    }
}

// release_listing frees the agent-side handle of a filesystem-order
// listing that was not read to the end, so walks that stop early never
// pile up open directories. Best effort: the agent also closes it when
// the plugin call ends.
fn release_listing<T>(
    fetch: &mut impl FnMut(&str, usize) -> Result<ListdirPage<T>, String>,
    cursor: &str,
    streaming: bool,
) {
    if streaming && !cursor.is_empty() {
        let _ = fetch(cursor, 0);
    }
}

#[cfg(target_arch = "wasm32")]
fn fetch_listdir_page(
    path: &str,
    cursor: &str,
    limit: usize,
) -> Result<ListdirPage<DirEntryJSON>, String> {
    let req = serde_json::to_string(&ListdirPageRequest {
        path,
        cursor,
        limit,
        order: ORDER_FS,
        close: limit == 0,
    })
    .map_err(|e| e.to_string())?;
    let env: Envelope = unsafe { host_fs_listdir_page(req) }
        .map_err(|e| e.to_string())?
        .0;
    if !env.ok {
        return Err(env.error);
    }
    serde_json::from_value(env.data).map_err(|e| format!("decode: {e}"))
}

// for_each_dir_entry visits up to max_entries entries of path, a page
// at a time, stopping early when visit returns false. Returns false
// (after logging) when listing failed.
#[cfg(target_arch = "wasm32")]
fn for_each_dir_entry(
    path: &str,
    max_entries: usize,
    visit: impl FnMut(DirEntryJSON) -> bool,
) -> bool {
    match walk_dir_pages(max_entries, |c, l| fetch_listdir_page(path, c, l), visit) {
        Ok(_) => true,
        Err(e) => {
            log_host_error("fs_listdir_page", path, &e);
            false
        }
    }
}

// ============================================================
// Pure-function unit tests (host build, not wasm)
// ============================================================
#[cfg(test)]
mod tests {
    use super::*;

    // ---- parse_kernel_major_minor ----------------------------

    #[test]
    fn parse_kernel_typical_distro_release() {
        assert_eq!(parse_kernel_major_minor("5.15.0-1024-generic"), (5, 15));
        assert_eq!(parse_kernel_major_minor("6.1.0-13-amd64"), (6, 1));
        assert_eq!(parse_kernel_major_minor("4.19.0-25-cloud-amd64"), (4, 19));
    }

    #[test]
    fn parse_kernel_bare_semver() {
        assert_eq!(parse_kernel_major_minor("5.10.0"), (5, 10));
    }

    #[test]
    fn parse_kernel_garbage_returns_zero() {
        assert_eq!(parse_kernel_major_minor("not-a-version"), (0, 0));
        assert_eq!(parse_kernel_major_minor(""), (0, 0));
    }

    // ---- kernel_findings -------------------------------------

    #[test]
    fn kernel_findings_modern_no_finding() {
        assert!(kernel_findings("5.10.0").is_empty());
        assert!(kernel_findings("5.15.0-1024-generic").is_empty());
        assert!(kernel_findings("6.1.0").is_empty());
    }

    #[test]
    fn kernel_findings_outdated_emits_one() {
        let findings = kernel_findings("4.19.0-25-cloud-amd64");
        assert_eq!(findings.len(), 1);
        let f = &findings[0];
        assert_eq!(f.id, "kernel.version.outdated");
        assert_eq!(f.check_id, "kernel.version");
        assert_eq!(f.severity, "medium");
        assert!(f.evidence.contains("4.19.0"));
    }

    #[test]
    fn kernel_findings_unparsable_treated_as_outdated() {
        // (0, 0) < (5, 10) — false positive beats silently passing.
        assert_eq!(kernel_findings("garbage").len(), 1);
    }

    // ---- mitigation_findings ---------------------------------

    #[test]
    fn mitigation_findings_not_affected_clean() {
        assert!(mitigation_findings("meltdown", "Not affected\n").is_empty());
    }

    #[test]
    fn mitigation_findings_mitigation_clean() {
        assert!(mitigation_findings("spectre_v2", "Mitigation: Retpolines, IBPB\n").is_empty());
    }

    #[test]
    fn mitigation_findings_vulnerable_flagged() {
        let f = mitigation_findings("spectre_v1", "Vulnerable: __user pointer sanitization");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].id, "kernel.mitigations.spectre_v1");
        assert_eq!(f[0].severity, "high");
        assert!(f[0].evidence.contains("Vulnerable"));
    }

    #[test]
    fn mitigation_findings_empty_body_skipped() {
        assert!(mitigation_findings("meltdown", "").is_empty());
        assert!(mitigation_findings("meltdown", "   \n").is_empty());
    }

    // ---- sshd_config_findings --------------------------------

    #[test]
    fn sshd_findings_clean_config_no_findings() {
        let raw = "\
# default config
PermitRootLogin no
PasswordAuthentication no
PubkeyAuthentication yes
";
        assert!(sshd_config_findings(raw).is_empty());
    }

    #[test]
    fn sshd_findings_permit_root_yes_high_severity() {
        let f = sshd_config_findings("PermitRootLogin yes\n");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].id, "ssh.permit_root_login");
        assert_eq!(f[0].severity, "high");
    }

    #[test]
    fn sshd_findings_password_auth_yes_medium_severity() {
        let f = sshd_config_findings("PasswordAuthentication yes\n");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].severity, "medium");
    }

    #[test]
    fn sshd_findings_permit_empty_passwords_critical() {
        let f = sshd_config_findings("PermitEmptyPasswords yes\n");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].id, "ssh.permit_empty_passwords");
        assert_eq!(f[0].severity, "critical");
    }

    #[test]
    fn sshd_findings_x11_forwarding_low() {
        let f = sshd_config_findings("X11Forwarding yes\n");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].id, "ssh.x11_forwarding");
        assert_eq!(f[0].severity, "low");
    }

    #[test]
    fn sshd_findings_all_four_directives() {
        let raw = "\
PermitRootLogin yes
PasswordAuthentication yes
PermitEmptyPasswords yes
X11Forwarding yes
";
        assert_eq!(sshd_config_findings(raw).len(), 4);
    }

    #[test]
    fn sshd_findings_skips_comments_and_blanks() {
        let raw = "\
# this would be risky if uncommented:
#PermitRootLogin yes
PermitRootLogin no  # but this is fine
";
        assert!(sshd_config_findings(raw).is_empty());
    }

    // ---- sysctl_finding --------------------------------------

    #[test]
    fn sysctl_finding_match_clean() {
        let e = &SYSCTL_EXPECTATIONS[0]; // kernel.kptr_restrict want=2
        assert!(sysctl_finding(e, "2").is_empty());
    }

    #[test]
    fn sysctl_finding_mismatch_emits_one() {
        let e = &SYSCTL_EXPECTATIONS[0];
        let f = sysctl_finding(e, "0");
        assert_eq!(f.len(), 1);
        assert_eq!(f[0].id, "sysctl.kernel.kptr_restrict");
        assert_eq!(f[0].check_id, "sysctl.posture");
        assert!(f[0].evidence.contains("0"));
        assert!(f[0].evidence.contains("expected 2"));
    }

    #[test]
    fn sysctl_finding_alternate_acceptable_value() {
        // unprivileged_bpf_disabled: both 1 and 2 are accepted.
        let e = SYSCTL_EXPECTATIONS
            .iter()
            .find(|x| x.key == "kernel.unprivileged_bpf_disabled")
            .unwrap();
        assert!(sysctl_finding(e, "1").is_empty());
        assert!(sysctl_finding(e, "2").is_empty());
        assert_eq!(sysctl_finding(e, "0").len(), 1);
    }

    #[test]
    fn sysctl_path_format() {
        assert_eq!(sysctl_path("kernel.kptr_restrict"), "/proc/sys/kernel/kptr_restrict");
        assert_eq!(sysctl_path("net.ipv4.conf.all.rp_filter"), "/proc/sys/net/ipv4/conf/all/rp_filter");
    }

    #[test]
    fn normalize_sysctl_collapses_whitespace() {
        assert_eq!(normalize_sysctl("4   4\t1   7"), "4 4 1 7");
        assert_eq!(normalize_sysctl("\t2\n"), "2");
    }

    // ---- parse_path_env --------------------------------------

    #[test]
    fn parse_path_env_typical_environ() {
        let environ = "USER=root\0HOME=/root\0PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin\0LANG=C\0";
        assert_eq!(
            parse_path_env(environ),
            vec!["/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin"]
        );
    }

    #[test]
    fn parse_path_env_no_path_returns_empty() {
        assert!(parse_path_env("USER=root\0HOME=/root\0").is_empty());
    }

    #[test]
    fn parse_path_env_dedupes() {
        let environ = "PATH=/bin:/usr/bin:/bin\0";
        assert_eq!(parse_path_env(environ), vec!["/bin", "/usr/bin"]);
    }

    #[test]
    fn parse_path_env_empty_segments_skipped() {
        let environ = "PATH=/bin::/usr/bin\0";
        assert_eq!(parse_path_env(environ), vec!["/bin", "/usr/bin"]);
    }

    // ---- path_writable_finding -------------------------------

    #[test]
    fn path_writable_finding_renders_octal_mode() {
        let f = path_writable_finding("/opt/custom-bin", 0o757);
        assert_eq!(f.severity, "critical");
        assert!(f.evidence.contains("/opt/custom-bin"));
        assert!(f.evidence.contains("0757"));
        assert!(f.remediation.starts_with("chmod o-w /opt/custom-bin; "));
        let f = path_writable_finding("/opt/a;id", 0o757);
        assert!(f.remediation.starts_with("chmod o-w '/opt/a;id'; "));
    }

    // ---- suid_outlier_finding --------------------------------

    #[test]
    fn distinct_dirs_follows_links() {
        let scan = |links: &[(&str, &str)]| {
            distinct_dirs(SUID_SCAN_ROOTS.iter().map(|r| r.to_string()), |p| {
                links.iter().find(|(from, _)| *from == p).map(|(_, to)| to.to_string())
            })
        };
        assert_eq!(scan(&[]), SUID_SCAN_ROOTS);
        let merged = ["/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin", "/opt"];
        assert_eq!(scan(&[("/bin", "usr/bin"), ("/sbin", "/usr/sbin/")]), merged);
        // Fedora: /sbin -> usr/sbin -> bin.
        assert_eq!(
            scan(&[("/bin", "usr/bin"), ("/sbin", "usr/sbin"), ("/usr/sbin", "bin"), ("/usr/local/sbin", "../local/./bin")]),
            ["/usr/bin", "/usr/local/bin", "/opt"]
        );
        // A loop of links ends.
        assert_eq!(scan(&[("/opt", "/opt")]).last().unwrap(), "/opt");
    }

    #[test]
    fn suid_findings_sorted_by_path() {
        let mut f: Vec<SecurityFinding> = ["/usr/bin/zz", "/opt/a/x", "/usr/bin/aa"]
            .iter()
            .filter_map(|p| suid_outlier_finding(p, "x", 0o4755))
            .collect();
        sort_by_evidence(&mut f);
        let paths: Vec<&str> = f.iter().map(|x| x.evidence.split(' ').next().unwrap()).collect();
        assert_eq!(paths, vec!["/opt/a/x", "/usr/bin/aa", "/usr/bin/zz"]);
    }

    #[test]
    fn suid_outlier_no_special_bits_skipped() {
        assert!(suid_outlier_finding("/usr/bin/ls", "ls", 0o755).is_none());
    }

    #[test]
    fn suid_outlier_allowlisted_skipped() {
        assert!(suid_outlier_finding("/usr/bin/sudo", "sudo", 0o4755).is_none());
        assert!(suid_outlier_finding("/usr/bin/passwd", "passwd", 0o4755).is_none());
    }

    #[test]
    fn suid_packaged_only_with_its_mode_and_place() {
        let found = |path: &str, mode| suid_outlier_finding(path, path.rsplit('/').next().unwrap(), mode).is_some();
        assert!(!found("/usr/bin/at", 0o6755));
        assert!(!found("/usr/sbin/postdrop", 0o2555));
        assert!(found("/usr/sbin/postdrop", 0o4755), "setuid instead of setgid");
        assert!(found("/usr/bin/at", 0o4777), "everyone can write it");
        assert!(found("/usr/local/bin/at", 0o4755));
        assert!(found("/opt/x/at", 0o4755));
    }

    #[test]
    fn suid_outlier_setuid_outsider_flagged() {
        let f = suid_outlier_finding("/opt/vendor/helper", "helper", 0o4755).unwrap();
        assert_eq!(f.id, "fs.suid_outlier");
        assert_eq!(f.severity, "medium");
        assert!(f.title.contains("setuid"));
        assert!(f.evidence.contains("/opt/vendor/helper"));
        assert!(f.evidence.contains("4755"));
    }

    #[test]
    fn suid_outlier_setgid_outsider_flagged() {
        let f = suid_outlier_finding("/opt/vendor/helper", "helper", 0o2755).unwrap();
        assert!(f.title.contains("setgid"));
    }

    #[test]
    fn depth_below_counts_segments() {
        assert_eq!(depth_below("/opt", "/opt"), 0);
        assert_eq!(depth_below("/opt", "/opt/foo"), 1);
        assert_eq!(depth_below("/opt", "/opt/a/b/c"), 3);
    }
}

#[cfg(test)]
mod listdir_page_tests {
    use super::*;

    // fake_dir serves pages over a sorted name list, using the last
    // name of a page as its cursor, like the host does.
    fn fake_dir(
        names: &[&str],
        calls: &mut Vec<usize>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push(limit);
        let rest: Vec<String> = names
            .iter()
            .filter(|n| cursor.is_empty() || **n > cursor)
            .map(|n| n.to_string())
            .collect();
        let more = rest.len() > limit;
        let entries: Vec<String> = rest.into_iter().take(limit).collect();
        let next_cursor = if more {
            entries.last().cloned().unwrap_or_default()
        } else {
            String::new()
        };
        Ok(ListdirPage {
            entries,
            next_cursor,
            order: String::new(),
        })
    }

    fn names(n: usize) -> Vec<String> {
        (0..n).map(|i| format!("n{i:05}")).collect()
    }

    // fake_stream serves `names` in filesystem order (here: reversed,
    // so not name order) with index cursors, like an agent with
    // listdir_stream. Every call is recorded as (cursor, limit); limit
    // 0 is a release.
    fn fake_stream(
        names: &[String],
        calls: &mut Vec<(String, usize)>,
        cursor: &str,
        limit: usize,
    ) -> Result<ListdirPage<String>, String> {
        calls.push((cursor.to_string(), limit));
        if limit == 0 {
            return Ok(ListdirPage { entries: Vec::new(), next_cursor: String::new(), order: ORDER_FS.to_string() });
        }
        let start: usize = if cursor.is_empty() { 0 } else { cursor.trim_start_matches("h:").parse().unwrap() };
        let rev: Vec<String> = names.iter().rev().cloned().collect();
        let end = (start + limit).min(rev.len());
        let next_cursor = if end < rev.len() { format!("h:{end}") } else { String::new() };
        Ok(ListdirPage { entries: rev[start..end].to_vec(), next_cursor, order: ORDER_FS.to_string() })
    }

    #[test]
    fn fs_order_walk_sees_every_entry_once() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
        assert!(calls.iter().all(|(_, l)| *l > 0), "no release after a full walk");
        got.sort();
        assert_eq!(got, all);
    }

    #[test]
    fn fs_order_early_stop_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            usize::MAX,
            |c, l| fake_stream(&all, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(calls.last().unwrap(), &(format!("h:{LISTDIR_PAGE_SIZE}"), 0));
    }

    #[test]
    fn fs_order_max_entries_releases_listing() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let mut calls = Vec::new();
        let cursor = walk_dir_pages(LISTDIR_PAGE_SIZE, |c, l| fake_stream(&all, &mut calls, c, l), |_| true).unwrap();
        assert!(!cursor.is_empty(), "a cut listing still reports more");
        assert_eq!(calls, vec![(String::new(), LISTDIR_PAGE_SIZE), (cursor, 0)]);
    }

    #[test]
    fn name_order_never_sends_release() {
        let all = names(LISTDIR_PAGE_SIZE * 2);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        walk_dir_pages(
            LISTDIR_PAGE_SIZE + 1,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 5
            },
        )
        .unwrap();
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE]);
    }

    #[test]
    fn walks_every_page_in_order() {
        let all = names(LISTDIR_PAGE_SIZE * 2 + 5);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got, all);
        assert_eq!(cursor, "");
        assert_eq!(calls.len(), 3);
    }

    #[test]
    fn stops_at_max_entries_with_resumable_cursor() {
        let all = names(LISTDIR_PAGE_SIZE + 50);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let max = LISTDIR_PAGE_SIZE + 10;
        let mut calls = Vec::new();
        let mut got = Vec::new();
        let cursor = walk_dir_pages(
            max,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |e| {
                got.push(e);
                true
            },
        )
        .unwrap();
        assert_eq!(got.len(), max);
        assert_eq!(calls, vec![LISTDIR_PAGE_SIZE, 10]);
        assert_eq!(cursor, all[max - 1]);
    }

    #[test]
    fn visit_can_stop_early() {
        let all = names(LISTDIR_PAGE_SIZE * 3);
        let refs: Vec<&str> = all.iter().map(|s| s.as_str()).collect();
        let mut calls = Vec::new();
        let mut seen = 0;
        let cursor = walk_dir_pages(
            usize::MAX,
            |c, l| fake_dir(&refs, &mut calls, c, l),
            |_| {
                seen += 1;
                seen < 3
            },
        )
        .unwrap();
        assert_eq!(seen, 3);
        assert_eq!(calls.len(), 1);
        assert_eq!(cursor, "");
    }

    #[test]
    fn fetch_error_is_returned() {
        let mut visited = 0;
        let mut first = true;
        let err = walk_dir_pages(
            usize::MAX,
            |_, l| {
                if first {
                    first = false;
                    Ok(ListdirPage {
                        entries: (0..l).map(|i| i.to_string()).collect(),
                        next_cursor: "c".to_string(),
                        order: String::new(),
                    })
                } else {
                    Err("readdir: boom".to_string())
                }
            },
            |_| {
                visited += 1;
                true
            },
        )
        .unwrap_err();
        assert_eq!(err, "readdir: boom");
        assert_eq!(visited, LISTDIR_PAGE_SIZE);
    }

    #[test]
    fn stuck_cursor_ends_walk() {
        let mut calls = 0;
        walk_dir_pages(
            usize::MAX,
            |_, _| {
                calls += 1;
                Ok(ListdirPage::<String> {
                    entries: Vec::new(),
                    next_cursor: "same".to_string(),
                    order: String::new(),
                })
            },
            |_| true,
        )
        .unwrap();
        assert_eq!(calls, 2);
    }

    #[test]
    fn page_json_shape() {
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "",
            limit: 7,
            order: "",
            close: false,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","limit":7}"#);
        let req = serde_json::to_string(&ListdirPageRequest {
            path: "/etc",
            cursor: "c",
            limit: 0,
            order: ORDER_FS,
            close: true,
        })
        .unwrap();
        assert_eq!(req, r#"{"path":"/etc","cursor":"c","limit":0,"order":"fs","close":true}"#);
        let page: ListdirPage<String> =
            serde_json::from_str(r#"{"entries":["a"],"next_cursor":"x"}"#).unwrap();
        assert_eq!(page.entries, vec!["a".to_string()]);
        assert_eq!(page.next_cursor, "x");
    }
}
