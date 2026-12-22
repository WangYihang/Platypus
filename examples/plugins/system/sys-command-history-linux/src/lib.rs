//! sys-command-history-linux: what users typed into shells and prompts, for
//! the server's inventory. Reading the files is collector::history; which
//! homes there are is here.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

use collector::history::{self, Files, Reading, Request, Response};
use collector::host::Host;
use std::collections::BTreeMap;

const MAX_HOMES: usize = 10_000;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use collector::history::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_history(req: Json<Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&crate::collect(&WasmHost, &req.0))?)
    }
}

fn collect(host: &dyn Host, req: &Request) -> Response {
    let mut notes = Vec::new();
    let passwd = host.read_text("/etc/passwd").unwrap_or_else(|e| {
        notes.push(format!("/etc/passwd: {}", e.message()));
        String::new()
    });
    let files = files(host, &passwd);
    history::collect(host, req, &files, &notes, Reading::Stored)
}

/// files are the ones in the homes of /etc/passwd, /root and /home/*. A home
/// anywhere else cannot be listed, so only the usual names are read there.
fn files(host: &dyn Host, passwd: &str) -> Files {
    let named = |(user, home)| (home, user);
    let mut homes: BTreeMap<String, String> =
        parse_passwd_homes(passwd).into_iter().map(named).collect();
    let mut add = |home: String, user: &str| {
        homes.entry(home).or_insert_with(|| user.to_string());
    };
    add("/root".into(), "root");
    let (found, _) = host.list("/home", MAX_HOMES).unwrap_or_default();
    for e in found
        .iter()
        .filter(|e| e.stat.is_dir && !e.name.starts_with('.'))
    {
        add(format!("/home/{}", e.name), &e.name);
    }
    let mut files = Files::default();
    for (home, user) in &homes {
        files.add_home(host, home, user);
    }
    files
}

// Home fields that mean "no home directory".
const NO_HOME: &[&str] = &["/", "/nonexistent", "/dev/null"];

fn has_login_shell(shell: &str) -> bool {
    let name = shell.trim().rsplit('/').next().unwrap_or("");
    !matches!(name, "nologin" | "false" | "sync" | "shutdown" | "halt")
}

/// parse_passwd_homes returns (user, home) for every account in
/// /etc/passwd with a home directory, wherever it is (#512): service
/// accounts such as postgres (/var/lib/postgresql) or www-data
/// (/var/www) included, as an intruder's commands often end up there.
/// Several accounts can share a home (bin, sys and sync often use
/// /bin): the first one with a login shell names it, else the first.
fn parse_passwd_homes(raw: &str) -> Vec<(String, String)> {
    let mut by_home: BTreeMap<String, (String, bool)> = BTreeMap::new();
    for line in raw.lines() {
        let cols: Vec<&str> = line.split(':').collect();
        if cols.len() < 6 {
            continue;
        }
        let user = cols[0].trim();
        let home = cols[5].trim();
        let home = if home.len() > 1 {
            home.trim_end_matches('/')
        } else {
            home
        };
        if user.is_empty() || !home.starts_with('/') || NO_HOME.contains(&home) {
            continue;
        }
        let login = has_login_shell(cols.get(6).copied().unwrap_or(""));
        match by_home.get(home) {
            Some((_, true)) => continue,
            Some((_, false)) if !login => continue,
            _ => {}
        }
        by_home.insert(home.to_string(), (user.to_string(), login));
    }
    by_home
        .into_iter()
        .map(|(home, (user, _))| (user, home))
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};

    const MANIFEST: &str = include_str!("../plugin.yaml");

    const PASSWD: &str = "root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
bin:x:2:2:bin:/bin:/usr/sbin/nologin
sync:x:4:65534:sync:/bin:/bin/sync
www-data:x:33:33:www-data:/var/www/:/usr/sbin/nologin
nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin
systemd-network:x:998:998:systemd Network Management:/:/usr/sbin/nologin
postgres:x:105:111:PostgreSQL administrator:/var/lib/postgresql:/bin/bash
app:x:1001:1001::/srv/app:
odd:x:1002:1002::relative/home:/bin/sh
alice:x:1000:1000:a:/home/alice:/bin/zsh
";

    #[test]
    fn parse_passwd_homes_keeps_homes_outside_home_and_root() {
        let homes = parse_passwd_homes(PASSWD);
        let want: Vec<(String, String)> = [
            ("bin", "/bin"),
            ("alice", "/home/alice"),
            ("root", "/root"),
            ("app", "/srv/app"),
            ("daemon", "/usr/sbin"),
            ("postgres", "/var/lib/postgresql"),
            ("www-data", "/var/www"),
        ]
        .iter()
        .map(|(u, h)| (u.to_string(), h.to_string()))
        .collect();
        assert_eq!(homes, want);
    }

    #[test]
    fn parse_passwd_homes_prefers_a_login_shell_for_a_shared_home() {
        let raw = "svc:x:10:10::/opt/shared:/usr/sbin/nologin\nops:x:11:11::/opt/shared:/bin/bash\nlate:x:12:12::/opt/shared:/bin/sh\n";
        assert_eq!(
            parse_passwd_homes(raw),
            vec![("ops".to_string(), "/opt/shared".to_string())]
        );
        assert!(has_login_shell(""));
        assert!(has_login_shell("/usr/bin/fish"));
        assert!(!has_login_shell("/bin/false"));
        assert!(!has_login_shell("/sbin/nologin"));
    }

    fn host() -> FakeHost {
        FakeHost::new(|p| allowed(MANIFEST, p)).file("/etc/passwd", PASSWD)
    }

    /// The agent refuses to read what is not in fs.read.
    #[test]
    fn every_file_is_in_the_read_scope() {
        for f in files(&host(), PASSWD).iter() {
            assert!(allowed(MANIFEST, &f.path), "{}", f.path);
        }
        assert!(!allowed(MANIFEST, "/etc/shadow"));
    }

    #[test]
    fn collects_from_homes_anywhere() {
        let host = host()
            .file("/root/.bash_history", "#1700000000\nid\n")
            .file("/home/new/.my_zsh_history", ": 1700000001:0;ls\n")
            .file("/var/lib/postgresql/.psql_history", "select 1;\n")
            .file("/var/lib/postgresql/.other_history", "no\n");
        let page = collect(&host, &Request::default());
        let got: Vec<_> = page
            .entries
            .iter()
            .map(|e| {
                (
                    e.user.as_str(),
                    e.shell.as_str(),
                    e.timestamp_unix,
                    e.command.as_str(),
                )
            })
            .collect();
        let want = [
            ("new", "zsh", 1700000001, "ls"),
            ("root", "bash", 1700000000, "id"),
            ("postgres", "psql", 0, "select 1;"),
        ];
        assert_eq!(got, want);
        assert!(page.done && page.errors.is_empty());
    }

    #[test]
    fn says_that_passwd_is_missing() {
        let host = FakeHost::new(|_| true).file("/root/.bash_history", "id\n");
        let page = collect(&host, &Request::default());
        assert_eq!(page.errors, ["/etc/passwd: no such file"]);
        assert_eq!(page.entries.len(), 1);
    }
}
