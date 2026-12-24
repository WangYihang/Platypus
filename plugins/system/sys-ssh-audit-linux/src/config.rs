//! collect_ssh_config: the sshd side in one bounded page.

use crate::derive::{self, Effective, EffectiveSetting};
use crate::host::{read_file, stat_file, Host, HostError};
use crate::keys::parse_public_key;
use crate::sshd_config::{self, ConfigFile, Loader, MatchBlock, Setting, CONFIG_DIR};
use crate::text::{clean, json_len, Warning, MAX_PATH};
use serde::Serialize;
use std::collections::BTreeSet;

/// The whole response stays under this many bytes.
pub const MAX_RESPONSE: usize = 380_000;
const MAX_PUBLIC_KEY_FILE: usize = 64 * 1024;
const MAX_DIR_ENTRIES: usize = 2000;

#[derive(Serialize)]
pub struct Response {
    pub sshd: Sshd,
    pub files: Vec<ConfigFile>,
    pub match_blocks: Vec<MatchBlock>,
    pub settings: Vec<Setting>,
    pub effective: Effective,
    /// The settings for root connecting from localhost.
    pub effective_root: Effective,
    pub external_key_sources: Vec<KeySource>,
    pub host_keys: Vec<HostKey>,
    pub private_host_keys: Vec<PrivateHostKey>,
    pub warnings: Vec<Warning>,
    pub truncated: bool,
}

#[derive(Serialize)]
pub struct Sshd {
    pub path: &'static str,
    /// None when it could not be told (exec refused or timed out).
    pub installed: Option<bool>,
    pub version: Option<String>,
    pub config_present: bool,
}

/// A setting that lets keys in from outside authorized_keys files. It is
/// reported; the command is not run and the files are not read.
#[derive(Serialize, Debug, PartialEq)]
pub struct KeySource {
    pub keyword: String,
    pub value: String,
    #[serde(rename = "match")]
    pub scope: Vec<String>,
}

#[derive(Serialize, Debug)]
pub struct HostKey {
    pub path: String,
    #[serde(rename = "type")]
    pub key_type: String,
    pub bits: Option<u32>,
    pub fingerprint: String,
}

#[derive(Serialize, Debug)]
pub struct PrivateHostKey {
    pub path: String,
    pub mode: u32,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

const KEY_SOURCES: &[&str] = &[
    "authorizedkeyscommand",
    "authorizedprincipalscommand",
    "authorizedprincipalsfile",
    "trustedusercakeys",
];

pub fn collect(host: &dyn Host) -> Response {
    let version = derive::sshd_version(host);
    let global = derive::run_test(host, None);
    let root = global.is_ok().then(|| derive::run_test(host, Some("root")));
    let installed = match &global {
        Err(derive::TestFailure::NotInstalled) => Some(false),
        Err(_) if version.is_none() => None,
        _ => Some(true),
    };
    let known = global.as_ref().map(Effective::keywords).unwrap_or_default();
    let mut config = sshd_config::load(host, known);
    let resolved = derive::resolve(global, root, &mut config);
    let (host_keys, private_host_keys) = host_keys(host, &resolved.effective, &mut config);
    let no_owner = config.files.iter().any(|f| f.uid.is_none())
        || private_host_keys.iter().any(|k| k.uid.is_none());
    if no_owner {
        config.warn(
            "owner_unknown",
            "",
            0,
            "this agent does not report file owners",
        );
    }
    let response = Response {
        sshd: Sshd {
            path: derive::SSHD,
            installed,
            version,
            config_present: config.present,
        },
        external_key_sources: key_sources(&config.settings, &resolved.effective),
        files: config.files,
        match_blocks: config.blocks,
        settings: config.settings,
        effective: resolved.effective,
        effective_root: resolved.root,
        host_keys,
        private_host_keys,
        warnings: config.warnings,
        truncated: config.truncated,
    };
    fit(response, config.warnings_dropped)
}

/// key_sources takes the explicit settings, so each keeps its Match, or
/// what sshd printed when the files could not be read.
fn key_sources(settings: &[Setting], effective: &Effective) -> Vec<KeySource> {
    let used = |keyword: &str, value: &str| {
        KEY_SOURCES.contains(&keyword) && !value.eq_ignore_ascii_case("none")
    };
    let mut out: Vec<KeySource> = settings
        .iter()
        .filter(|s| !s.shadowed && used(&s.keyword, &s.value))
        .map(|s| KeySource {
            keyword: s.keyword.clone(),
            value: s.value.clone(),
            scope: s.scope.clone(),
        })
        .collect();
    for s in effective
        .settings
        .iter()
        .filter(|s| used(&s.keyword, &s.value))
    {
        if !out
            .iter()
            .any(|k| k.keyword == s.keyword && k.scope.is_empty())
        {
            out.push(KeySource {
                keyword: s.keyword.clone(),
                value: s.value.clone(),
                scope: Vec::new(),
            });
        }
    }
    out
}

/// host_keys reads the *_key.pub files in /etc/ssh and stats the private
/// keys there and those HostKey names.
fn host_keys(
    host: &dyn Host,
    effective: &Effective,
    config: &mut Loader,
) -> (Vec<HostKey>, Vec<PrivateHostKey>) {
    let mut private: BTreeSet<String> = BTreeSet::new();
    let mut public = Vec::new();
    match host.list(CONFIG_DIR, MAX_DIR_ENTRIES) {
        Ok((entries, more)) => {
            if more {
                config.truncated = true;
                config.warn(
                    "directory_too_large",
                    CONFIG_DIR,
                    0,
                    "more than 2000 entries, the rest not searched for host keys",
                );
            }
            for e in entries.iter().filter(|e| !e.stat.is_dir) {
                let path = format!("{CONFIG_DIR}/{}", e.name);
                if e.name.ends_with("_key.pub") {
                    public.push(path);
                } else if e.name.ends_with("_key") {
                    private.insert(path);
                }
            }
        }
        Err(HostError::NotFound) => {}
        Err(e) => config.warn("read_failed", CONFIG_DIR, 0, &e.message()),
    }
    let named = effective
        .settings
        .iter()
        .filter(|s| s.keyword == "hostkey" && s.value != "none");
    for path in named.map(|s| s.value.clone()) {
        if !path.starts_with('/') {
            let msg = "HostKey is not an absolute path, not checked";
            config.warn("host_key_not_checked", &path, 0, msg);
        } else if private.insert(path.clone()) && host.stat(&path).is_ok() {
            // Not named *_key, or not in /etc/ssh: its public half has
            // not been found by the listing.
            public.push(format!("{path}.pub"));
        }
    }
    let public = public
        .iter()
        .filter_map(|p| host_key(host, p, config))
        .collect();
    let private = private
        .iter()
        .filter_map(|p| private_host_key(host, p, config))
        .collect();
    (public, private)
}

fn host_key(host: &dyn Host, path: &str, config: &mut Loader) -> Option<HostKey> {
    let read =
        stat_file(host, path).and_then(|st| read_file(host, path, st.size, MAX_PUBLIC_KEY_FILE));
    let data = match read {
        Ok((data, more)) => {
            if more {
                config.truncated = true;
                config.warn("file_too_large", path, 0, "only the first 64 KiB were read");
            }
            data
        }
        Err(e) => {
            config.warn("read_failed", path, 0, &e.message());
            return None;
        }
    };
    let text = String::from_utf8_lossy(&data);
    if text.lines().filter(|l| !l.trim().is_empty()).count() > 1 {
        let msg = "more than one line, only the first key is reported";
        config.warn("invalid_host_key", path, 0, msg);
    }
    let mut words = text.split_ascii_whitespace();
    let parsed = match (words.next(), words.next()) {
        (Some(key_type), Some(b64)) => parse_public_key(key_type, b64),
        _ => Err("no key in the file"),
    };
    match parsed {
        Ok(key) => Some(HostKey {
            path: clean(path, MAX_PATH),
            key_type: key.key_type,
            bits: key.bits,
            fingerprint: key.fingerprint,
        }),
        Err(reason) => {
            config.warn("invalid_host_key", path, 0, reason);
            None
        }
    }
}

fn private_host_key(host: &dyn Host, path: &str, config: &mut Loader) -> Option<PrivateHostKey> {
    match host.stat(path) {
        Ok(st) => Some(PrivateHostKey {
            path: clean(path, MAX_PATH),
            mode: st.mode,
            uid: st.uid,
            gid: st.gid,
        }),
        // sshd -T also names default host keys that were never made;
        // only one the files ask for is missing.
        Err(HostError::NotFound) => {
            let asked = |s: &Setting| s.keyword == "hostkey" && s.value == path;
            if config.settings.iter().any(asked) {
                let msg = "a HostKey names it, but it does not exist";
                config.warn("host_key_not_checked", path, 0, msg);
            }
            None
        }
        Err(e) => {
            config.warn("host_key_not_checked", path, 0, &e.message());
            None
        }
    }
}

/// Meter keeps the items of a list that fit its share of the response.
struct Meter {
    left: usize,
    dropped: Vec<String>,
}

impl Meter {
    fn keep<T: Serialize>(&mut self, name: &str, items: &mut Vec<T>, share: usize) {
        let mut left = share.min(self.left);
        let (start, count) = (left, items.len());
        // One that is too large does not take the ones after it along.
        items.retain(|item| match left.checked_sub(json_len(item)) {
            Some(rest) => {
                left = rest;
                true
            }
            None => false,
        });
        self.left -= start - left;
        if items.len() < count {
            self.dropped.push(format!("{} {name}", count - items.len()));
        }
    }
}

fn fit(mut r: Response, warnings_dropped: usize) -> Response {
    let mut m = Meter {
        left: MAX_RESPONSE - 4096,
        dropped: Vec::new(),
    };
    let share = MAX_RESPONSE / 8;
    // Room for a value of MAX_VALUE whose every byte is escaped.
    let large = MAX_RESPONSE / 5;
    m.keep::<EffectiveSetting>("effective settings", &mut r.effective.settings, large);
    m.keep(
        "effective settings for root",
        &mut r.effective_root.settings,
        large,
    );
    m.keep("host keys", &mut r.host_keys, share / 2);
    m.keep("private host keys", &mut r.private_host_keys, share / 2);
    m.keep(
        "external key sources",
        &mut r.external_key_sources,
        share / 2,
    );
    m.keep("files", &mut r.files, share);
    m.keep("warnings", &mut r.warnings, share);
    m.keep("Match blocks", &mut r.match_blocks, share);
    m.keep("settings", &mut r.settings, usize::MAX);
    if warnings_dropped > 0 {
        m.dropped.push(format!("{warnings_dropped} warnings"));
    }
    if !m.dropped.is_empty() {
        r.truncated = true;
        let msg = format!("left out to bound the response: {}", m.dropped.join(", "));
        r.warnings
            .push(Warning::new("response_truncated", "", 0, &msg));
    }
    r
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake_host::FakeHost;
    use crate::keys::tests::{openssh_head, ED25519, ED25519_FP};
    use crate::sshd_config::MAIN_CONFIG;

    const ROOT: &str = "-T -C user=root,host=localhost,addr=127.0.0.1";

    fn codes(r: &Response) -> Vec<&'static str> {
        r.warnings.iter().map(|w| w.code).collect()
    }

    #[test]
    fn full_host() {
        let host = FakeHost::new()
            .file(MAIN_CONFIG, "PermitRootLogin no\nTrustedUserCAKeys /etc/ssh/ca.pub\nMatch User x\nAuthorizedKeysCommand /bin/c %u\nAuthorizedPrincipalsFile none\n")
            .file("/etc/ssh/ssh_host_ed25519_key.pub", &format!("{ED25519} root@h\n"))
            .file("/etc/ssh/ssh_host_bad_key.pub", "junk")
            .bytes("/etc/ssh/ssh_host_ed25519_key", &openssh_head("none"))
            .stat_as("/etc/ssh/ssh_host_ed25519_key", |s| s.mode = 0o600)
            .exec_ok("-V", "OpenSSH_9.6p1, OpenSSL 3")
            .exec_ok("-T", "port 22\npermitrootlogin no\nhostkey /etc/ssh/ssh_host_ed25519_key\nhostkey /srv/key\nhostkey /etc/ssh/ssh_host_rsa_key\nauthorizedprincipalsfile none\n")
            .exec_ok(ROOT, "port 22\npermitrootlogin yes\n");
        let r = collect(&host);
        assert_eq!(r.sshd.version.as_deref(), Some("OpenSSH_9.6p1"));
        assert_eq!(r.sshd.installed, Some(true));
        assert_eq!(
            (r.effective.source, r.effective_root.source),
            ("sshd", "sshd")
        );
        assert_eq!(r.effective_root.value("permitrootlogin"), Some("yes"));
        assert_eq!(r.host_keys.len(), 1);
        assert_eq!(r.host_keys[0].fingerprint, ED25519_FP);
        assert_eq!(r.private_host_keys.len(), 1);
        assert_eq!(r.private_host_keys[0].mode, 0o600);
        assert_eq!(codes(&r), ["invalid_host_key", "host_key_not_checked"]);
        let sources: Vec<&str> = r
            .external_key_sources
            .iter()
            .map(|s| s.keyword.as_str())
            .collect();
        assert_eq!(sources, ["trustedusercakeys", "authorizedkeyscommand"]);
        assert!(!r.truncated);
    }

    #[test]
    fn exec_failure_derives() {
        let host = FakeHost::new()
            .file(
                MAIN_CONFIG,
                "PermitRootLogin yes\nMatch Group g\nBanner none\n",
            )
            .exec_ok("-V", "OpenSSH_9.6p1")
            .exec_fail("-T", "sshd: no hostkeys available -- exiting.");
        let r = collect(&host);
        assert_eq!(
            (r.effective.source, r.effective_root.source),
            ("derived", "derived")
        );
        assert_eq!(r.effective.value("permitrootlogin"), Some("yes"));
        assert_eq!(codes(&r), ["effective_derived", "match_not_evaluated"]);
        assert!(r.warnings[0].message.contains("no hostkeys"));
    }

    #[test]
    fn long_effective_values_are_whole_or_flagged() {
        let long = "k".repeat(20_000);
        let over = "u".repeat(sshd_config::MAX_VALUE + 1);
        let host = FakeHost::new()
            .file(MAIN_CONFIG, "Port 22\n")
            .exec_ok(
                "-T",
                &format!("ciphers {long}\nallowusers {over}\nport 22\n"),
            )
            .exec_ok(ROOT, &format!("macs {over}\nport 22\n"));
        let r = collect(&host);
        assert_eq!(r.effective.value("ciphers"), Some(long.as_str()));
        assert_eq!(r.effective.value("port"), Some("22"));
        assert_eq!(codes(&r), ["value_truncated", "value_truncated"]);
        assert!(r.warnings[0]
            .message
            .starts_with("sshd -T: the allowusers value"));
        assert!(r.warnings[1]
            .message
            .starts_with("sshd -T for root: the macs value"));
        assert!(r.truncated);
        assert_eq!(r.effective.settings.len(), 3);
        assert_eq!(r.effective_root.settings.len(), 2);
        assert!(serde_json::to_string(&r).unwrap().len() < 400_000);
    }

    #[test]
    fn host_keys_without_a_trace_are_reported() {
        let host = FakeHost::new()
            .file(
                MAIN_CONFIG,
                "HostKey /etc/ssh/custom\nHostKey /etc/ssh/gone\nHostKey rel\n",
            )
            .file("/etc/ssh/custom", "x")
            .file("/etc/ssh/custom.pub", &format!("{ED25519}\n{ED25519}\n"));
        let r = collect(&host);
        assert_eq!(r.host_keys[0].path, "/etc/ssh/custom.pub");
        assert_eq!(r.private_host_keys.len(), 1);
        let codes = codes(&r);
        assert_eq!(
            codes
                .iter()
                .filter(|c| **c == "host_key_not_checked")
                .count(),
            2
        );
        assert!(codes.contains(&"invalid_host_key"));
    }

    #[test]
    fn nothing_installed() {
        let r = collect(&FakeHost::new());
        assert_eq!(
            (r.sshd.installed, r.sshd.config_present),
            (Some(false), false)
        );
        assert_eq!(
            (r.effective.source, r.effective_root.source),
            ("none", "none")
        );
        assert_eq!(codes(&r), ["config_missing", "sshd_missing"]);
    }

    #[test]
    fn unknown_owner_is_a_warning() {
        let host = FakeHost::new()
            .file(MAIN_CONFIG, "Port 22\n")
            .stat_as(MAIN_CONFIG, |s| (s.uid, s.gid) = (None, None));
        let r = collect(&host);
        assert_eq!(r.files[0].uid, None);
        assert!(codes(&r).contains(&"owner_unknown"));
    }

    #[test]
    fn response_is_bounded() {
        let value = "\\\\\"".repeat(1000);
        let mut raw = String::new();
        for i in 0..60 {
            raw += &format!("Match User u{i}\nBanner '{value}'\nForceCommand {value}\nfoo\n");
        }
        let mut host = FakeHost::new().file(MAIN_CONFIG, "Include x*\n");
        for i in 0..60 {
            host = host.file(&format!("/etc/ssh/x{i}"), &raw);
        }
        let test = format!("banner {value}\n").repeat(200);
        let host = host.exec_ok("-T", &test).exec_ok(ROOT, &test);
        let r = collect(&host);
        assert!(r.truncated);
        assert!(codes(&r).contains(&"response_truncated"));
        assert!(!r.settings.is_empty() && !r.effective.settings.is_empty());
        let len = serde_json::to_string(&r).unwrap().len();
        assert!(len < 400_000, "{len}");
    }
}
