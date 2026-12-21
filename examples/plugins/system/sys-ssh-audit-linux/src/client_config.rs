//! ~/.ssh/config: which hosts a user connects to and how, without the
//! commands and environment values a config can hold.

use crate::text::{split_args, split_keyword, Clean};
use serde::Serialize;
use std::collections::BTreeMap;

/// Keywords whose values are dropped and counted: they hold commands
/// and environment values, a usual place for credentials.
const DROPPED: &[&str] = &[
    "localcommand",
    "proxycommand",
    "remotecommand",
    "sendenv",
    "setenv",
];
const MAX_VALUE: usize = 255;
const MAX_BLOCK_TEXT: usize = 3072;
const MAX_LIST: usize = 32;

#[derive(Serialize, Debug, PartialEq, Default)]
pub struct HostBlock {
    /// "global" (before the first Host or Match), "host" or "match".
    pub block: &'static str,
    /// 1-based line of the Host or Match, 0 for the global block.
    pub line: usize,
    /// Host patterns; empty for global and match.
    pub patterns: Vec<String>,
    pub hostname: Option<String>,
    pub remote_user: Option<String>,
    pub port: Option<String>,
    pub identity_files: Vec<String>,
    pub proxy_jump: Option<String>,
    /// How many times each dropped keyword occurs in the block.
    pub dropped: BTreeMap<&'static str, usize>,
    pub truncated: bool,
}

#[derive(Default, Debug)]
pub struct ClientConfig {
    pub blocks: Vec<HostBlock>,
    /// Settings that are neither reported nor in DROPPED, later values
    /// of a keyword that ssh takes the first of included.
    pub other_settings: usize,
    /// Include lines; the included files are not read.
    pub includes: usize,
    /// Lines ssh refuses: an unclosed quote, no value, or more values
    /// than a reported keyword takes (the first is still reported).
    pub invalid_lines: usize,
}

struct Open {
    block: HostBlock,
    clean: Clean,
}

impl Open {
    fn new(block: &'static str, line: usize, patterns: &[String]) -> Self {
        let mut clean = Clean::new(MAX_BLOCK_TEXT);
        let kept = patterns.iter().take(MAX_LIST);
        let block = HostBlock {
            block,
            line,
            patterns: kept.map(|p| clean.text(p, MAX_VALUE)).collect(),
            truncated: patterns.len() > MAX_LIST,
            ..Default::default()
        };
        Open { block, clean }
    }

    fn close(mut self, out: &mut ClientConfig) {
        self.block.truncated |= self.clean.truncated;
        let set = HostBlock {
            block: "global",
            ..Default::default()
        };
        if self.block != set {
            out.blocks.push(self.block);
        }
    }

    /// set applies one setting; false when it is not reported.
    fn set(&mut self, keyword: &str, value: &str) -> bool {
        let b = &mut self.block;
        let slot = match keyword {
            "hostname" => &mut b.hostname,
            "user" => &mut b.remote_user,
            "port" => &mut b.port,
            "proxyjump" => &mut b.proxy_jump,
            "identityfile" => {
                if b.identity_files.len() < MAX_LIST {
                    b.identity_files.push(self.clean.text(value, MAX_VALUE));
                } else {
                    b.truncated = true;
                }
                return true;
            }
            _ => return false,
        };
        // The first value wins, as in ssh.
        if slot.is_some() {
            return false;
        }
        *slot = Some(self.clean.text(value, MAX_VALUE));
        true
    }
}

pub fn parse_client_config(data: &[u8]) -> ClientConfig {
    let mut out = ClientConfig::default();
    let mut open = Open::new("global", 0, &[]);
    for (i, raw) in data.split(|b| *b == b'\n').enumerate() {
        let line = String::from_utf8_lossy(raw);
        let Some((keyword, rest)) = split_keyword(&line) else {
            continue;
        };
        if let Some(name) = DROPPED.iter().find(|d| **d == keyword) {
            *open.block.dropped.entry(name).or_default() += 1;
            continue;
        }
        let args = match split_args(rest) {
            Some(args) if !args.is_empty() => args,
            _ => {
                out.invalid_lines += 1;
                continue;
            }
        };
        match keyword.as_str() {
            "host" => std::mem::replace(&mut open, Open::new("host", i + 1, &args)).close(&mut out),
            // Match criteria can hold a command (exec), so only the
            // line is reported.
            "match" => std::mem::replace(&mut open, Open::new("match", i + 1, &[])).close(&mut out),
            "include" => out.includes += 1,
            _ if open.set(&keyword, &args[0]) => out.invalid_lines += (args.len() > 1) as usize,
            _ => out.other_settings += 1,
        }
    }
    open.close(&mut out);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hosts_without_secrets() {
        let raw = br#"
User = fallback
Include config.d/*
Host web *.example.com
  HostName 10.0.0.5
  hostname ignored
  User deploy
  Port 2222 2223
  IdentityFile ~/.ssh/id_web
  IdentityFile "~/.ssh/with space"
  ProxyJump bastion:22
  ProxyCommand nc -x user:hunter2@proxy %h %p
  SetEnv TOKEN=hunter2
  SetEnv B=hunter2
  ServerAliveInterval 30
Host "broken
Match exec "curl -H hunter2 x"
  RemoteCommand hunter2
  User m
"#;
        let c = parse_client_config(raw);
        assert_eq!(
            (
                c.blocks.len(),
                c.includes,
                c.other_settings,
                c.invalid_lines
            ),
            (3, 1, 2, 2)
        );
        assert_eq!(c.blocks[0].block, "global");
        assert_eq!(c.blocks[0].remote_user.as_deref(), Some("fallback"));
        let web = &c.blocks[1];
        assert_eq!((web.block, web.line), ("host", 4));
        assert_eq!(web.patterns, ["web", "*.example.com"]);
        assert_eq!(web.hostname.as_deref(), Some("10.0.0.5"));
        assert_eq!(web.port.as_deref(), Some("2222"));
        assert_eq!(web.proxy_jump.as_deref(), Some("bastion:22"));
        assert_eq!(web.identity_files, ["~/.ssh/id_web", "~/.ssh/with space"]);
        assert_eq!(
            web.dropped,
            BTreeMap::from([("proxycommand", 1), ("setenv", 2)])
        );
        assert_eq!(
            (c.blocks[2].block, c.blocks[2].dropped["remotecommand"]),
            ("match", 1)
        );
        assert!(!serde_json::to_string(&c.blocks)
            .unwrap()
            .contains("hunter2"));
    }

    #[test]
    fn hostile_config() {
        assert!(parse_client_config(b"").blocks.is_empty());
        let mut raw = b"Host ".to_vec();
        raw.extend("\\\" ".repeat(50_000).as_bytes());
        raw.extend(b"\nIdentityFile \xff\xfe\n");
        raw.extend("IdentityFile a\n".repeat(100).as_bytes());
        let c = parse_client_config(&raw);
        assert!(c.blocks[0].truncated);
        assert_eq!(c.blocks[0].patterns.len(), MAX_LIST);
        assert_eq!(c.blocks[0].identity_files.len(), MAX_LIST);
        // A private key in place of a config yields nothing of it.
        let c = parse_client_config(b"-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNz\nAAAA==\n");
        assert!(c.blocks.is_empty());
    }
}
