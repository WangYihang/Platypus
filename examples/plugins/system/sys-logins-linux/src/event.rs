//! The event the plugin returns.

use crate::text::{clean, digest};
use serde::Serialize;
use std::collections::BTreeSet;

pub const MAX_COMMAND: usize = 4096;
const MAX_NAME: usize = 256;
const MAX_CWD: usize = 1024;

#[derive(Serialize, Debug, Clone, Copy, PartialEq, Default)]
#[serde(rename_all = "snake_case")]
pub enum Kind {
    #[default]
    Login,
    LoginFailed,
    Logout,
    /// A record of utmp: someone is logged in now.
    SessionActive,
    /// sshd: the name is not an account. The attempt's own failure, if
    /// there is one, is another event.
    InvalidUser,
    /// sshd: an account refused by AllowUsers, PAM and the like.
    LoginDenied,
    MaxAttempts,
    Disconnect,
    SessionOpened,
    SessionClosed,
    PamAuthFailed,
    Sudo,
    Su,
    Boot,
    Shutdown,
}

fn is_zero(n: &i64) -> bool {
    *n == 0
}

fn is_false(b: &bool) -> bool {
    !*b
}

/// Absent fields are unknown or do not apply to the kind.
#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Event {
    pub event_key: String,
    pub source: &'static str,
    pub kind: Kind,
    /// Microseconds since 1970.
    pub ts_us: i64,
    /// The year and zone are not in the log and were worked out.
    #[serde(skip_serializing_if = "is_false")]
    pub ts_inferred: bool,
    #[serde(skip_serializing_if = "str::is_empty")]
    pub service: &'static str,
    /// The host name in a line of a text log, which can hold the lines
    /// of other hosts.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub log_host: String,
    /// Who logged in or tried to; for sudo and su, who ran it.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub user: String,
    /// Whether user is in /etc/passwd.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub user_known: Option<bool>,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target_user: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target_group: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub success: Option<bool>,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub remote_host: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub remote_ip: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub remote_port: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub tty: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub pid: i64,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub method: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub key_type: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub key_fingerprint: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cwd: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub command: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub reason: String,
    /// How many times it happened, when the log says so and it is more
    /// than once.
    #[serde(skip_serializing_if = "is_zero")]
    pub count: i64,
    /// user_truncated and the like, ambiguous, env_omitted,
    /// unverified_sender.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub flags: Vec<&'static str>,
}

impl Event {
    pub fn flag(&mut self, flag: &'static str) {
        if !self.flags.contains(&flag) {
            self.flags.push(flag);
        }
    }

    /// add_count adds n more times.
    pub fn add_count(&mut self, n: i64) {
        self.count = self.count.max(1).saturating_add(n);
    }

    /// finish cleans and bounds every text field and looks the user up.
    pub fn finish(&mut self, accounts: Option<&Accounts>) {
        // Before cleaning: a name that is cut matches no account.
        if !self.user.is_empty() {
            self.user_known = accounts.map(|a| a.contains(&self.user));
        }
        let mut cut_flags = Vec::new();
        for (field, max, flag) in [
            (&mut self.user, MAX_NAME, "user_truncated"),
            (&mut self.target_user, MAX_NAME, "target_user_truncated"),
            (&mut self.target_group, MAX_NAME, "target_group_truncated"),
            (&mut self.remote_host, MAX_NAME, "remote_host_truncated"),
            (&mut self.log_host, MAX_NAME, "log_host_truncated"),
            (&mut self.remote_ip, 64, "remote_ip_truncated"),
            (&mut self.tty, 64, "tty_truncated"),
            (&mut self.method, 64, "method_truncated"),
            (&mut self.key_type, 64, "key_type_truncated"),
            (&mut self.key_fingerprint, 128, "key_fingerprint_truncated"),
            (&mut self.cwd, MAX_CWD, "cwd_truncated"),
            (&mut self.command, MAX_COMMAND, "command_truncated"),
            (&mut self.reason, 200, "reason_truncated"),
        ] {
            let (text, cut) = clean(field, max);
            *field = text;
            if cut {
                cut_flags.push(flag);
            }
        }
        cut_flags.into_iter().for_each(|f| self.flag(f));
    }

    /// Nobody was let in: these can be so many that they are read last.
    /// A disconnect has a reason only before a login.
    pub fn is_failed_attempt(&self) -> bool {
        match self.kind {
            Kind::LoginFailed | Kind::InvalidUser | Kind::LoginDenied | Kind::MaxAttempts => true,
            Kind::Disconnect => !self.reason.is_empty(),
            Kind::PamAuthFailed => self.service == "sshd",
            _ => false,
        }
    }

    pub fn is_cut(&self) -> bool {
        self.flags.iter().any(|f| f.ends_with("_truncated"))
    }
}

/// event_key names an event: the same record gives the same key wherever
/// it is found again. ordinal tells identical records of the same second
/// apart.
pub fn event_key(source: &str, record: &[u8], ordinal: usize) -> String {
    digest(&[source.as_bytes(), record, &(ordinal as u64).to_le_bytes()])
}

/// The account names in /etc/passwd.
pub struct Accounts(BTreeSet<String>);

impl Accounts {
    pub fn parse(raw: &str) -> Accounts {
        let name = |line: &str| Some(line.split_once(':')?.0.trim().to_string());
        Accounts(
            raw.lines()
                .filter(|l| !l.starts_with(['#', '+', '-']))
                .filter_map(name)
                .collect(),
        )
    }

    fn contains(&self, name: &str) -> bool {
        self.0.contains(name)
    }
}
