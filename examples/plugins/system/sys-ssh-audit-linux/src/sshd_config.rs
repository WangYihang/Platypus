//! Reading sshd_config with its includes, the way sshd does: keywords
//! are case-insensitive, Include patterns are relative to /etc/ssh and
//! read in glob order, a Match lasts until the next Match or the end of
//! the file it is in, and the first value of a keyword wins except for
//! the few that accumulate.

use crate::host::{read_file, stat_file, Host, HostError, Stat};
use crate::keys::sha256_hex;
use crate::text::{
    clean, glob_match, holds_private_key, redact_env, split_args, split_keyword, Clean, Warning,
    MAX_PATH,
};
use serde::Serialize;
use std::collections::BTreeSet;

pub const CONFIG_DIR: &str = "/etc/ssh";
pub const MAIN_CONFIG: &str = "/etc/ssh/sshd_config";
pub const MAX_DEPTH: usize = 16;
pub const MAX_FILES: usize = 64;
pub const MAX_FILE_BYTES: usize = 256 * 1024;
/// A longer value is cut and reported. Two sshd -T replies with a value
/// of this size each still fit collect_ssh_config's response.
pub const MAX_VALUE: usize = 32 * 1024;
const MAX_CRITERIA: usize = 1024;
const MAX_WARNINGS: usize = 100;
const MAX_DIR_ENTRIES: usize = 2000;

#[derive(Serialize, Debug, Clone)]
pub struct ConfigFile {
    pub path: String,
    /// None when the file was not read in full.
    pub sha256: Option<String>,
    pub size: u64,
    pub mode: u32,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

#[derive(Serialize, Debug, Clone)]
pub struct Setting {
    /// Lower case, with old names replaced by the one `sshd -T` prints.
    pub keyword: String,
    pub value: String,
    pub file: String,
    pub line: usize,
    /// The Match criteria that must all hold; empty outside a Match.
    #[serde(rename = "match")]
    pub scope: Vec<String>,
    /// An earlier line of the same scope already set the keyword, so
    /// sshd ignores this one.
    pub shadowed: bool,
    #[serde(skip)]
    pub args: Vec<String>,
}

#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct MatchBlock {
    pub file: String,
    pub line: usize,
    #[serde(rename = "match")]
    pub scope: Vec<String>,
}

/// Keywords whose lines add up instead of the first one winning.
pub const LIST_KEYWORDS: &[&str] = &[
    "acceptenv",
    "allowgroups",
    "allowusers",
    "denygroups",
    "denyusers",
    "hostcertificate",
    "hostkey",
    "listenaddress",
    "port",
    "subsystem",
];

/// Old names of keywords that sshd still reads.
const ALIASES: &[(&str, &str)] = &[
    (
        "challengeresponseauthentication",
        "kbdinteractiveauthentication",
    ),
    ("dsaauthentication", "pubkeyauthentication"),
    ("hostbasedacceptedkeytypes", "hostbasedacceptedalgorithms"),
    ("hostdsakey", "hostkey"),
    ("keepalive", "tcpkeepalive"),
    ("pubkeyacceptedkeytypes", "pubkeyacceptedalgorithms"),
    ("skeyauthentication", "kbdinteractiveauthentication"),
];

/// The value is a command line, kept as written.
const RAW_VALUE: &[&str] = &[
    "authorizedkeyscommand",
    "authorizedprincipalscommand",
    "forcecommand",
    "subsystem",
];

/// Keywords of sshd_config(5), current and removed. A line with any
/// other word is reported by number only, since its text could be
/// anything (say, a line of a key file named by an Include).
const KNOWN: &[&str] = &[
    "acceptenv",
    "addressfamily",
    "allowagentforwarding",
    "allowgroups",
    "allowstreamlocalforwarding",
    "allowtcpforwarding",
    "allowusers",
    "authenticationmethods",
    "authorizedkeyscommand",
    "authorizedkeyscommanduser",
    "authorizedkeysfile",
    "authorizedprincipalscommand",
    "authorizedprincipalscommanduser",
    "authorizedprincipalsfile",
    "banner",
    "canonicaldomains",
    "casignaturealgorithms",
    "channeltimeout",
    "chrootdirectory",
    "ciphers",
    "clientalivecountmax",
    "clientaliveinterval",
    "compression",
    "debianbanner",
    "denygroups",
    "denyusers",
    "disableforwarding",
    "exposeauthinfo",
    "fingerprinthash",
    "forcecommand",
    "gatewayports",
    "gssapiauthentication",
    "gssapicleanupcredentials",
    "gssapikexalgorithms",
    "gssapikeyexchange",
    "gssapistorecredentialsonrekey",
    "gssapistrictacceptorcheck",
    "hostbasedacceptedalgorithms",
    "hostbasedauthentication",
    "hostbasedusesnamefrompacketonly",
    "hostcertificate",
    "hostkey",
    "hostkeyagent",
    "hostkeyalgorithms",
    "ignorerhosts",
    "ignoreuserknownhosts",
    "ipqos",
    "kbdinteractiveauthentication",
    "kerberosauthentication",
    "kerberosgetafstoken",
    "kerberosorlocalpasswd",
    "kerberosticketcleanup",
    "kerberosusekuserok",
    "kexalgorithms",
    "keyregenerationinterval",
    "listenaddress",
    "logingracetime",
    "loglevel",
    "logverbose",
    "macs",
    "maxauthtries",
    "maxsessions",
    "maxstartups",
    "modulifile",
    "pamservicename",
    "passwordauthentication",
    "permitemptypasswords",
    "permitlisten",
    "permitopen",
    "permitrootlogin",
    "permittty",
    "permittunnel",
    "permituserenvironment",
    "permituserrc",
    "persourcemaxstartups",
    "persourcenetblocksize",
    "persourcepenalties",
    "persourcepenaltyexemptlist",
    "pidfile",
    "port",
    "printlastlog",
    "printmotd",
    "protocol",
    "pubkeyacceptedalgorithms",
    "pubkeyauthentication",
    "pubkeyauthoptions",
    "rdomain",
    "refuseconnection",
    "rekeylimit",
    "requiredrsasize",
    "revokedkeys",
    "rhostsrsaauthentication",
    "rsaauthentication",
    "securitykeyprovider",
    "serverkeybits",
    "setenv",
    "sshdauthpath",
    "sshdsessionpath",
    "streamlocalbindmask",
    "streamlocalbindunlink",
    "strictmodes",
    "subsystem",
    "syslogfacility",
    "tcpkeepalive",
    "trustedusercakeys",
    "unusedconnectiontimeout",
    "usedns",
    "uselogin",
    "usepam",
    "useprivilegeseparation",
    "versionaddendum",
    "x11displayoffset",
    "x11forwarding",
    "x11maxdisplays",
    "x11uselocalhost",
    "xauthlocation",
];

pub fn canonical(keyword: &str) -> &str {
    let alias = ALIASES.iter().find(|(old, _)| *old == keyword);
    alias.map_or(keyword, |(_, new)| new)
}

/// display_value is how a setting's value is reported.
pub fn display_value(keyword: &str, raw: &str, args: &[String]) -> String {
    if keyword == "setenv" {
        let names: Vec<String> = args.iter().map(|a| redact_env(a)).collect();
        return names.join(" ");
    }
    if RAW_VALUE.contains(&keyword) {
        return raw.to_string();
    }
    let quote = |a: &String| match a.contains(' ') || a.is_empty() {
        true => format!("\"{a}\""),
        false => a.clone(),
    };
    args.iter().map(quote).collect::<Vec<_>>().join(" ")
}

pub struct Loader<'a> {
    host: &'a dyn Host,
    /// Keywords this host's `sshd -T` prints, so a newer sshd's
    /// settings are not taken for unknown.
    extra_known: BTreeSet<String>,
    seen: BTreeSet<(Vec<String>, String)>,
    stack: Vec<String>,
    loads: usize,
    pub files: Vec<ConfigFile>,
    pub settings: Vec<Setting>,
    pub blocks: Vec<MatchBlock>,
    pub warnings: Vec<Warning>,
    pub warnings_dropped: usize,
    /// Something was cut or left out for size.
    pub truncated: bool,
    /// Part of the configuration was not read, so settings may be
    /// missing.
    pub incomplete: bool,
    /// The main file exists.
    pub present: bool,
}

/// Warnings that mean a file, or a part of one, was not read.
const UNREAD_CODES: &[&str] = &[
    "directory_too_large",
    "file_too_large",
    "include_too_deep",
    "out_of_scope",
    "permission_denied",
    "private_key_in_config",
    "read_failed",
    "too_many_files",
];

/// load reads /etc/ssh/sshd_config and what it includes.
pub fn load<'a>(host: &'a dyn Host, extra_known: BTreeSet<String>) -> Loader<'a> {
    let mut loader = Loader {
        host,
        extra_known,
        seen: BTreeSet::new(),
        stack: Vec::new(),
        loads: 0,
        files: Vec::new(),
        settings: Vec::new(),
        blocks: Vec::new(),
        warnings: Vec::new(),
        warnings_dropped: 0,
        truncated: false,
        incomplete: false,
        present: true,
    };
    if matches!(host.stat(MAIN_CONFIG), Err(HostError::NotFound)) {
        loader.present = false;
        loader.warn(
            "config_missing",
            MAIN_CONFIG,
            0,
            "no sshd_config on this host",
        );
    } else {
        loader.file(MAIN_CONFIG, &[], (MAIN_CONFIG, 0));
    }
    loader
}

impl Loader<'_> {
    pub fn warn(&mut self, code: &'static str, path: &str, line: usize, msg: &str) {
        self.incomplete |= UNREAD_CODES.contains(&code);
        if self.warnings.len() < MAX_WARNINGS {
            self.warnings.push(Warning::new(code, path, line, msg));
        } else {
            self.warnings_dropped += 1;
        }
    }

    /// file reads one config file; from is the Include line naming it.
    fn file(&mut self, path: &str, scope: &[String], from: (&str, usize)) {
        if self.stack.iter().any(|p| p == path) {
            self.warn(
                "include_cycle",
                from.0,
                from.1,
                "a file includes itself, not read again",
            );
            return;
        }
        if self.stack.len() > MAX_DEPTH {
            self.truncated = true;
            self.warn(
                "include_too_deep",
                from.0,
                from.1,
                "more than 16 nested includes",
            );
            return;
        }
        if self.loads == MAX_FILES {
            self.truncated = true;
            self.warn(
                "too_many_files",
                from.0,
                from.1,
                "more than 64 files, the rest not read",
            );
            return;
        }
        self.loads += 1;
        let Some(data) = self.read(path) else { return };
        self.stack.push(path.to_string());
        self.lines(path, &data, scope);
        self.stack.pop();
    }

    fn read(&mut self, path: &str) -> Option<Vec<u8>> {
        let read = stat_file(self.host, path).and_then(|st| {
            let (data, more) = read_file(self.host, path, st.size, MAX_FILE_BYTES)?;
            Ok((st, data, more))
        });
        let (st, mut data, more) = match read {
            Ok(read) => read,
            Err(e) => {
                self.warn(read_code(&e), path, 0, &e.message());
                return None;
            }
        };
        self.record(path, &st, (!more).then(|| sha256_hex(&data)));
        if more {
            self.truncated = true;
            self.warn(
                "file_too_large",
                path,
                0,
                "only the first 256 KiB were read",
            );
            // The last line is cut in the middle.
            let end = data.iter().rposition(|b| *b == b'\n').unwrap_or(0);
            data.truncate(end);
        }
        if holds_private_key(&data) {
            self.warn(
                "private_key_in_config",
                path,
                0,
                "holds a private key, not parsed",
            );
            return None;
        }
        Some(data)
    }

    fn record(&mut self, path: &str, st: &Stat, sha256: Option<String>) {
        let path = clean(path, MAX_PATH);
        if self.files.iter().any(|f| f.path == path) {
            return;
        }
        self.files.push(ConfigFile {
            path,
            sha256,
            size: st.size,
            mode: st.mode,
            uid: st.uid,
            gid: st.gid,
        });
    }

    fn lines(&mut self, path: &str, data: &[u8], outer: &[String]) {
        let mut scope = outer.to_vec();
        for (i, raw) in data.split(|b| *b == b'\n').enumerate() {
            let text = String::from_utf8_lossy(raw);
            let Some((keyword, rest)) = split_keyword(&text) else {
                continue;
            };
            let keyword = canonical(&keyword).to_string();
            let known = matches!(keyword.as_str(), "match" | "include")
                || KNOWN.contains(&keyword.as_str())
                || self.extra_known.contains(&keyword);
            if !known {
                self.warn(
                    "unknown_keyword",
                    path,
                    i + 1,
                    "not a known sshd_config keyword",
                );
                continue;
            }
            let args = match split_args(rest) {
                Some(args) if !args.is_empty() => args,
                Some(_) => {
                    self.warn("missing_value", path, i + 1, "the keyword has no value");
                    continue;
                }
                None => {
                    self.warn("malformed_line", path, i + 1, "unterminated quote");
                    continue;
                }
            };
            match keyword.as_str() {
                "match" => {
                    scope = outer.to_vec();
                    let criteria = args.join(" ");
                    if criteria.len() > MAX_CRITERIA {
                        self.cut_value(path, i + 1, "the Match criteria are over 1 KiB");
                    }
                    scope.push(clean(&criteria, MAX_CRITERIA));
                    let block = MatchBlock {
                        file: clean(path, MAX_PATH),
                        line: i + 1,
                        scope: scope.clone(),
                    };
                    self.blocks.push(block);
                }
                "include" => self.include(path, i + 1, &args, &scope),
                _ => self.setting(&keyword, rest, args, (path, i + 1), &scope),
            }
        }
    }

    /// cut_value reports a value that is not returned whole.
    pub fn cut_value(&mut self, path: &str, line: usize, what: &str) {
        self.truncated = true;
        self.warn(
            "value_truncated",
            path,
            line,
            &format!("{what} and was cut"),
        );
    }

    fn setting(
        &mut self,
        keyword: &str,
        raw: &str,
        args: Vec<String>,
        at: (&str, usize),
        scope: &[String],
    ) {
        let first = self.seen.insert((scope.to_vec(), keyword.to_string()));
        let mut text = Clean::new(MAX_VALUE);
        let value = text.text(&display_value(keyword, raw, &args), MAX_VALUE);
        if text.truncated {
            let msg = format!("the {keyword} value is over 32 KiB");
            self.cut_value(at.0, at.1, &msg);
        }
        self.settings.push(Setting {
            keyword: clean(keyword, 64),
            value,
            file: clean(at.0, MAX_PATH),
            line: at.1,
            scope: scope.to_vec(),
            shadowed: !first && !LIST_KEYWORDS.contains(&keyword),
            args,
        });
    }

    fn include(&mut self, path: &str, line: usize, patterns: &[String], scope: &[String]) {
        for pattern in patterns {
            let full = match pattern.starts_with('/') {
                true => pattern.clone(),
                false => format!("{CONFIG_DIR}/{pattern}"),
            };
            for file in self.expand(&full, (path, line)) {
                self.file(&file, scope, (path, line));
            }
        }
    }

    /// expand is glob(3): each component with a wildcard is matched
    /// against the directory's names, sorted; dot files need a dot.
    fn expand(&mut self, pattern: &str, from: (&str, usize)) -> Vec<String> {
        let mut paths = vec![String::new()];
        for part in pattern.split('/').filter(|p| !p.is_empty()) {
            if !part.contains(['*', '?', '[']) {
                paths.iter_mut().for_each(|p| *p = format!("{p}/{part}"));
                continue;
            }
            let mut next = Vec::new();
            for dir in &paths {
                let names = self.names(dir, from);
                let hits = names
                    .iter()
                    .filter(|n| !n.starts_with('.') || part.starts_with('.'))
                    .filter(|n| glob_match(part, n, true));
                next.extend(hits.map(|n| format!("{dir}/{n}")));
                if next.len() > MAX_FILES {
                    self.truncated = true;
                    let msg = "an include pattern matches more than 64 paths, not all searched";
                    self.warn("too_many_files", from.0, from.1, msg);
                    break;
                }
            }
            paths = next;
        }
        paths
    }

    fn names(&mut self, dir: &str, from: (&str, usize)) -> Vec<String> {
        let dir = if dir.is_empty() { "/" } else { dir };
        match self.host.list(dir, MAX_DIR_ENTRIES) {
            Ok((entries, more)) => {
                if more {
                    self.truncated = true;
                    self.warn(
                        "directory_too_large",
                        dir,
                        0,
                        "more than 2000 entries, the rest not searched",
                    );
                }
                entries.into_iter().map(|e| e.name).collect()
            }
            Err(HostError::NotFound) => Vec::new(),
            Err(e) => {
                let msg = format!("include pattern in {dir}: {}", e.message());
                self.warn(read_code(&e), from.0, from.1, &msg);
                Vec::new()
            }
        }
    }
}

fn read_code(e: &HostError) -> &'static str {
    match e {
        HostError::NotFound => "file_missing",
        HostError::OutOfScope => "out_of_scope",
        HostError::PermissionDenied => "permission_denied",
        HostError::Other(_) => "read_failed",
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake_host::FakeHost;

    fn codes(l: &Loader) -> Vec<(&'static str, usize)> {
        l.warnings.iter().map(|w| (w.code, w.line)).collect()
    }

    #[test]
    fn include_match_and_first_value() {
        let host = FakeHost::new()
            .file(
                MAIN_CONFIG,
                "Include sshd_config.d/*.conf\n\
                 permitROOTlogin yes\nPort 22\nPort 2222 # alt\n\
                 Match User git Address 10.0.0.0/8\n  PasswordAuthentication no\n\
                 \x20 Include /etc/ssh/extra\n  X11Forwarding no\n\
                 Match all\nPasswordAuthentication yes\n",
            )
            .file("/etc/ssh/sshd_config.d/20-b.conf", "PermitRootLogin no\n")
            .file(
                "/etc/ssh/sshd_config.d/10-a.conf",
                "PasswordAuthentication no\nMatch User a\nPermitRootLogin yes\n",
            )
            .file("/etc/ssh/sshd_config.d/.hidden.conf", "Port 1\n")
            .file("/etc/ssh/sshd_config.d/x.bak", "Port 1\n")
            .file(
                "/etc/ssh/extra",
                "X11Forwarding yes\nMatch Group g\nBanner none\n",
            );
        let l = load(&host, BTreeSet::new());
        assert!(
            l.present && !l.truncated && l.warnings.is_empty(),
            "{:?}",
            l.warnings
        );
        let got: Vec<String> = l
            .settings
            .iter()
            .map(|s| {
                format!(
                    "{} {} [{}] {}",
                    s.keyword,
                    s.value,
                    s.scope.join(" & "),
                    s.shadowed
                )
            })
            .collect();
        assert_eq!(
            got,
            [
                "passwordauthentication no [] false",
                "permitrootlogin yes [User a] false",
                "permitrootlogin no [] false",
                "permitrootlogin yes [] true",
                "port 22 [] false",
                "port 2222 [] false",
                "passwordauthentication no [User git Address 10.0.0.0/8] false",
                "x11forwarding yes [User git Address 10.0.0.0/8] false",
                "banner none [User git Address 10.0.0.0/8 & Group g] false",
                "x11forwarding no [User git Address 10.0.0.0/8] true",
                "passwordauthentication yes [all] false",
            ]
        );
        assert_eq!(l.settings[3].file, MAIN_CONFIG);
        assert_eq!(l.settings[3].line, 2);
        assert_eq!(l.blocks.len(), 4);
        assert_eq!(l.files.len(), 4);
        assert_eq!(l.files[0].mode, 0o644);
        assert_eq!(
            l.files[1].sha256,
            Some(sha256_hex(
                b"PasswordAuthentication no\nMatch User a\nPermitRootLogin yes\n"
            ))
        );
    }

    #[test]
    fn problems_are_reported_without_text() {
        let host = FakeHost::new().file(
            MAIN_CONFIG,
            "b3BlbnNzaC1rZXktdjE=\nBanner\nBanner \"x\nInclude /srv/x.conf /etc/ssh/none\n\
             ChallengeResponseAuthentication no\nKbdInteractiveAuthentication yes\n\
             SetEnv TOKEN=hunter2 B=\"c d\"\nForceCommand sh -c \"x  y\"\nNewKeyword 1\n",
        );
        let l = load(&host, BTreeSet::from(["newkeyword".to_string()]));
        assert_eq!(
            codes(&l),
            [
                ("unknown_keyword", 1),
                ("missing_value", 2),
                ("malformed_line", 3),
                ("out_of_scope", 0),
                ("file_missing", 0),
            ]
        );
        assert!(!format!("{:?}", l.warnings).contains("b3Blb"));
        let values: Vec<&str> = l.settings.iter().map(|s| s.value.as_str()).collect();
        assert_eq!(
            values,
            [
                "no",
                "yes",
                "TOKEN=[redacted] B=[redacted]",
                "sh -c \"x  y\"",
                "1"
            ]
        );
        assert!(l.settings[1].shadowed);
    }

    #[test]
    fn cycles_depth_and_file_caps() {
        let host = FakeHost::new()
            .file(MAIN_CONFIG, "Include a\nPort 22\n")
            .file("/etc/ssh/a", "Include sshd_config\nInclude a\n");
        let l = load(&host, BTreeSet::new());
        assert_eq!(codes(&l), [("include_cycle", 1), ("include_cycle", 2)]);
        assert_eq!(l.settings.len(), 1);

        let mut host = FakeHost::new().file(MAIN_CONFIG, "Include d1\n");
        for i in 1..30 {
            host = host.file(&format!("/etc/ssh/d{i}"), &format!("Include d{}\n", i + 1));
        }
        let l = load(&host, BTreeSet::new());
        assert_eq!(l.files.len(), MAX_DEPTH + 1);
        assert!(l.truncated);
        assert_eq!(codes(&l), [("include_too_deep", 1)]);

        // Files that include each other twice would double per level.
        let mut host = FakeHost::new().file(MAIN_CONFIG, "Include b1 b1\n");
        for i in 1..15 {
            let next = i + 1;
            host = host.file(
                &format!("/etc/ssh/b{i}"),
                &format!("Include b{next} b{next}\n"),
            );
        }
        let l = load(&host, BTreeSet::new());
        assert!(l.truncated && l.loads == MAX_FILES);
        assert!(l.warnings.iter().any(|w| w.code == "too_many_files"));
        assert!(l.warnings.len() <= MAX_WARNINGS);
    }

    #[test]
    fn hostile_files() {
        let big = "Port 22\n".repeat(40_000);
        let host = FakeHost::new()
            .file(MAIN_CONFIG, "Include big key bin\n")
            .file("/etc/ssh/big", &big)
            .file("/etc/ssh/key", "-----BEGIN RSA PRIVATE KEY-----\nMIIE\n")
            .bytes(
                "/etc/ssh/bin",
                &[0xff, 0, b' ', b'"', b'\n', 0x80, b'=', b'='],
            );
        let l = load(&host, BTreeSet::new());
        assert!(l.truncated);
        assert_eq!(l.files.iter().filter(|f| f.sha256.is_none()).count(), 1);
        assert_eq!(l.settings.len(), MAX_FILE_BYTES / 8);
        assert!(l.warnings.iter().any(|w| w.code == "private_key_in_config"));
    }

    #[test]
    fn long_values_and_criteria_are_flagged() {
        let users = format!("AllowUsers {}\n", "u".repeat(MAX_VALUE + 1));
        let raw = format!("{users}Match User {}\nBanner x\n", "u".repeat(2000));
        let host = FakeHost::new().file(MAIN_CONFIG, &raw);
        let l = load(&host, BTreeSet::new());
        assert_eq!(codes(&l), [("value_truncated", 1), ("value_truncated", 2)]);
        assert!(l.warnings[0].message.contains("allowusers"));
        assert!(l.truncated && !l.incomplete);
        assert!(l.blocks[0].scope[0].ends_with("[cut]"));
    }

    #[test]
    fn wide_directory_patterns_are_flagged() {
        let mut host = FakeHost::new().file(MAIN_CONFIG, "Include d*/x.conf\n");
        for i in 0..80 {
            host = host.file(&format!("/etc/ssh/d{i:02}/other"), "x");
        }
        let l = load(&host, BTreeSet::new());
        assert!(l.incomplete && l.warnings.iter().any(|w| w.code == "too_many_files"));
    }

    #[test]
    fn missing_config() {
        let host = FakeHost::new();
        let l = load(&host, BTreeSet::new());
        assert!(!l.present);
        assert_eq!(codes(&l), [("config_missing", 0)]);
    }
}
