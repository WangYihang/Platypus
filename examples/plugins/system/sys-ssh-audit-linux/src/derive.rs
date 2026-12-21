//! Effective sshd settings: from `sshd -T` when it runs, else worked out
//! from the explicit settings and sshd_config(5)'s defaults.

use crate::host::{Host, HostError};
use crate::sshd_config::{canonical, display_value, Loader, Setting, LIST_KEYWORDS, MAX_VALUE};
use crate::text::{clean, clean_message, glob_match, split_args, Clean, REDACTED};
use serde::Serialize;
use std::collections::{BTreeMap, BTreeSet};

pub const SSHD: &str = "/usr/sbin/sshd";

#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct EffectiveSetting {
    pub keyword: String,
    pub value: String,
    /// "sshd" (as printed by sshd -T), "config" or "default".
    pub origin: &'static str,
}

#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Effective {
    /// "sshd", "derived", or "none" when there is nothing to report.
    pub source: &'static str,
    pub settings: Vec<EffectiveSetting>,
    /// Keywords whose value is over MAX_VALUE and was cut.
    #[serde(skip)]
    pub cut: Vec<String>,
}

impl Effective {
    pub fn none() -> Self {
        Effective {
            source: "none",
            ..Default::default()
        }
    }

    pub fn keywords(&self) -> BTreeSet<String> {
        self.settings.iter().map(|s| s.keyword.clone()).collect()
    }

    pub fn value(&self, keyword: &str) -> Option<&str> {
        let hit = self.settings.iter().find(|s| s.keyword == keyword);
        hit.map(|s| s.value.as_str())
    }
}

/// Why `sshd -T` gave no settings.
#[derive(Debug, PartialEq)]
pub enum TestFailure {
    /// /usr/sbin/sshd does not exist.
    NotInstalled,
    Failed(String),
}

pub fn sshd_version(host: &dyn Host) -> Option<String> {
    let out = host.exec(SSHD, &["-V".to_string()]).ok()?;
    // sshd before 9.2 has no -V, but its usage error names the version.
    let text = format!("{}\n{}", out.stdout, out.stderr);
    let line = text.lines().find(|l| l.starts_with("OpenSSH_"))?;
    let version = line.split(',').next().unwrap_or(line);
    Some(clean(version.trim(), 128))
}

/// run_test runs `sshd -T`, for one connecting user when given.
pub fn run_test(host: &dyn Host, user: Option<&str>) -> Result<Effective, TestFailure> {
    let mut args = vec!["-T".to_string()];
    if let Some(user) = user {
        args.push("-C".to_string());
        args.push(format!("user={user},host=localhost,addr=127.0.0.1"));
    }
    let out = match host.exec(SSHD, &args) {
        Ok(out) => out,
        Err(HostError::NotFound) => return Err(TestFailure::NotInstalled),
        Err(e) => return Err(TestFailure::Failed(clean_message(&e.message(), 200))),
    };
    if out.exit_code != 0 || out.stdout_truncated {
        let last = out.stderr.lines().rev().find(|l| !l.trim().is_empty());
        let reason = match out.stdout_truncated {
            true => "output over 1 MiB",
            false => last.unwrap_or("no error message"),
        };
        return Err(TestFailure::Failed(clean_message(reason, 200)));
    }
    let mut cut = Vec::new();
    let lines = out.stdout.lines();
    let settings: Vec<EffectiveSetting> =
        lines.filter_map(|l| parse_test_line(l, &mut cut)).collect();
    if settings.is_empty() {
        return Err(TestFailure::Failed("no output".into()));
    }
    Ok(Effective {
        source: "sshd",
        settings,
        cut,
    })
}

/// parse_test_line parses "keyword value"; None only for a blank line.
fn parse_test_line(line: &str, cut: &mut Vec<String>) -> Option<EffectiveSetting> {
    let line = line.trim();
    if line.is_empty() {
        return None;
    }
    let (keyword, value) = line.split_once(' ').unwrap_or((line, ""));
    let keyword = keyword.to_ascii_lowercase();
    let value = match keyword.as_str() {
        "setenv" => match split_args(value) {
            Some(args) => display_value("setenv", "", &args),
            None => REDACTED.to_string(),
        },
        _ => value.to_string(),
    };
    let keyword = clean(canonical(&keyword), 64);
    let mut text = Clean::new(MAX_VALUE);
    let value = text.text(&value, MAX_VALUE);
    if text.truncated {
        cut.push(keyword.clone());
    }
    Some(EffectiveSetting {
        keyword,
        value,
        origin: "sshd",
    })
}

/// Defaults of sshd_config(5) that have been the same since OpenSSH 7.4.
/// Algorithm lists change between versions and distributions, so derived
/// settings leave them out rather than guess.
const DEFAULTS: &[(&str, &str)] = &[
    ("addressfamily", "any"),
    ("allowagentforwarding", "yes"),
    ("allowstreamlocalforwarding", "yes"),
    ("allowtcpforwarding", "yes"),
    ("authenticationmethods", "any"),
    ("authorizedkeyscommand", "none"),
    (
        "authorizedkeysfile",
        ".ssh/authorized_keys .ssh/authorized_keys2",
    ),
    ("authorizedprincipalscommand", "none"),
    ("authorizedprincipalsfile", "none"),
    ("banner", "none"),
    ("chrootdirectory", "none"),
    ("clientalivecountmax", "3"),
    ("clientaliveinterval", "0"),
    ("disableforwarding", "no"),
    ("forcecommand", "none"),
    ("gatewayports", "no"),
    ("gssapiauthentication", "no"),
    ("hostbasedauthentication", "no"),
    ("ignorerhosts", "yes"),
    ("kbdinteractiveauthentication", "yes"),
    ("kerberosauthentication", "no"),
    ("logingracetime", "120"),
    ("loglevel", "INFO"),
    ("maxauthtries", "6"),
    ("maxsessions", "10"),
    ("passwordauthentication", "yes"),
    ("permitemptypasswords", "no"),
    ("permitrootlogin", "prohibit-password"),
    ("permittty", "yes"),
    ("permittunnel", "no"),
    ("permituserenvironment", "no"),
    ("permituserrc", "yes"),
    ("port", "22"),
    ("pubkeyauthentication", "yes"),
    ("strictmodes", "yes"),
    ("syslogfacility", "AUTH"),
    ("trustedusercakeys", "none"),
    ("usepam", "no"),
    ("x11forwarding", "no"),
];

/// derive works out the settings outside Match blocks or, with a user,
/// those for that user connecting from 127.0.0.1. The second result is
/// how many Match blocks could not be evaluated and were left out.
pub fn derive(settings: &[Setting], user: Option<&str>) -> (Effective, usize) {
    let mut global: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
    let mut matched: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
    let mut unknown: BTreeSet<&[String]> = BTreeSet::new();
    for s in settings {
        let applies = match user {
            _ if s.scope.is_empty() => Some(true),
            Some(user) => scope_applies(&s.scope, user),
            None => Some(false),
        };
        match applies {
            Some(false) => continue,
            None => {
                unknown.insert(&s.scope);
                continue;
            }
            Some(true) => {}
        }
        let into = if s.scope.is_empty() {
            &mut global
        } else {
            &mut matched
        };
        let values = into.entry(&s.keyword).or_default();
        if values.is_empty() || LIST_KEYWORDS.contains(&s.keyword.as_str()) {
            values.push(&s.value);
        }
    }
    // What a Match sets replaces the global value.
    global.extend(matched);
    let mut out: Vec<EffectiveSetting> = Vec::new();
    for (keyword, values) in &global {
        out.extend(values.iter().map(|v| setting(keyword, v, "config")));
    }
    let missing = DEFAULTS.iter().filter(|(k, _)| !global.contains_key(k));
    out.extend(missing.map(|(k, v)| setting(k, v, "default")));
    out.sort_by(|a, b| a.keyword.cmp(&b.keyword));
    let effective = Effective {
        source: "derived",
        settings: out,
        cut: Vec::new(), // the loader has reported each cut value
    };
    (effective, unknown.len())
}

fn setting(keyword: &str, value: &str, origin: &'static str) -> EffectiveSetting {
    EffectiveSetting {
        keyword: keyword.to_string(),
        value: Clean::new(MAX_VALUE).text(value, MAX_VALUE),
        origin,
    }
}

/// scope_applies evaluates nested Match criteria for a local connection
/// of user; None when a criterion needs something unknown (a group, the
/// local port).
fn scope_applies(scope: &[String], user: &str) -> Option<bool> {
    let mut all = Some(true);
    for criteria in scope {
        match criteria_apply(criteria, user) {
            Some(false) => return Some(false),
            Some(true) => {}
            None => all = None,
        }
    }
    all
}

fn criteria_apply(criteria: &str, user: &str) -> Option<bool> {
    let words: Vec<&str> = criteria
        .split([' ', '='])
        .filter(|w| !w.is_empty())
        .collect();
    if words.len() == 1 && words[0].eq_ignore_ascii_case("all") {
        return Some(true);
    }
    let mut result = Some(true);
    for pair in words.chunks(2) {
        let [name, patterns] = pair else { return None };
        let hit = match name.to_ascii_lowercase().as_str() {
            "user" => Some(match_list(patterns, |p| glob_match(p, user, false))),
            "host" => Some(match_list(patterns, |p| glob_match(p, "localhost", false))),
            "address" => Some(match_list(patterns, matches_loopback)),
            _ => None,
        };
        match hit {
            Some(false) => return Some(false),
            Some(true) => {}
            None => result = None,
        }
    }
    result
}

/// match_list is OpenSSH's pattern list: a negated hit wins.
fn match_list(patterns: &str, hit: impl Fn(&str) -> bool) -> bool {
    let mut matched = false;
    for p in patterns.split(',') {
        match p.strip_prefix('!') {
            Some(p) if hit(p) => return false,
            Some(_) => {}
            None => matched |= hit(p),
        }
    }
    matched
}

fn matches_loopback(pattern: &str) -> bool {
    let Some((net, bits)) = pattern.split_once('/') else {
        return glob_match(pattern, "127.0.0.1", false);
    };
    let (Ok(net), Ok(bits)) = (net.parse::<std::net::Ipv4Addr>(), bits.parse::<u32>()) else {
        return false;
    };
    let mask = u32::MAX.checked_shl(32 - bits.min(32)).unwrap_or(0);
    let addr = u32::from(std::net::Ipv4Addr::LOCALHOST);
    u32::from(net) & mask == addr & mask
}

/// Outcome of asking sshd, falling back to deriving.
pub struct Resolved {
    pub effective: Effective,
    pub root: Effective,
}

/// resolve fills in both views from what `sshd -T` gave, deriving what
/// it did not, with a warning for each fallback.
pub fn resolve(
    global: Result<Effective, TestFailure>,
    root: Option<Result<Effective, TestFailure>>,
    config: &mut Loader,
) -> Resolved {
    if global == Err(TestFailure::NotInstalled) && !config.present {
        config.warn("sshd_missing", SSHD, 0, "sshd is not installed");
        return Resolved {
            effective: Effective::none(),
            root: Effective::none(),
        };
    }
    let failed = global.is_err();
    let effective = global.unwrap_or_else(|e| fall_back(e, None, config));
    let root = match root {
        Some(Ok(root)) => root,
        Some(Err(e)) => fall_back(e, Some("root"), config),
        // Not run because sshd -T had failed already.
        None if failed => derive_warned(Some("root"), config),
        None => Effective::none(),
    };
    for (what, e) in [("sshd -T", &effective), ("sshd -T for root", &root)] {
        for keyword in &e.cut {
            let msg = format!("{what}: the {keyword} value is over 32 KiB");
            config.cut_value(SSHD, 0, &msg);
        }
    }
    Resolved { effective, root }
}

fn fall_back(e: TestFailure, user: Option<&str>, config: &mut Loader) -> Effective {
    let what = if user.is_some() {
        "sshd -T for root"
    } else {
        "sshd -T"
    };
    let why = match e {
        TestFailure::NotInstalled => "not found".to_string(),
        TestFailure::Failed(why) => why,
    };
    let msg = format!("{what} failed, settings derived from the files and defaults: {why}");
    config.warn("effective_derived", SSHD, 0, &msg);
    derive_warned(user, config)
}

fn derive_warned(user: Option<&str>, config: &mut Loader) -> Effective {
    let (effective, unknown) = derive(&config.settings, user);
    if unknown > 0 {
        let msg =
            format!("{unknown} Match blocks could not be evaluated for root and were left out");
        config.warn("match_not_evaluated", SSHD, 0, &msg);
    }
    effective
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake_host::FakeHost;
    use crate::sshd_config::{load, MAIN_CONFIG};

    fn settings(raw: &str) -> Vec<Setting> {
        load(&FakeHost::new().file(MAIN_CONFIG, raw), BTreeSet::new()).settings
    }

    fn derived(raw: &str, user: Option<&str>) -> (Effective, usize) {
        derive(&settings(raw), user)
    }

    #[test]
    fn derives_first_values_lists_and_defaults() {
        let raw = "PermitRootLogin yes\nPermitRootLogin no\nAllowUsers a b\nAllowUsers c\n\
                   Match User root Address 127.0.0.0/8\nPermitRootLogin forced-commands-only\nAllowUsers r\n\
                   Match Group wheel\nPasswordAuthentication no\n";
        let (e, unknown) = derived(raw, None);
        assert_eq!((e.source, unknown), ("derived", 0));
        assert_eq!(e.value("permitrootlogin"), Some("yes"));
        assert_eq!(e.value("maxauthtries"), Some("6"));
        assert_eq!(e.value("ciphers"), None);
        let users: Vec<_> = e
            .settings
            .iter()
            .filter(|s| s.keyword == "allowusers")
            .collect();
        assert_eq!(
            (users.len(), users[1].value.as_str(), users[1].origin),
            (2, "c", "config")
        );
        let (e, unknown) = derived(raw, Some("root"));
        assert_eq!(e.value("permitrootlogin"), Some("forced-commands-only"));
        assert_eq!(e.value("allowusers"), Some("r"));
        assert_eq!(e.value("passwordauthentication"), Some("yes"));
        assert_eq!(unknown, 1);
    }

    #[test]
    fn match_criteria() {
        for (criteria, want) in [
            ("all", Some(true)),
            ("User root", Some(true)),
            ("User=root", Some(true)),
            ("user r*,!root", Some(false)),
            ("User git", Some(false)),
            ("Host local*", Some(true)),
            ("Address 127.0.0.1/32", Some(true)),
            ("Address 0.0.0.0/0", Some(true)),
            ("Address 10.0.0.0/8,::1/128", Some(false)),
            ("Address 1.2.3.4/99", Some(false)),
            ("Group wheel", None),
            ("Group wheel User git", Some(false)),
            ("User", None),
        ] {
            assert_eq!(criteria_apply(criteria, "root"), want, "{criteria}");
        }
    }

    #[test]
    fn version_from_v_flag_or_usage_error() {
        let host = FakeHost::new().exec_fail(
            "-V",
            "OpenSSH_9.6p1 Ubuntu-3ubuntu13.20, OpenSSL 3.0.13 30 Jan 2024\n",
        );
        assert_eq!(
            sshd_version(&host).as_deref(),
            Some("OpenSSH_9.6p1 Ubuntu-3ubuntu13.20")
        );
        let host = FakeHost::new().exec_fail(
            "-V",
            "unknown option -- V\nOpenSSH_8.0p1, OpenSSL 1.1.1k\nusage: sshd\n",
        );
        assert_eq!(sshd_version(&host).as_deref(), Some("OpenSSH_8.0p1"));
        assert_eq!(sshd_version(&FakeHost::new()), None);
    }

    #[test]
    fn test_output_and_failures() {
        let host = FakeHost::new().exec_ok(
            "-T",
            "port 22\nPermitRootLogin without-password\nsetenv A=1 B=2\nbanner none\n\n",
        );
        let e = run_test(&host, None).unwrap();
        assert_eq!(e.source, "sshd");
        assert_eq!(e.value("permitrootlogin"), Some("without-password"));
        assert_eq!(e.value("setenv"), Some("A=[redacted] B=[redacted]"));
        assert_eq!(
            run_test(&host, Some("root")),
            Err(TestFailure::NotInstalled)
        );
        let host = FakeHost::new().exec_fail(
            "-T",
            "debug\nMissing privilege separation directory: /run/sshd\n\n",
        );
        let want = "Missing privilege separation directory: /run/sshd".to_string();
        assert_eq!(run_test(&host, None), Err(TestFailure::Failed(want)));
        let host = FakeHost::new().exec_ok("-T", "");
        assert!(run_test(&host, None).is_err());
        // A keyword without a value is kept, and so is an odd setenv.
        let host = FakeHost::new().exec_ok("-T", "versionaddendum \nsetenv \"A=1\n");
        let e = run_test(&host, None).unwrap();
        assert_eq!(e.value("versionaddendum"), Some(""));
        assert_eq!(e.value("setenv"), Some(REDACTED));
    }
}
