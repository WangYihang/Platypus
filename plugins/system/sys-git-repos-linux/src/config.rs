//! The parts of a repository's configuration that are used. An include is
//! not followed.

use crate::item::Remote;
use crate::url::strip;
use std::collections::BTreeMap;

const MAX_REMOTES: usize = 20;

#[derive(Default)]
pub struct Config {
    remotes: BTreeMap<String, Remote>,
    /// Of each branch the remote and the reference there.
    upstreams: BTreeMap<String, (String, String)>,
    /// A header with a credential is sent to a server.
    pub header: bool,
    /// A setting names a program that git starts.
    pub programs: bool,
}

impl Config {
    pub fn parse(text: &str) -> Self {
        let mut out = Config::default();
        let (mut section, mut name) = (String::new(), String::new());
        for line in text.lines().map(str::trim) {
            if let Some(head) = line.strip_prefix('[') {
                (section, name) = heading(head);
            } else if let Some((key, value)) = line.split_once('=') {
                let key = key.trim().to_ascii_lowercase();
                out.set(&section, &name, &key, &unquote(value.trim()));
            }
        }
        out
    }

    fn set(&mut self, section: &str, name: &str, key: &str, value: &str) {
        match (section, key) {
            ("remote", "url" | "pushurl") => {
                let (url, credential) = strip(value);
                let remote = self.remotes.entry(name.to_string()).or_default();
                remote.credential |= credential;
                if key == "url" && remote.url.is_empty() {
                    remote.url = url;
                }
            }
            ("branch", "remote") => self.upstream(name).0 = value.to_string(),
            ("branch", "merge") => self.upstream(name).1 = value.to_string(),
            ("http", "extraheader") => {
                self.header |= value.to_ascii_lowercase().contains("authorization");
            }
            ("core", "fsmonitor") => {
                let builtin = ["", "true", "false", "yes", "no", "on", "off", "1", "0"];
                self.programs |= !builtin.contains(&value);
            }
            ("core", "hookspath" | "sshcommand" | "gitproxy")
            | ("filter", "clean" | "smudge" | "process") => self.programs |= !value.is_empty(),
            _ => {}
        }
    }

    fn upstream(&mut self, branch: &str) -> &mut (String, String) {
        self.upstreams.entry(branch.to_string()).or_default()
    }

    /// upstream_of is how the upstream of a branch is called, and the
    /// reference that has its commit.
    pub fn upstream_of(&self, branch: &str) -> Option<(String, String)> {
        let (remote, merge) = self.upstreams.get(branch)?;
        let name = merge.strip_prefix("refs/heads/")?;
        match remote.as_str() {
            "" => None,
            "." => Some((name.to_string(), merge.clone())),
            _ => {
                let name = format!("{remote}/{name}");
                Some((name.clone(), format!("refs/remotes/{name}")))
            }
        }
    }

    /// remotes are the first ones, and whether there are more.
    pub fn remotes(self) -> (Vec<Remote>, bool) {
        let more = self.remotes.len() > MAX_REMOTES;
        let named = self
            .remotes
            .into_iter()
            .map(|(name, r)| Remote { name, ..r });
        (named.take(MAX_REMOTES).collect(), more)
    }
}

/// heading reads `remote "origin"]` as the section and the name in it.
fn heading(head: &str) -> (String, String) {
    let head = head.rsplit_once(']').map_or(head, |(h, _)| h);
    let (section, name) = head.split_once('"').unwrap_or((head, ""));
    let name = name.trim_end().trim_end_matches('"').replace('\\', "");
    (section.trim().to_ascii_lowercase(), name)
}

/// unquote takes away quotes, escapes and a comment.
fn unquote(value: &str) -> String {
    let mut out = String::new();
    let mut quoted = false;
    let mut chars = value.chars();
    while let Some(c) = chars.next() {
        match c {
            '"' => quoted = !quoted,
            '\\' => out.extend(chars.next()),
            '#' | ';' if !quoted => break,
            c => out.push(c),
        }
    }
    out.trim_end().to_string()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_remotes_and_upstreams() {
        let mut c = Config::parse(
            "[core]\n\tbare = false\n\tfsmonitor = true\n[remote \"origin\"]\n\
             \turl = \"https://ann:pw@h/a.git\" # x\n\tpushurl = git@h:a.git\n\
             [Branch \"fix/a\"]\n\tRemote = origin\n\tmerge = refs/heads/main\n\
             [branch \"b\"]\n\tremote = .\n\tmerge = refs/heads/fix/a\n[branch \"c\"]\n\tremote = origin\n",
        );
        assert!(!c.header && !c.programs);
        let up = |a: &str, b: &str| Some((a.to_string(), b.to_string()));
        assert_eq!(
            c.upstream_of("fix/a"),
            up("origin/main", "refs/remotes/origin/main")
        );
        assert_eq!(c.upstream_of("b"), up("fix/a", "refs/heads/fix/a"));
        assert_eq!((c.upstream_of("c"), c.upstream_of("d")), (None, None));
        c.set(
            "http",
            "https://h/",
            "extraheader",
            "Authorization: basic eA==",
        );
        c.set("core", "", "fsmonitor", ".git/x");
        assert!(c.header && c.programs);
        let (remotes, more) = c.remotes();
        let origin = Remote {
            name: "origin".into(),
            url: "https://h/a.git".into(),
            credential: true,
        };
        assert_eq!((remotes, more), (vec![origin], false));
    }

    #[test]
    fn remotes_are_bounded() {
        let text: String = (0..30)
            .map(|i| format!("[remote \"r{i}\"]\nurl=x\n"))
            .collect();
        let (remotes, more) = Config::parse(&text).remotes();
        assert_eq!((remotes.len(), more), (MAX_REMOTES, true));
    }
}
