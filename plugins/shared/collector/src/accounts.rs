//! The accounts of the host: /etc/passwd, and the directories in /home of
//! no account in it (users from LDAP and the like).

use crate::host::{read_file, stat_file, Host, HostError};
use crate::text::{clean, LineSet, Warning, MAX_PATH};
use std::collections::{BTreeMap, BTreeSet};

const MAX_HOME_ENTRIES: usize = 10_000;
const MAX_PASSWD: usize = 4 << 20;
pub const MAX_NAME: usize = 256;
/// Leaves room under MAX_PATH for a path below a home, so it is not cut.
const MAX_HOME: usize = 512;
const PASSWD_FILE: &str = "/etc/passwd";
const MAX_ERRORS: usize = 20;

#[derive(Debug, Clone, PartialEq)]
pub struct Account {
    pub user: String,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
    pub home: String,
    pub shell: String,
    pub from_passwd: bool,
}

impl Account {
    pub fn path(&self, rel: &str) -> String {
        format!("{}/{rel}", self.home.trim_end_matches('/'))
    }

    pub fn login_shell(&self) -> bool {
        let name = self.shell.rsplit('/').next().unwrap_or("");
        !matches!(name, "nologin" | "false" | "sync" | "shutdown" | "halt")
    }
}

/// Accounts by name, and warnings about what is not among them. The
/// warnings give line numbers, never what a line holds.
#[derive(Default)]
pub struct Accounts {
    pub by_name: BTreeMap<String, Account>,
    pub notes: Vec<Warning>,
}

pub fn parse_passwd(raw: &str) -> Accounts {
    let mut out = Accounts::default();
    let [mut malformed, mut oversized, mut duplicate, mut nis] =
        std::array::from_fn(|_| LineSet::default());
    for (i, line) in raw.lines().enumerate() {
        let (line, number) = (line.trim(), i + 1);
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        if line.starts_with(['+', '-']) {
            nis.add(number);
            continue;
        }
        let Some(account) = parse_account(line) else {
            malformed.add(number);
            continue;
        };
        if account.user.len() > MAX_NAME
            || account.home.len() > MAX_HOME
            || account.shell.len() > MAX_PATH
        {
            oversized.add(number);
        } else if out.by_name.contains_key(&account.user) {
            duplicate.add(number);
        } else {
            out.by_name.insert(account.user.clone(), account);
        }
    }
    let notes = &mut out.notes;
    malformed.warn(
        "passwd_malformed_lines",
        PASSWD_FILE,
        "lines not used (no name, a home that is not absolute, or under 7 fields)",
        notes,
    );
    oversized.warn(
        "passwd_oversized_fields",
        PASSWD_FILE,
        "accounts not listed, their name, home or shell is too long",
        notes,
    );
    duplicate.warn(
        "passwd_duplicate_accounts",
        PASSWD_FILE,
        "lines not used, an earlier line has the same name",
        notes,
    );
    nis.warn(
        "passwd_nis_entries",
        PASSWD_FILE,
        "NIS entries (+ or -), accounts from NIS are not listed",
        notes,
    );
    out
}

fn parse_account(line: &str) -> Option<Account> {
    let cols: Vec<&str> = line.split(':').collect();
    let [user, _, uid, gid, _, home, shell, ..] = cols[..] else {
        return None;
    };
    if user.is_empty() || !home.starts_with('/') {
        return None;
    }
    Some(Account {
        user: user.to_string(),
        uid: uid.parse().ok(),
        gid: gid.parse().ok(),
        home: home.to_string(),
        shell: shell.to_string(),
        from_passwd: true,
    })
}

pub fn read_accounts(host: &dyn Host, errors: &mut Vec<String>) -> Accounts {
    let raw = stat_file(host, PASSWD_FILE)
        .and_then(|st| read_file(host, PASSWD_FILE, st.size, MAX_PASSWD));
    let raw = match raw {
        Ok((raw, more)) => {
            if more {
                push_error(errors, "/etc/passwd: only the first 4 MiB were read");
            }
            raw
        }
        Err(e) => {
            push_error(errors, &format!("/etc/passwd: {}", e.message()));
            Vec::new()
        }
    };
    let mut accounts = parse_passwd(&String::from_utf8_lossy(&raw));
    add_home_dirs(host, &mut accounts, errors);
    accounts
}

fn add_home_dirs(host: &dyn Host, accounts: &mut Accounts, errors: &mut Vec<String>) {
    let (entries, more) = match host.list("/home", MAX_HOME_ENTRIES) {
        Ok(listed) => listed,
        Err(HostError::NotFound) => return,
        Err(e) => {
            push_error(
                errors,
                &format!(
                    "/home: {}, accounts that are not in /etc/passwd not found",
                    e.message()
                ),
            );
            return;
        }
    };
    if more {
        push_error(
            errors,
            "/home: more than 10000 entries, the rest not searched",
        );
    }
    let known: BTreeSet<String> = accounts
        .by_name
        .values()
        .map(|a| a.home.trim_end_matches('/').to_string())
        .collect();
    for e in entries {
        let home = format!("/home/{}", e.name);
        if known.contains(&home) || !(e.stat.is_dir || links_to_dir(host, &home)) {
            continue;
        }
        if accounts.by_name.contains_key(&e.name) {
            let msg = "not listed: the account of this name has another home";
            let note = Warning::new("home_dir_not_listed", &home, 0, msg);
            accounts.notes.push(note);
            continue;
        }
        let account = Account {
            user: e.name.clone(),
            uid: None,
            gid: None,
            home,
            shell: String::new(),
            from_passwd: false,
        };
        accounts.by_name.insert(e.name, account);
    }
}

/// links_to_dir is for an entry that is not itself a directory: a
/// symlink to one, or to somewhere this plugin may not look, is a home.
fn links_to_dir(host: &dyn Host, path: &str) -> bool {
    match host.stat(path) {
        Ok(st) => st.is_dir,
        Err(e) => e == HostError::OutOfScope,
    }
}

pub fn push_error(errors: &mut Vec<String>, msg: &str) {
    if errors.len() < MAX_ERRORS {
        errors.push(clean(msg, 240));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn passwd_lines_that_are_not_used_are_counted() {
        let raw = "root:x:0:0:root:/root:/bin/bash\n# comment\n\n   \n\
                   sekret1:x:1:1::rel:/bin/sh\nsekret2:x:1\nsekret3\n\
                   ok:x:2:2::/home/ok:/bin/sh\n:x:3:3::/x:/bin/sh\n\
                   +@group::::::\n-bad\nroot:x:0:0::/sekret4:/bin/sh\n+\n";
        let got = parse_passwd(raw);
        assert_eq!(got.by_name.keys().collect::<Vec<_>>(), ["ok", "root"]);
        assert_eq!(got.by_name["root"].home, "/root");
        let codes: Vec<_> = got.notes.iter().map(|w| (w.code, w.line)).collect();
        assert_eq!(
            codes,
            [
                ("passwd_malformed_lines", 5),
                ("passwd_duplicate_accounts", 12),
                ("passwd_nis_entries", 10),
            ]
        );
        let text = format!("{:?}", got.notes);
        assert!(
            text.contains("4 lines not used") && text.contains("line 5-7, 9"),
            "{text}"
        );
        assert!(!text.contains("sekret") && !text.contains("group"));
        assert!(parse_passwd("a:x:1:1::/a:/bin/sh\n#+x\n\n")
            .notes
            .is_empty());

        // Many lines are still one short warning with the full count.
        let many = parse_passwd(&"bad\n\n".repeat(5000)).notes;
        assert_eq!(many.len(), 1);
        assert!(many[0].message.starts_with("5000 lines") && many[0].message.ends_with(", ..."));
        assert!(many[0].message.len() <= 240);
    }
}
