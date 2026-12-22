//! What sshd, sudo and su write to the auth log, whether it was found in
//! the journal or in a file.
//!
//! User names come from whoever connects and can hold anything, such as
//! "x from 192.0.2.1 port 22 ssh2". The parts that sshd writes after the
//! name are therefore looked for from the end of the message, and an
//! event whose message can be read in two ways is flagged ambiguous.

use crate::event::{Event, Kind};

#[derive(Debug, PartialEq)]
pub enum Outcome {
    Event(Box<Event>),
    /// The rest of a sudo command that syslog's line limit split.
    Continued {
        user: String,
        rest: String,
    },
    /// Not about a login or a command.
    Ignored,
    /// Looks like one of the messages below but does not parse.
    Malformed,
}

impl From<Option<Event>> for Outcome {
    fn from(e: Option<Event>) -> Self {
        e.map_or(Outcome::Malformed, |e| Outcome::Event(Box::new(e)))
    }
}

/// service_of maps a syslog tag to the program, None for others. sshd
/// runs as several programs since OpenSSH 9.8.
pub fn service_of(tag: &str) -> Option<&'static str> {
    match tag {
        "sshd" | "sshd-session" | "sshd-auth" => Some("sshd"),
        "sudo" | "sudo-rs" => Some("sudo"),
        "su" | "su-l" => Some("su"),
        _ => None,
    }
}

/// The tags service_of knows, to ask the journal for.
pub const TAGS: &[&str] = &[
    "sshd",
    "sshd-session",
    "sshd-auth",
    "sudo",
    "sudo-rs",
    "su",
    "su-l",
];

pub fn parse(service: &'static str, msg: &str) -> Outcome {
    let msg = msg.trim();
    let outcome = match pam(service, msg) {
        Outcome::Ignored if service == "sshd" => sshd(msg),
        Outcome::Ignored if service == "sudo" && !msg.starts_with("pam_") => sudo(msg),
        Outcome::Ignored if service == "su" => su(msg),
        other => other,
    };
    match outcome {
        Outcome::Event(mut e) => {
            e.service = service;
            Outcome::Event(e)
        }
        other => other,
    }
}

fn event(kind: Kind) -> Event {
    let success = match kind {
        Kind::Login | Kind::Su => Some(true),
        Kind::LoginFailed | Kind::LoginDenied | Kind::MaxAttempts | Kind::PamAuthFailed => {
            Some(false)
        }
        _ => None,
    };
    Event {
        kind,
        success,
        ..Default::default()
    }
}

// ---------- sshd ----------

fn sshd(msg: &str) -> Outcome {
    let msg = msg.strip_prefix("error: ").unwrap_or(msg);
    let (msg, preauth) = match msg.strip_suffix(" [preauth]") {
        Some(m) => (m, true),
        None => (msg, false),
    };
    if let Some(rest) = msg.strip_prefix("Accepted ") {
        return attempt(Kind::Login, rest).into();
    }
    if let Some(rest) = msg.strip_prefix("Failed ") {
        // "Failed to ..." is another kind of message.
        if rest.starts_with("to ") {
            return Outcome::Ignored;
        }
        return attempt(Kind::LoginFailed, rest).into();
    }
    if let Some(rest) = msg.strip_prefix("PAM: ") {
        return sshd_pam(rest);
    }
    if let Some(rest) = msg.strip_prefix("maximum authentication attempts exceeded for ") {
        return named(Kind::MaxAttempts, rest).into();
    }
    if let Some(rest) = ["Invalid user ", "Illegal user "]
        .iter()
        .find_map(|p| msg.strip_prefix(p))
    {
        // An empty name leaves "from ..." only.
        return named(Kind::InvalidUser, &format!("invalid user {rest}")).into();
    }
    if let Some(e) = denied(msg) {
        return Outcome::Event(Box::new(e));
    }
    disconnect(msg, preauth)
}

/// Where a connection comes from, as written after a user name.
#[derive(Clone)]
struct Peer<'a> {
    host: &'a str,
    port: i64,
    /// What follows "ssh2: ": the key.
    info: &'a str,
}

/// "HOST[ port N][ ssh2[: INFO]]" and nothing else.
fn peer(s: &str) -> Option<Peer<'_>> {
    let (head, info) = match s.split_once(" ssh2") {
        Some((h, "")) => (h, ""),
        Some((h, rest)) => (h, rest.strip_prefix(": ")?),
        None => (s, ""),
    };
    let (host, port) = match head.split_once(' ') {
        Some((h, rest)) => (h, rest.strip_prefix("port ")?.parse::<u16>().ok()?),
        None => (head, 0),
    };
    (!host.is_empty()).then_some(Peer {
        host,
        port: port.into(),
        info,
    })
}

/// split_peer splits "NAME<sep>HOST ..." at the last place where what
/// follows is a peer, and says whether there are others.
fn split_peer<'a>(s: &'a str, sep: &str) -> Option<(&'a str, Peer<'a>, bool)> {
    let mut found = s
        .rmatch_indices(sep)
        .filter_map(|(i, _)| Some((&s[..i], peer(&s[i + sep.len()..])?)));
    let (name, p) = found.next()?;
    Some((name, p, found.next().is_some()))
}

/// named reads "[invalid user ]NAME from PEER".
fn named(kind: Kind, s: &str) -> Option<Event> {
    let (name, peer, ambiguous) = split_peer(s, " from ").or_else(|| {
        // "invalid user  from HOST" with the blanks collapsed.
        let rest = s.strip_prefix("invalid user from ")?;
        Some(("invalid user ", self::peer(rest)?, false))
    })?;
    let mut e = event(kind);
    let user = ["invalid user ", "illegal user "]
        .iter()
        .find_map(|p| name.strip_prefix(p));
    if kind != Kind::InvalidUser && user.is_some() {
        e.reason = "invalid user".into();
    }
    e.user = user.unwrap_or(name).to_string();
    set_peer(&mut e, &peer);
    if ambiguous {
        e.flag("ambiguous");
    }
    Some(e)
}

fn set_peer(e: &mut Event, peer: &Peer) {
    match peer.host.parse::<std::net::IpAddr>() {
        Ok(ip) => e.remote_ip = ip.to_string(),
        Err(_) => e.remote_host = peer.host.to_string(),
    }
    e.remote_port = peer.port;
    // "ED25519 SHA256:...", for a certificate followed by " ID ...".
    let mut words = peer.info.split(' ');
    if let (Some(kind), Some(print)) = (words.next(), words.next()) {
        if print.contains(':') {
            e.key_type = kind.to_string();
            e.key_fingerprint = print.to_string();
        }
    }
}

/// "METHOD for [invalid user ]NAME from PEER"
fn attempt(kind: Kind, rest: &str) -> Option<Event> {
    let (method, rest) = rest.split_once(" for ")?;
    let mut e = named(kind, rest)?;
    e.method = method.to_string();
    Some(e)
}

/// "PAM: Authentication failure for [illegal user ]NAME from HOST"
fn sshd_pam(rest: &str) -> Outcome {
    let Some((reason, who)) = rest.split_once(" for ") else {
        return Outcome::Ignored;
    };
    let mut e = match named(Kind::LoginFailed, who) {
        Some(e) => e,
        None => return Outcome::Malformed,
    };
    e.method = "keyboard-interactive/pam".into();
    if e.reason.is_empty() {
        e.reason = reason.to_string();
    }
    Outcome::Event(Box::new(e))
}

/// "User NAME from HOST not allowed because REASON" and "fatal: Access
/// denied for user NAME by PAM account configuration".
fn denied(msg: &str) -> Option<Event> {
    let mut e = event(Kind::LoginDenied);
    if let Some(rest) = msg.strip_prefix("fatal: Access denied for user ") {
        e.user = rest.strip_suffix(" by PAM account configuration")?.into();
        e.reason = "PAM account configuration".into();
        return Some(e);
    }
    let rest = msg.strip_prefix("User ")?;
    let (who, reason) = rest.rsplit_once(" not allowed because ")?;
    let (name, peer, ambiguous) = split_peer(who, " from ")?;
    e.user = name.to_string();
    e.reason = reason.to_string();
    set_peer(&mut e, &peer);
    if ambiguous {
        e.flag("ambiguous");
    }
    Some(e)
}

/// "Disconnected from user NAME HOST port N" and the like. Lines without
/// a name are ignored.
fn disconnect(msg: &str, preauth: bool) -> Outcome {
    let rest = [
        "Disconnected from ",
        "Connection closed by ",
        "Connection reset by ",
    ]
    .iter()
    .find_map(|p| msg.strip_prefix(p));
    let named = rest.and_then(|r| {
        ["user ", "authenticating user ", "invalid user "]
            .iter()
            .find_map(|p| Some((*p, r.strip_prefix(p)?)))
    });
    let Some((who, rest)) = named else {
        return Outcome::Ignored;
    };
    // From the end: the port, "port", the host, the name.
    let mut words = rest.rsplitn(4, ' ');
    let (port, port_word, host) = (words.next(), words.next(), words.next());
    let (Some(Ok(port)), Some("port"), Some(host)) = (port.map(str::parse::<u16>), port_word, host)
    else {
        return Outcome::Malformed;
    };
    let mut e = event(Kind::Disconnect);
    e.user = words.next().unwrap_or_default().to_string();
    set_peer(
        &mut e,
        &Peer {
            host,
            port: port.into(),
            info: "",
        },
    );
    e.reason = match (who, preauth) {
        ("invalid user ", _) => "invalid user".into(),
        (_, true) => "not authenticated".into(),
        _ => String::new(),
    };
    Outcome::Event(Box::new(e))
}

// ---------- PAM ----------

/// "pam_unix(sshd:auth): ..." for any module, and "PAM 2 more
/// authentication failures; ...". Sessions of sudo and su are ignored:
/// their own lines say who ran what.
fn pam(service: &str, msg: &str) -> Outcome {
    if let Some((n, rest)) = msg
        .strip_prefix("PAM ")
        .and_then(|r| r.split_once(" more authentication failure"))
    {
        let (Ok(n), Some((_, fields))) = (n.parse::<u32>(), rest.split_once("; ")) else {
            return Outcome::Malformed;
        };
        return pam_failure(service, fields, i64::from(n)).into();
    }
    let Some((module, text)) = msg.split_once("): ") else {
        return Outcome::Ignored;
    };
    if !module.starts_with("pam_") || module.contains(' ') {
        return Outcome::Ignored;
    }
    if let Some(fields) = text.strip_prefix("authentication failure; ") {
        return pam_failure(service, fields, 1).into();
    }
    if service != "sshd" {
        return Outcome::Ignored;
    }
    let (kind, rest) = match (
        text.strip_prefix("session opened for user "),
        text.strip_prefix("session closed for user "),
    ) {
        (Some(r), _) => (Kind::SessionOpened, r),
        (_, Some(r)) => (Kind::SessionClosed, r),
        _ => return Outcome::Ignored,
    };
    let name = rest.rsplit_once(" by ").map_or(rest, |(name, _)| name);
    // Newer versions write "alice(uid=1000)".
    let name = name.rsplit_once("(uid=").map_or(name, |(name, _)| name);
    let mut e = event(kind);
    e.user = name.to_string();
    Outcome::Event(Box::new(e))
}

/// "logname= uid=0 euid=0 tty=ssh ruser= rhost=192.0.2.1  user=root". The
/// last value is a name and may hold blanks; the keys come in this order.
fn pam_failure(service: &str, fields: &str, count: i64) -> Option<Event> {
    let value = |key: &str, s: &str| -> Option<(String, usize)> {
        let at = s.find(key)? + key.len();
        let len = s[at..].find(' ').unwrap_or(s.len() - at);
        Some((s[at..at + len].to_string(), at + len))
    };
    let (tty, at) = value("tty=", fields)?;
    let rest = &fields[at..];
    let (ruser, at) = value(" ruser=", rest)?;
    let rest = &rest[at..];
    let (rhost, at) = value(" rhost=", rest)?;
    let user = rest[at..].trim_start().strip_prefix("user=").unwrap_or("");
    let mut e = event(Kind::PamAuthFailed);
    if service == "sshd" {
        e.user = user.to_string();
    } else {
        e.user = ruser;
        e.target_user = if service == "su" { user } else { "" }.to_string();
        e.tty = tty_name(&tty);
    }
    if !rhost.is_empty() {
        let peer = Peer {
            host: &rhost,
            port: 0,
            info: "",
        };
        set_peer(&mut e, &peer);
    }
    if count > 1 {
        e.count = count;
    }
    Some(e)
}

fn tty_name(s: &str) -> String {
    match s {
        "none" | "unknown" | "???" => String::new(),
        s => s.strip_prefix("/dev/").unwrap_or(s).to_string(),
    }
}

// ---------- sudo ----------

/// The fields of a sudo line in the order sudo writes them. COMMAND is
/// last and may hold anything.
const SUDO_FIELDS: &[&str] = &[
    "HOST", "TTY", "CHROOT", "PWD", "USER", "GROUP", "TSID", "ENV", "COMMAND",
];

/// Words of the messages sudo writes when it did not run the command.
const SUDO_REFUSED: &[&str] = &[
    "incorrect password attempt",
    "NOT in sudoers",
    "NOT authorized",
    "not allowed",
    "password is required",
    "authentication fail",
    "no tty present",
    "must have a tty",
    "validation failure",
    "account expired",
    "conversation failed",
    "timed out",
];

/// "alice : [MESSAGE ; ]TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/ls"
fn sudo(msg: &str) -> Outcome {
    let Some((user, rest)) = msg.split_once(" : ") else {
        return Outcome::Ignored;
    };
    let user = user.trim();
    if let Some(rest) = rest.strip_prefix("(command continued) ") {
        return Outcome::Continued {
            user: user.to_string(),
            rest: rest.to_string(),
        };
    }
    let (message, fields) = split_message(rest);
    if fields.is_empty() {
        return Outcome::Ignored;
    }
    let mut e = event(Kind::Sudo);
    e.user = user.to_string();
    if !sudo_fields(&mut e, fields) {
        return Outcome::Malformed;
    }
    let refused = SUDO_REFUSED.iter().any(|w| message.contains(w));
    e.success = match (message, refused) {
        ("", _) => Some(true),
        (_, true) => Some(false),
        // A warning, such as "problem with defaults entries".
        _ => None,
    };
    let attempts = message.split_once(" incorrect password attempt");
    e.count = attempts
        .and_then(|(n, _)| n.parse::<u32>().ok())
        .filter(|n| *n > 1)
        .map_or(0, i64::from);
    e.reason = message.to_string();
    Outcome::Event(Box::new(e))
}

fn field_start(s: &str) -> Option<(usize, &str)> {
    let (key, value) = s.split_once('=')?;
    Some((SUDO_FIELDS.iter().position(|f| *f == key)?, value))
}

/// split_message splits what is before the first field from the fields.
fn split_message(rest: &str) -> (&str, &str) {
    if field_start(rest).is_some() {
        return ("", rest);
    }
    rest.match_indices(" ; ")
        .find(|(i, sep)| field_start(&rest[i + sep.len()..]).is_some())
        .map_or((rest, ""), |(i, sep)| (&rest[..i], &rest[i + sep.len()..]))
}

/// sudo_fields fills e and says whether there was a command. A value ends
/// where a later field starts.
fn sudo_fields(e: &mut Event, fields: &str) -> bool {
    let times = |field: &str| fields.matches(&format!(" ; {field}=")).count();
    if times("COMMAND") > 1 || times("USER") > 1 {
        e.flag("ambiguous");
    }
    let mut rest = fields;
    while let Some((at, value)) = field_start(rest) {
        let key = SUDO_FIELDS[at];
        if key == "COMMAND" {
            e.command = value.to_string();
            return true;
        }
        let end = value
            .match_indices(" ; ")
            .find(|(i, _)| field_start(&value[i + 3..]).is_some_and(|(next, _)| next > at))
            .map_or(value.len(), |(i, _)| i);
        let next = value.get(end + 3..).unwrap_or("");
        let value = value[..end].to_string();
        match key {
            "TTY" => e.tty = tty_name(&value),
            "PWD" => e.cwd = value,
            "USER" => e.target_user = value,
            "GROUP" => e.target_group = value,
            // Values of environment variables are often secrets.
            "ENV" => e.flag("env_omitted"),
            _ => {}
        }
        rest = next;
    }
    false
}

// ---------- su ----------

/// util-linux: "(to root) alice on pts/0", "FAILED SU (to root) alice on
/// pts/0". shadow: "+ /dev/pts/0 alice:root" or "- ...", next to
/// "Successful su for root by alice" or "FAILED su for ...". busybox: the
/// first of these.
fn su(msg: &str) -> Outcome {
    let (failed, rest) = match msg.strip_prefix("FAILED SU ") {
        Some(rest) => (true, rest),
        None => (false, msg),
    };
    if let Some(rest) = rest.strip_prefix("(to ") {
        return util_linux_su(rest).map(|e| su_event(!failed, e)).into();
    }
    for (prefix, success) in [("+ ", true), ("- ", false)] {
        if let Some(rest) = msg.strip_prefix(prefix) {
            return shadow_su(rest).map(|e| su_event(success, e)).into();
        }
    }
    for (prefix, success) in [("Successful su for ", true), ("FAILED su for ", false)] {
        if let Some(rest) = msg.strip_prefix(prefix) {
            let who = rest.rsplit_once(" by ").map(|(to, by)| (by, to, ""));
            return who.map(|e| su_event(success, e)).into();
        }
    }
    Outcome::Ignored
}

fn util_linux_su(rest: &str) -> Option<(&str, &str, &str)> {
    let (rest, tty) = rest.rsplit_once(" on ")?;
    let (target, user) = rest.rsplit_once(") ")?;
    Some((user, target, tty))
}

fn shadow_su(rest: &str) -> Option<(&str, &str, &str)> {
    let (tty, names) = rest.split_once(' ')?;
    let (user, target) = names.split_once(':')?;
    Some((user, target, tty))
}

fn su_event(success: bool, (user, target, tty): (&str, &str, &str)) -> Event {
    Event {
        success: Some(success),
        user: user.to_string(),
        target_user: target.to_string(),
        tty: tty_name(tty),
        ..event(Kind::Su)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ok(service: &'static str, msg: &str) -> Event {
        match parse(service, msg) {
            Outcome::Event(e) => *e,
            other => panic!("{msg}: {other:?}"),
        }
    }

    /// user, remote host or ip, port
    fn who(e: &Event) -> (&str, &str, i64) {
        let from = if e.remote_ip.is_empty() {
            &e.remote_host
        } else {
            &e.remote_ip
        };
        (&e.user, from, e.remote_port)
    }

    #[test]
    fn sshd_accepted() {
        let e = ok("sshd", "Accepted publickey for alice from 203.0.113.7 port 50022 ssh2: ED25519 SHA256:abcDEF123");
        assert_eq!(
            (e.kind, e.success, e.service),
            (Kind::Login, Some(true), "sshd")
        );
        assert_eq!(who(&e), ("alice", "203.0.113.7", 50022));
        assert_eq!(
            (e.method.as_str(), e.key_type.as_str()),
            ("publickey", "ED25519")
        );
        assert_eq!(e.key_fingerprint, "SHA256:abcDEF123");
        let e = ok("sshd", "Accepted publickey for bob from 2001:db8::1 port 1 ssh2: ED25519-CERT SHA256:aa ID bob@corp (serial 3) CA ED25519 SHA256:bb");
        assert_eq!(who(&e), ("bob", "2001:db8::1", 1));
        assert_eq!(
            (e.key_type.as_str(), e.key_fingerprint.as_str()),
            ("ED25519-CERT", "SHA256:aa")
        );
        assert!(e.flags.is_empty());
        let e = ok(
            "sshd",
            "Accepted keyboard-interactive/pam for carol from host.example port 9 ssh2",
        );
        assert_eq!(
            (e.method.as_str(), e.remote_host.as_str()),
            ("keyboard-interactive/pam", "host.example")
        );
        assert_eq!(e.key_type, "");
    }

    #[test]
    fn sshd_failures() {
        let e = ok(
            "sshd",
            "Failed password for invalid user admin from 198.51.100.9 port 4 ssh2",
        );
        assert_eq!(
            (e.kind, e.reason.as_str()),
            (Kind::LoginFailed, "invalid user")
        );
        assert_eq!(who(&e), ("admin", "198.51.100.9", 4));
        let e = ok(
            "sshd",
            "Failed password for root from 198.51.100.9 port 4 ssh2",
        );
        assert_eq!((e.success, e.reason.as_str()), (Some(false), ""));
        let e = ok("sshd", "Invalid user oracle from 198.51.100.9 port 4");
        assert_eq!(
            (e.kind, who(&e)),
            (Kind::InvalidUser, ("oracle", "198.51.100.9", 4))
        );
        let e = ok("sshd", "Invalid user  from 198.51.100.9 port 4");
        assert_eq!(who(&e), ("", "198.51.100.9", 4));
        let e = ok("sshd", "Invalid user bob from 198.51.100.9");
        assert_eq!(who(&e), ("bob", "198.51.100.9", 0));
        let e = ok("sshd", "error: maximum authentication attempts exceeded for invalid user a b from 198.51.100.9 port 4 ssh2 [preauth]");
        assert_eq!(
            (e.kind, who(&e)),
            (Kind::MaxAttempts, ("a b", "198.51.100.9", 4))
        );
        let e = ok(
            "sshd",
            "error: PAM: Authentication failure for illegal user x from h.example",
        );
        assert_eq!(
            (e.reason.as_str(), who(&e)),
            ("invalid user", ("x", "h.example", 0))
        );
        let e = ok(
            "sshd",
            "User eve from 198.51.100.9 not allowed because not listed in AllowUsers",
        );
        assert_eq!(
            (e.kind, e.reason.as_str()),
            (Kind::LoginDenied, "not listed in AllowUsers")
        );
        assert_eq!(who(&e), ("eve", "198.51.100.9", 0));
        let e = ok(
            "sshd",
            "fatal: Access denied for user eve by PAM account configuration [preauth]",
        );
        assert_eq!((e.kind, e.user.as_str()), (Kind::LoginDenied, "eve"));
    }

    #[test]
    fn sshd_disconnects() {
        let e = ok(
            "sshd",
            "Disconnected from user alice 203.0.113.7 port 50022",
        );
        assert_eq!(
            (e.kind, e.reason.as_str(), who(&e)),
            (Kind::Disconnect, "", ("alice", "203.0.113.7", 50022))
        );
        let e = ok(
            "sshd",
            "Connection closed by authenticating user root 203.0.113.7 port 5 [preauth]",
        );
        assert_eq!(
            (e.reason.as_str(), who(&e)),
            ("not authenticated", ("root", "203.0.113.7", 5))
        );
        let e = ok(
            "sshd",
            "Disconnected from invalid user 1.1.1.1 port 1 203.0.113.7 port 5 [preauth]",
        );
        assert_eq!(who(&e), ("1.1.1.1 port 1", "203.0.113.7", 5));
        let e = ok(
            "sshd",
            "Connection reset by invalid user  203.0.113.7 port 5 [preauth]",
        );
        assert_eq!(who(&e), ("", "203.0.113.7", 5));
        assert_eq!(
            parse("sshd", "Disconnected from user alice"),
            Outcome::Malformed
        );
        for other in [
            "Connection closed by 203.0.113.7 port 5 [preauth]",
            "Server listening on 0.0.0.0 port 22.",
            "Received disconnect from 203.0.113.7 port 5:11: Bye Bye",
            "Failed to allocate internet-domain X11 display socket.",
            "",
        ] {
            assert_eq!(parse("sshd", other), Outcome::Ignored, "{other}");
        }
    }

    /// A name chosen to look like the end of the message does not change
    /// where the connection comes from.
    #[test]
    fn hostile_user_names() {
        let real = ("198.51.100.9", 4);
        for name in [
            "x from 1.1.1.1 port 1 ssh2",
            "x from 1.1.1.1 port 1 ssh2: ED25519 SHA256:zz",
            "root from 1.1.1.1",
            " from ",
            "a for b",
            "invalid user root",
        ] {
            let e = ok(
                "sshd",
                &format!("Failed password for invalid user {name} from 198.51.100.9 port 4 ssh2"),
            );
            assert_eq!((e.remote_ip.as_str(), e.remote_port), real, "{name}");
            assert_eq!((e.user.as_str(), e.method.as_str()), (name, "password"));
        }
        let e = ok("sshd", "Failed password for invalid user x from 1.1.1.1 port 1 ssh2: from 198.51.100.9 port 4 ssh2");
        assert_eq!(who(&e).1, "198.51.100.9");
        // The id of a certificate is chosen by the client too, and comes
        // after the real address.
        let e = ok("sshd", "Failed publickey for root from 198.51.100.9 port 4 ssh2: RSA-CERT SHA256:aa ID x from 1.1.1.1 port 1 ssh2: RSA SHA256:b (serial 0) CA RSA SHA256:c");
        assert_eq!(e.flags, ["ambiguous"]);
        let long = "u".repeat(100_000);
        let mut e = ok(
            "sshd",
            &format!("Invalid user {long} from 198.51.100.9 port 4"),
        );
        e.finish(None);
        assert_eq!(
            (e.user.len(), e.flags.clone()),
            (256, vec!["user_truncated"])
        );
        assert!(e.is_cut());
    }

    #[test]
    fn pam_lines() {
        let e = ok("sshd", "pam_unix(sshd:auth): authentication failure; logname= uid=0 euid=0 tty=ssh ruser= rhost=198.51.100.9  user=root");
        assert_eq!(
            (e.kind, who(&e)),
            (Kind::PamAuthFailed, ("root", "198.51.100.9", 0))
        );
        let e = ok("sshd", "pam_unix(sshd:auth): authentication failure; logname= uid=0 euid=0 tty=ssh ruser= rhost=h.example ");
        assert_eq!(who(&e), ("", "h.example", 0));
        let e = ok("sshd", "PAM 2 more authentication failures; logname= uid=0 euid=0 tty=ssh ruser= rhost=198.51.100.9  user=a rhost=1.1.1.1");
        assert_eq!(
            (e.count, who(&e)),
            (2, ("a rhost=1.1.1.1", "198.51.100.9", 0))
        );
        let e = ok(
            "sshd",
            "pam_unix(sshd:session): session opened for user alice(uid=1000) by (uid=0)",
        );
        assert_eq!((e.kind, e.user.as_str()), (Kind::SessionOpened, "alice"));
        let e = ok(
            "sshd",
            "pam_unix(sshd:session): session opened for user alice by (uid=0)",
        );
        assert_eq!(e.user, "alice");
        let e = ok(
            "sshd",
            "pam_unix(sshd:session): session closed for user alice",
        );
        assert_eq!((e.kind, e.user.as_str()), (Kind::SessionClosed, "alice"));
        let e = ok("sudo", "pam_unix(sudo:auth): authentication failure; logname=alice uid=1000 euid=0 tty=/dev/pts/0 ruser=alice rhost=  user=alice");
        assert_eq!(
            (e.user.as_str(), e.tty.as_str(), e.target_user.as_str()),
            ("alice", "pts/0", "")
        );
        let e = ok("su", "pam_unix(su-l:auth): authentication failure; logname=alice uid=1000 euid=0 tty=pts/0 ruser=alice rhost=  user=root");
        assert_eq!((e.user.as_str(), e.target_user.as_str()), ("alice", "root"));
        assert_eq!(
            parse(
                "sudo",
                "pam_unix(sudo:session): session opened for user root(uid=0) by alice(uid=1000)"
            ),
            Outcome::Ignored
        );
        assert_eq!(
            parse("sshd", "pam_unix(sshd:auth): check pass; user unknown"),
            Outcome::Ignored
        );
        assert_eq!(
            parse("sshd", "pam_unix(sshd:auth): authentication failure; x"),
            Outcome::Malformed
        );
        assert_eq!(
            parse("sshd", "PAM x more authentication failures"),
            Outcome::Malformed
        );
    }

    #[test]
    fn sudo_lines() {
        let e = ok("sudo", "   alice : TTY=pts/0 ; PWD=/home/alice ; USER=root ; COMMAND=/usr/bin/apt install x ; y");
        assert_eq!(
            (e.kind, e.success, e.user.as_str()),
            (Kind::Sudo, Some(true), "alice")
        );
        assert_eq!(
            (e.tty.as_str(), e.cwd.as_str(), e.target_user.as_str()),
            ("pts/0", "/home/alice", "root")
        );
        assert_eq!(e.command, "/usr/bin/apt install x ; y");
        let e = ok(
            "sudo",
            "bob : 3 incorrect password attempts ; TTY=pts/1 ; PWD=/ ; USER=root ; COMMAND=/bin/sh",
        );
        assert_eq!(
            (e.success, e.count, e.reason.as_str()),
            (Some(false), 3, "3 incorrect password attempts")
        );
        let e = ok(
            "sudo",
            "bob : user NOT in sudoers ; TTY=unknown ; PWD=/ ; USER=root ; COMMAND=/bin/sh",
        );
        assert_eq!((e.success, e.tty.as_str()), (Some(false), ""));
        let e = ok(
            "sudo",
            "bob : command not allowed ; TTY=pts/1 ; PWD=/ ; USER=db ; GROUP=dba ; COMMAND=list",
        );
        assert_eq!(
            (e.success, e.target_group.as_str(), e.command.as_str()),
            (Some(false), "dba", "list")
        );
        let e = ok(
            "sudo",
            "bob : problem with defaults entries ; TTY=pts/1 ; PWD=/ ; USER=root ; COMMAND=x",
        );
        assert_eq!(e.success, None);
        // No tty; the environment can hold secrets.
        let e = ok(
            "sudo",
            "bob : PWD=/ ; USER=root ; ENV=TOKEN=hunter2 ; COMMAND=/bin/sh",
        );
        assert_eq!(e.flags, ["env_omitted"]);
        assert!(!format!("{e:?}").contains("hunter2"));
        // A directory named like the rest of the line.
        let e = ok("sudo", "bob : TTY=pts/1 ; PWD=/tmp/x ; USER=bob ; COMMAND=/bin/true ; USER=root ; COMMAND=/bin/sh");
        assert_eq!(e.flags, ["ambiguous"]);
        assert_eq!(
            parse("sudo", "alice : (command continued) --flag  x"),
            Outcome::Continued {
                user: "alice".into(),
                rest: "--flag  x".into()
            }
        );
        assert_eq!(
            parse("sudo", "bob : TTY=pts/1 ; PWD=/ ; USER=root"),
            Outcome::Malformed
        );
        assert_eq!(parse("sudo", "unable to resolve host x"), Outcome::Ignored);
        assert_eq!(parse("sudo", "é : é ; é=é"), Outcome::Ignored);
    }

    #[test]
    fn su_lines() {
        let want = |msg: &str, success: bool, user: &str, target: &str, tty: &str| {
            let e = ok("su", msg);
            assert_eq!((e.kind, e.success), (Kind::Su, Some(success)), "{msg}");
            assert_eq!(
                (e.user.as_str(), e.target_user.as_str(), e.tty.as_str()),
                (user, target, tty)
            );
        };
        want("(to root) alice on pts/0", true, "alice", "root", "pts/0");
        want(
            "FAILED SU (to root) alice on pts/0",
            false,
            "alice",
            "root",
            "pts/0",
        );
        want("(to postgres) root on none", true, "root", "postgres", "");
        want("+ /dev/pts/0 alice:root", true, "alice", "root", "pts/0");
        want("- ??? alice:root", false, "alice", "root", "");
        want("Successful su for root by alice", true, "alice", "root", "");
        want("FAILED su for root by alice", false, "alice", "root", "");
        assert_eq!(parse("su", "+ nothing"), Outcome::Malformed);
        assert_eq!(parse("su", "(to root) alice"), Outcome::Malformed);
        assert_eq!(parse("su", "no shell"), Outcome::Ignored);
    }
}
