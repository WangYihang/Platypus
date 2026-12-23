// sys-pkg-linux — multi-backend package manager queries.
//
// Backend detection: probe via `/bin/sh -c "command -v <bin>"`,
// pick the first found in priority order. apt is preferred over
// dnf where both exist (no system has both natively, but a dnf
// userspace + apt symlink is conceivable on weird derivatives).
//
// The commands for updates, and what they may and may not do, are in
// pending.rs.
//
// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

mod changed;
mod checksums;
mod pending;

use pending::{Command, Runner};
use serde::{Deserialize, Serialize};

// 8 MiB holds about 100 000 lines of packages. The agent keeps the end of a
// longer output, and the parsers skip a line that is not whole.
const MAX_OUTPUT: usize = 8 * 1024 * 1024;

// ---------- request / response wire shapes ----------

#[derive(Deserialize, Default)]
struct ListInstalledRequest {
    /// Substring filter against package name. Empty = all.
    #[serde(default)]
    query: String,
    /// Cap on returned entries. 0 = use plugin default (5000).
    #[serde(default)]
    max_results: u32,
}

#[derive(Serialize, Default)]
pub struct Package {
    pub name: String,
    pub version: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub arch: String,
}

#[derive(Serialize, Default)]
pub struct Update {
    pub name: String,
    #[serde(rename = "currentVersion", skip_serializing_if = "String::is_empty")]
    pub current_version: String,
    #[serde(rename = "availableVersion")]
    pub available_version: String,
}

#[derive(Serialize, Default)]
struct ListInstalledResponse {
    packages: Vec<Package>,
    backend: String,
    #[serde(skip_serializing_if = "is_zero_u32")]
    truncated_at: u32,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

#[derive(Serialize, Default)]
struct ListUpgradableResponse {
    updates: Vec<Update>,
    backend: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
}

fn is_zero_u32(n: &u32) -> bool {
    *n == 0
}

const DEFAULT_MAX_RESULTS: u32 = 5_000;

// ---------- backend descriptor ----------

#[derive(Debug, PartialEq, Clone, Copy)]
pub enum Backend {
    Apt,
    Dnf,
    Yum,
    Zypper,
    Pacman,
    Apk,
}

impl Backend {
    pub fn name(&self) -> &'static str {
        match self {
            Backend::Apt => "apt",
            Backend::Dnf => "dnf",
            Backend::Yum => "yum",
            Backend::Zypper => "zypper",
            Backend::Pacman => "pacman",
            Backend::Apk => "apk",
        }
    }

    /// Probe binary the detector greps for via `command -v`.
    pub fn probe_bin(&self) -> &'static str {
        match self {
            Backend::Apt => "dpkg-query",
            Backend::Dnf => "dnf",
            Backend::Yum => "yum",
            Backend::Zypper => "zypper",
            Backend::Pacman => "pacman",
            Backend::Apk => "apk",
        }
    }
}

const BACKEND_PRIORITY: &[Backend] = &[
    Backend::Apt,
    Backend::Dnf,
    Backend::Yum,
    Backend::Zypper,
    Backend::Pacman,
    Backend::Apk,
];

// ---------- entry points ----------

#[cfg(target_arch = "wasm32")]
mod entry_points {
    use super::*;
    use collector::host::ExecOutput;
    use collector::wasm::exec;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn list_installed(req: Json<ListInstalledRequest>) -> FnResult<String> {
        Ok(serde_json::to_string(&installed(&Host, req.0))?)
    }

    #[plugin_fn]
    pub fn list_upgradable(_: String) -> FnResult<String> {
        Ok(serde_json::to_string(&upgradable(&Host))?)
    }

    #[plugin_fn]
    pub fn pending_updates(_: String) -> FnResult<String> {
        let found = detect_backend(&Host).map(|b| pending::pending(&Host, b));
        Ok(serde_json::to_string(&found.unwrap_or_else(|| {
            pending::Pending {
                unknown: NO_MANAGER.to_string(),
                ..Default::default()
            }
        }))?)
    }

    #[plugin_fn]
    pub fn changed_files(_: String) -> FnResult<String> {
        let found = detect_backend(&Host).map(|b| changed::changed(&Host, b));
        Ok(serde_json::to_string(&found.unwrap_or_else(|| {
            changed::Changed {
                unknown: NO_MANAGER.to_string(),
                ..Default::default()
            }
        }))?)
    }

    #[plugin_fn]
    pub fn config_checksums(req: Json<checksums::ChecksumsRequest>) -> FnResult<String> {
        let found = detect_backend(&Host).map(|b| checksums::checksums(&Host, b, &req.0.paths));
        Ok(serde_json::to_string(&found.unwrap_or_else(|| {
            checksums::Checksums {
                unknown: NO_MANAGER.to_string(),
                ..Default::default()
            }
        }))?)
    }

    struct Host;

    impl Runner for Host {
        fn run(&self, c: &Command) -> Result<ExecOutput, String> {
            let args: Vec<String> = c.args.iter().map(|a| a.to_string()).collect();
            exec(c.path, &args, c.env, c.timeout_ms, MAX_OUTPUT).map_err(|e| e.message())
        }
        fn shell(&self, script: &str) -> Option<String> {
            let args = ["-c".to_string(), script.to_string()];
            let out = exec("/bin/sh", &args, pending::ENV, 3_000, 4096).ok()?;
            (out.exit_code == 0).then(|| out.stdout.trim().to_string())
        }
    }
}

const NO_MANAGER: &str = "no_supported_package_manager";

fn installed(host: &dyn Runner, r: ListInstalledRequest) -> ListInstalledResponse {
    let mut out = ListInstalledResponse::default();
    let Some(backend) = detect_backend(host) else {
        out.error = NO_MANAGER.to_string();
        return out;
    };
    out.backend = backend.name().to_string();
    let got = match host.run(list_installed_command(backend)) {
        Ok(got) if got.exit_code == 0 => got,
        Ok(got) => {
            let said = got.stderr.trim();
            out.error = format!("{} exit {}: {said}", backend.name(), got.exit_code);
            return out;
        }
        Err(e) => {
            out.error = e;
            return out;
        }
    };
    out.packages = parse_list_installed(backend, &got.stdout);
    out.packages.retain(|p| p.name.contains(&r.query));
    let cap = match r.max_results {
        0 => DEFAULT_MAX_RESULTS,
        n => n,
    };
    if out.packages.len() > cap as usize {
        out.truncated_at = out.packages.len() as u32;
        out.packages.truncate(cap as usize);
    }
    out
}

/// upgradable is pending_updates in the shape of proto/v2/sys_pkg.proto.
fn upgradable(host: &dyn Runner) -> ListUpgradableResponse {
    let mut out = ListUpgradableResponse::default();
    let Some(backend) = detect_backend(host) else {
        out.error = NO_MANAGER.to_string();
        return out;
    };
    let found = pending::updates(host, backend, &mut Default::default());
    out.backend = backend.name().to_string();
    match found {
        Ok(updates) => {
            out.updates = updates
                .into_iter()
                .map(|u| Update {
                    name: u.name,
                    current_version: u.installed,
                    available_version: u.available,
                })
                .collect()
        }
        Err(why) => out.error = why,
    }
    out
}

fn detect_backend(host: &dyn Runner) -> Option<Backend> {
    let there = |b: &&Backend| {
        let found = host.shell(&format!("command -v {}", b.probe_bin()));
        found.is_some_and(|path| !path.is_empty())
    };
    BACKEND_PRIORITY.iter().find(there).copied()
}

fn list_installed_command(backend: Backend) -> &'static Command<'static> {
    match backend {
        Backend::Apt => &pending::DPKG_INSTALLED,
        // dnf would refresh its lists for it.
        Backend::Dnf | Backend::Yum | Backend::Zypper => &pending::RPM_INSTALLED,
        Backend::Pacman => &pending::PACMAN_INSTALLED,
        Backend::Apk => &pending::APK_INSTALLED,
    }
}

// ---------- per-backend pure parsers ----------

pub fn parse_list_installed(backend: Backend, stdout: &str) -> Vec<Package> {
    match backend {
        Backend::Apt | Backend::Dnf | Backend::Yum | Backend::Zypper => parse_tabs(stdout),
        Backend::Pacman => parse_pacman_installed(stdout),
        Backend::Apk => parse_apk_installed(stdout),
    }
}

/// parse_tabs reads name, version and architecture, as dpkg-query and rpm are
/// asked to print them. rpm has the keys it trusts among its packages.
fn parse_tabs(stdout: &str) -> Vec<Package> {
    let mut out = Vec::new();
    for line in stdout.lines() {
        let parts: Vec<&str> = line.split('\t').collect();
        if parts.len() < 2 || parts[0].is_empty() || parts[0] == "gpg-pubkey" {
            continue;
        }
        out.push(Package {
            name: parts[0].to_string(),
            version: parts[1].to_string(),
            arch: parts.get(2).map(|s| s.to_string()).unwrap_or_default(),
        });
    }
    out
}

// pacman -Q output: "<name> <version>" per line.
fn parse_pacman_installed(stdout: &str) -> Vec<Package> {
    let mut out = Vec::new();
    for line in stdout.lines() {
        let mut iter = line.split_whitespace();
        let name = match iter.next() {
            Some(s) => s.to_string(),
            None => continue,
        };
        let version = iter.next().map(|s| s.to_string()).unwrap_or_default();
        if name.is_empty() {
            continue;
        }
        // pacman doesn't expose arch in -Q; leave empty.
        out.push(Package {
            name,
            version,
            arch: String::new(),
        });
    }
    out
}

/// parse_apk_installed reads "zlib-1.3.2-r1 x86_64 {zlib} (Zlib) [installed]".
fn parse_apk_installed(stdout: &str) -> Vec<Package> {
    let line = |l: &str| {
        let mut cols = l.split_whitespace();
        let (name, version) = pending::split_apk(cols.next()?)?;
        Some(Package {
            name: name.to_string(),
            version: version.to_string(),
            arch: cols.next()?.to_string(),
        })
    };
    stdout.lines().filter_map(line).collect()
}

// ============================================================
// tests (host-build only — pure parsers)
// ============================================================

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_tabs_basic() {
        let stdout = "bash\t5.1-6ubuntu1\tamd64\ncoreutils\t8.32-4.1ubuntu1\tamd64\nlibc6\t2.35-0ubuntu3.1\tamd64\n";
        let got = parse_tabs(stdout);
        assert_eq!(got.len(), 3);
        assert_eq!(got[0].name, "bash");
        assert_eq!(got[0].version, "5.1-6ubuntu1");
        assert_eq!(got[0].arch, "amd64");
        assert_eq!(got[2].name, "libc6");
    }

    #[test]
    fn parse_tabs_drops_short_rows() {
        let stdout = "\nbash\nfoo\t1.0\n";
        let got = parse_tabs(stdout);
        // First two have <2 fields; third is valid.
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].name, "foo");
    }

    #[test]
    fn parse_pacman_installed_basic() {
        let stdout = "bash 5.2.026-2\ncoreutils 9.5-1\nlibc 2.40-1\n";
        let got = parse_pacman_installed(stdout);
        assert_eq!(got.len(), 3);
        assert_eq!(got[0].name, "bash");
        assert_eq!(got[1].version, "9.5-1");
    }

    #[test]
    fn installed_from_rpm_and_apk() {
        // The keys that rpm trusts are not packages.
        let stdout = "vim\t2:9.1-1\tx86_64\ngpg-pubkey\t350d275d-6279464b\t(none)\n";
        let got = parse_list_installed(Backend::Zypper, stdout);
        assert_eq!(got.len(), 1);
        assert_eq!(
            (got[0].name.as_str(), got[0].version.as_str()),
            ("vim", "2:9.1-1")
        );
        let stdout = "ca-certificates-bundle-20250911-r0 x86_64 {ca-certificates} (MPL-2.0 AND MIT) [installed]\n";
        let got = parse_list_installed(Backend::Apk, stdout);
        assert_eq!(got[0].name, "ca-certificates-bundle");
        assert_eq!(
            (got[0].version.as_str(), got[0].arch.as_str()),
            ("20250911-r0", "x86_64")
        );
    }

    #[test]
    fn backend_names_are_stable() {
        assert_eq!(Backend::Apt.name(), "apt");
        assert_eq!(Backend::Pacman.name(), "pacman");
        assert_eq!(Backend::Apt.probe_bin(), "dpkg-query");
    }
}
