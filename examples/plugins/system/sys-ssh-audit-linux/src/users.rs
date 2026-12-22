//! collect_ssh_keys: who can log in with which key, and the state of
//! every ~/.ssh. Paged; see docs/plugins/COLLECTORS.md.
//!
//! A page holds flat items tagged with "kind". Accounts are walked in
//! name order. Each has a fixed part, rebuilt on every page (the user,
//! private keys, known_hosts, ~/.ssh/config, warnings), then its
//! authorized keys files, streamed from a byte offset so a file of any
//! length costs a page only what the page returns.

use crate::client_config::{parse_client_config, ClientConfig, HostBlock};
use crate::derive::{self, Effective};
use crate::host::{read_file, stat_file, Host, HostError, Stat, CHUNK};
use crate::keys::{
    classify_private_key, count_known_hosts, parse_authorized_line, sha256_hex, AuthorizedKey,
    KeyLine, KeyOption, PrivateKeyHead, PRIVATE_KEY_HEAD,
};
use crate::sshd_config;
use crate::text::{clean, holds_private_key, json_len, split_args, Warning, MAX_PATH};
use serde::{Deserialize, Serialize};
use std::cell::Cell;
use std::collections::{BTreeMap, BTreeSet};
use std::ops::Bound;

const DEFAULT_MAX_ITEMS: usize = 500;
const MAX_MAX_ITEMS: usize = 1000;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const MAX_ERRORS: usize = 20;

/// Work a page may do before it stops at the next account, so a page of
/// accounts without items also ends in time.
const MAX_ACCOUNTS_PER_PAGE: usize = 100;
const MAX_COST_PER_PAGE: usize = 16 << 20;
const HOST_CALL_COST: usize = 2048;

/// Bytes of one authorized keys file that are looked at.
const MAX_AUTHORIZED_KEYS: u64 = 8 << 20;
const MAX_KNOWN_HOSTS: usize = 4 << 20;
const MAX_CLIENT_CONFIG: usize = 256 * 1024;
const MAX_SSH_DIR_ENTRIES: usize = 500;
const MAX_KEY_FILES: usize = 16;
const MAX_HOME_ENTRIES: usize = 10_000;
const MAX_PASSWD: usize = 4 << 20;
const MAX_NAME: usize = 256;
/// Leaves room under MAX_PATH for "/.ssh/" and a file name, so the paths
/// below a home are not cut.
const MAX_HOME: usize = 512;
const PASSWD_FILE: &str = "/etc/passwd";

#[derive(Deserialize, Default)]
pub struct Request {
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_items: usize,
    #[serde(default)]
    pub max_bytes: usize,
    /// An account the caller has had enough of: when the cursor is in
    /// it, the page starts with the account after it.
    #[serde(default)]
    pub skip_user: String,
}

#[derive(Serialize)]
pub struct Response {
    pub items: Vec<Item>,
    pub next_cursor: String,
    pub done: bool,
    pub truncated: bool,
    pub users_total: usize,
    pub errors: Vec<String>,
}

#[derive(Serialize, Debug)]
#[serde(tag = "kind", rename_all = "snake_case")]
pub enum Item {
    User(UserItem),
    AuthorizedKeysFile(FileItem),
    AuthorizedKey {
        user: String,
        file: String,
        line: usize,
        key_type: String,
        bits: Option<u32>,
        fingerprint: String,
        comment: String,
        options: Vec<KeyOption>,
        truncated: bool,
    },
    /// count lines between line and last_line that failed alike.
    InvalidKeyLines {
        user: String,
        file: String,
        line: usize,
        last_line: usize,
        count: usize,
        reason: &'static str,
    },
    PrivateKey {
        user: String,
        path: String,
        mode: u32,
        uid: Option<u32>,
        gid: Option<u32>,
        /// None when the file could not be read or does not say.
        encrypted: Option<bool>,
    },
    KnownHosts {
        #[serde(flatten)]
        file: FileItem,
        total: usize,
        hashed: usize,
        truncated: bool,
    },
    ClientConfig {
        #[serde(flatten)]
        file: FileItem,
        hosts: usize,
        includes: usize,
        other_settings: usize,
        invalid_lines: usize,
        truncated: bool,
    },
    ClientHost {
        user: String,
        file: String,
        #[serde(flatten)]
        host: HostBlock,
    },
    Warning {
        user: String,
        #[serde(flatten)]
        warning: Warning,
    },
}

/// "ok", "missing", "out_of_scope", "permission_denied" or "error"; the
/// other fields are set only when it is "ok".
#[derive(Serialize, Debug, Default)]
pub struct DirState {
    pub status: &'static str,
    pub mode: Option<u32>,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

#[derive(Serialize, Debug)]
pub struct UserItem {
    pub user: String,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
    pub home: String,
    pub shell: String,
    pub login_shell: bool,
    /// "passwd", or "home_dir" for a directory in /home that no account
    /// in /etc/passwd has (users from LDAP and the like).
    pub source: &'static str,
    pub home_dir: DirState,
    pub ssh_dir: DirState,
}

#[derive(Serialize, Debug, Clone)]
pub struct FileItem {
    pub user: String,
    pub path: String,
    pub size: u64,
    pub mode: u32,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

impl FileItem {
    fn new(user: &str, path: &str, st: &Stat) -> Self {
        FileItem {
            user: user.to_string(),
            path: clean(path, MAX_PATH),
            size: st.size,
            mode: st.mode,
            uid: st.uid,
            gid: st.gid,
        }
    }
}

// ---------- accounts ----------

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
    fn path(&self, rel: &str) -> String {
        format!("{}/{rel}", self.home.trim_end_matches('/'))
    }

    fn login_shell(&self) -> bool {
        let name = self.shell.rsplit('/').next().unwrap_or("");
        !matches!(name, "nologin" | "false" | "sync" | "shutdown" | "halt")
    }
}

/// Line numbers folded into ranges, for one warning about many lines.
#[derive(Default)]
struct LineSet {
    count: usize,
    ranges: Vec<(usize, usize)>,
}

impl LineSet {
    fn add(&mut self, line: usize) {
        self.count += 1;
        match self.ranges.last_mut() {
            Some((_, last)) if *last + 1 == line => *last = line,
            _ => self.ranges.push((line, line)),
        }
    }

    /// warn adds a warning, if there are any lines. The numbers go last,
    /// as many as fit; the count is always that of all of them.
    fn warn(&self, code: &'static str, what: &str, notes: &mut Vec<Warning>) {
        let Some((first, _)) = self.ranges.first() else {
            return;
        };
        let mut msg = format!("{} {what}: line ", self.count);
        for (i, (from, to)) in self.ranges.iter().enumerate() {
            if msg.len() > 200 {
                msg.push_str(", ...");
                break;
            }
            let sep = if i == 0 { "" } else { ", " };
            msg += &match from == to {
                true => format!("{sep}{from}"),
                false => format!("{sep}{from}-{to}"),
            };
        }
        notes.push(Warning::new(code, PASSWD_FILE, *first, &msg));
    }
}

/// Accounts by name, and warnings about what is not among them. The
/// warnings give line numbers, never what a line holds.
#[derive(Default)]
struct Accounts {
    by_name: BTreeMap<String, Account>,
    notes: Vec<Warning>,
}

fn parse_passwd(raw: &str) -> Accounts {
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
        "lines not used (no name, a home that is not absolute, or under 7 fields)",
        notes,
    );
    oversized.warn(
        "passwd_oversized_fields",
        "accounts not listed, their name, home or shell is too long",
        notes,
    );
    duplicate.warn(
        "passwd_duplicate_accounts",
        "lines not used, an earlier line has the same name",
        notes,
    );
    nis.warn(
        "passwd_nis_entries",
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

fn read_accounts(host: &dyn Host, errors: &mut Vec<String>) -> Accounts {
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
        if known.contains(&home) || !(e.is_dir || links_to_dir(host, &home)) {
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

fn push_error(errors: &mut Vec<String>, msg: &str) {
    if errors.len() < MAX_ERRORS {
        errors.push(clean(msg, 240));
    }
}

// ---------- where each user's authorized keys are ----------

/// The AuthorizedKeysFile patterns.
struct KeyFiles {
    global: Vec<String>,
    /// Patterns set in Match blocks. When there are any, sshd is asked
    /// for each user which applies.
    matched: Vec<String>,
    /// Those of matched whose Match looks at the connection (its address
    /// or port), which asking about a user does not cover.
    by_connection: Vec<String>,
    ask_sshd: Cell<bool>,
}

/// only_by_user says whether Match criteria depend on nothing but who
/// logs in.
fn only_by_user(scope: &[String]) -> bool {
    let user_criteria = ["all", "group", "invalid-user", "user"];
    scope.iter().all(|criteria| {
        let names = criteria
            .split([' ', '='])
            .filter(|w| !w.is_empty())
            .step_by(2);
        let mut names = names.map(str::to_ascii_lowercase);
        names.all(|n| user_criteria.contains(&n.as_str()))
    })
}

/// key_file_value is the AuthorizedKeysFile patterns, or None when they
/// are missing, cut or do not parse.
fn key_file_value(e: &Effective) -> Option<Vec<String>> {
    let keyword = "authorizedkeysfile";
    let whole = !e.cut.iter().any(|k| k == keyword);
    whole
        .then(|| e.value(keyword).and_then(split_args))
        .flatten()
}

impl KeyFiles {
    fn load(host: &dyn Host, errors: &mut Vec<String>) -> Self {
        let config = sshd_config::load(host, BTreeSet::new());
        let tested = derive::run_test(host, None);
        let ask_sshd = tested.is_ok();
        let effective = tested.unwrap_or_else(|_| derive::derive(&config.settings, None).0);
        let global = key_file_value(&effective);
        if global.is_none() {
            push_error(errors, "AuthorizedKeysFile could not be told: only files that Match blocks set are searched");
        }
        if config.incomplete {
            push_error(errors, "sshd_config was not read in full (see collect_ssh_config): AuthorizedKeysFile of a Match may be missed");
        }
        let (mut matched, mut by_connection) = (Vec::new(), Vec::new());
        for s in &config.settings {
            if s.keyword == "authorizedkeysfile" && !s.scope.is_empty() && !s.shadowed {
                matched.extend(s.args.clone());
                if !only_by_user(&s.scope) {
                    by_connection.extend(s.args.clone());
                }
            }
        }
        if !matched.is_empty() && !ask_sshd {
            push_error(errors, "sshd -T failed: AuthorizedKeysFile of every Match block is searched for every user");
        }
        KeyFiles {
            global: global.unwrap_or_default(),
            matched,
            by_connection,
            ask_sshd: Cell::new(ask_sshd),
        }
    }

    /// patterns returns the user's patterns, and whether they are only a
    /// superset: sshd could not say, or it depends on the connection.
    fn patterns(&self, host: &dyn Host, user: &str) -> (Vec<String>, bool) {
        if self.matched.is_empty() {
            return (self.global.clone(), false);
        }
        // A comma would add connection fields to the -C argument.
        if self.ask_sshd.get() && !user.contains(',') {
            match derive::run_test(host, Some(user)) {
                Ok(e) => {
                    if let Some(mut value) = key_file_value(&e) {
                        value.extend(self.by_connection.clone());
                        return (value, !self.by_connection.is_empty());
                    }
                }
                // Not asked again on this page: a hanging sshd would
                // take the whole time limit.
                Err(_) => self.ask_sshd.set(false),
            }
        }
        (
            self.global.iter().chain(&self.matched).cloned().collect(),
            true,
        )
    }
}

/// expand_pattern replaces %h, %u, %U and %% and makes the path absolute.
fn expand_pattern(pattern: &str, a: &Account) -> Result<String, &'static str> {
    let mut out = String::new();
    let mut chars = pattern.chars();
    while let Some(c) = chars.next() {
        if c != '%' {
            out.push(c);
            continue;
        }
        match chars.next() {
            Some('%') => out.push('%'),
            Some('h') => out.push_str(a.home.trim_end_matches('/')),
            Some('u') => out.push_str(&a.user),
            Some('U') => match a.uid {
                Some(uid) => out.push_str(&uid.to_string()),
                None => return Err("%U used but the user id is unknown"),
            },
            _ => return Err("unknown % token in AuthorizedKeysFile"),
        }
    }
    Ok(match out.starts_with('/') {
        true => out,
        false => a.path(&out),
    })
}

// ---------- page ----------

struct Page<'a> {
    host: &'a dyn Host,
    items: Vec<Item>,
    used: usize,
    max_items: usize,
    max_bytes: usize,
    truncated: bool,
    owner_missing: bool,
    cost: Cell<usize>,
}

/// Room kept for the response's own fields: 20 errors of 240 bytes, a
/// cursor with a 256-byte name, escapes.
const ENVELOPE: usize = 6 * 1024;

impl Page<'_> {
    /// push adds an item, or says the page is full. An item that does
    /// not even fit an empty page becomes a warning, so every page makes
    /// progress.
    fn push(&mut self, item: Item) -> bool {
        // The slack is for an InvalidKeyLines item that grows.
        let size = json_len(&item) + 32;
        if self.items.len() >= self.max_items {
            return false;
        }
        if self.used + size <= self.max_bytes {
            self.used += size;
            self.items.push(item);
            return true;
        }
        if !self.items.is_empty() {
            return false;
        }
        self.truncated = true;
        self.items.push(Item::Warning {
            user: String::new(),
            warning: Warning::new(
                "item_too_large",
                "",
                0,
                "an item does not fit a page and was left out",
            ),
        });
        true
    }

    /// push_invalid folds a line into the previous item when that is
    /// about the same file and problem.
    fn push_invalid(&mut self, who: &str, path: &str, at: usize, why: &'static str) -> bool {
        if let Some(Item::InvalidKeyLines {
            user,
            file,
            last_line,
            count,
            reason,
            ..
        }) = self.items.last_mut()
        {
            if user == who && file == path && *reason == why {
                *last_line = at;
                *count += 1;
                return true;
            }
        }
        self.push(Item::InvalidKeyLines {
            user: who.to_string(),
            file: path.to_string(),
            line: at,
            last_line: at,
            count: 1,
            reason: why,
        })
    }

    fn charge(&self, bytes: usize) {
        self.cost.set(self.cost.get() + HOST_CALL_COST + bytes);
    }

    fn stat(&mut self, path: &str) -> Result<Stat, HostError> {
        self.charge(0);
        let st = self.host.stat(path)?;
        self.owner_missing |= st.uid.is_none();
        Ok(st)
    }

    fn read(&self, path: &str, size: u64, max: usize) -> Result<(Vec<u8>, bool), HostError> {
        let read = read_file(self.host, path, size, max)?;
        self.charge(read.0.len());
        Ok(read)
    }
}

/// Where the next page starts: in the account named user, step 0 is its
/// fixed part and pos the item in it; step n is its n-th authorized keys
/// file, where pos is 0 before the file's own item and otherwise the
/// byte offset plus one, line the number of the line there and stamp
/// the file's size and mtime.
#[derive(Debug, Default, Clone, PartialEq)]
struct Cursor {
    user: String,
    step: usize,
    pos: u64,
    line: usize,
    stamp: String,
}

impl Cursor {
    fn at_user(user: &str) -> Self {
        Cursor {
            user: user.to_string(),
            ..Default::default()
        }
    }

    fn parse(raw: &str) -> Self {
        let mut parts = raw.splitn(5, ':');
        let mut next = || parts.next().unwrap_or("");
        Cursor {
            step: next().parse().unwrap_or(0),
            pos: next().parse().unwrap_or(0),
            line: next().parse().unwrap_or(0),
            stamp: next().to_string(),
            user: next().to_string(),
        }
    }

    fn format(&self) -> String {
        let Cursor {
            user,
            step,
            pos,
            line,
            stamp,
        } = self;
        format!("{step}:{pos}:{line}:{stamp}:{user}")
    }
}

pub fn collect(host: &dyn Host, req: &Request) -> Response {
    let mut errors = Vec::new();
    let accounts = read_accounts(host, &mut errors);
    let key_files = KeyFiles::load(host, &mut errors);
    let or_default = |v: usize, default: usize| if v == 0 { default } else { v };
    let mut page = Page {
        host,
        items: Vec::new(),
        used: ENVELOPE,
        max_items: or_default(req.max_items, DEFAULT_MAX_ITEMS).min(MAX_MAX_ITEMS),
        max_bytes: or_default(req.max_bytes, DEFAULT_MAX_BYTES).clamp(MIN_MAX_BYTES, MAX_MAX_BYTES),
        truncated: false,
        owner_missing: false,
        cost: Cell::new(0),
    };
    let start = Cursor::parse(&req.cursor);
    let next = walk(&mut page, &accounts, &key_files, start, &req.skip_user);
    if page.owner_missing {
        push_error(
            &mut errors,
            "this agent does not report file owners: uid and gid are unknown",
        );
    }
    Response {
        items: page.items,
        done: next.is_none(),
        next_cursor: next.map(|c| c.format()).unwrap_or_default(),
        truncated: page.truncated,
        users_total: accounts.by_name.len(),
        errors,
    }
}

fn walk(
    page: &mut Page,
    accounts: &Accounts,
    key_files: &KeyFiles,
    start: Cursor,
    skip: &str,
) -> Option<Cursor> {
    if start.user.is_empty() {
        // About no account, so before the first one.
        let notes = accounts.notes.iter().map(|w| Item::Warning {
            user: String::new(),
            warning: w.clone(),
        });
        if let Some(next) = push_fixed(page, "", notes.collect(), &start) {
            return Some(next);
        }
    }
    // By name, so accounts added or removed meanwhile shift nothing.
    let first = match !skip.is_empty() && start.user == skip {
        true => Bound::Excluded(start.user.clone()),
        false => Bound::Included(start.user.clone()),
    };
    let rest = accounts.by_name.range((first, Bound::Unbounded));
    for (n, (_, account)) in rest.enumerate() {
        if n == MAX_ACCOUNTS_PER_PAGE || (n > 0 && page.cost.get() > MAX_COST_PER_PAGE) {
            return Some(Cursor::at_user(&account.user));
        }
        let from = match account.user == start.user {
            true => start.clone(),
            false => Cursor::at_user(&account.user),
        };
        if let Some(next) = walk_account(page, account, key_files, from) {
            return Some(next);
        }
    }
    None
}

fn walk_account(
    page: &mut Page,
    a: &Account,
    key_files: &KeyFiles,
    from: Cursor,
) -> Option<Cursor> {
    let mut warnings = Vec::new();
    let paths = key_paths(page.host, a, key_files, &mut warnings);
    if from.step == 0 {
        let fixed = fixed_items(page, a, warnings);
        if let Some(next) = push_fixed(page, &a.user, fixed, &from) {
            return Some(next);
        }
    } else if from.step > paths.len() {
        push_changed(page, &a.user, "", "the list of authorized keys files");
    }
    for (i, path) in paths.iter().enumerate().skip(from.step.saturating_sub(1)) {
        let step = i + 1;
        let at = match step == from.step {
            true => from.clone(),
            false => Cursor {
                step,
                ..Cursor::at_user(&a.user)
            },
        };
        if let Some(next) = key_file(page, a, path, at) {
            return Some(next);
        }
    }
    None
}

/// push_fixed pushes the items from the cursor on. Its stamp is a digest
/// of all of them, to notice when they differ from the last page's.
fn push_fixed(page: &mut Page, user: &str, items: Vec<Item>, from: &Cursor) -> Option<Cursor> {
    let json = serde_json::to_vec(&items).unwrap_or_default();
    let stamp = short_digest(&json);
    if !from.stamp.is_empty() && from.stamp != stamp {
        push_changed(page, user, "", "this account's files");
    }
    for (i, item) in items.into_iter().enumerate().skip(from.pos as usize) {
        if !page.push(item) {
            return Some(Cursor {
                pos: i as u64,
                stamp,
                ..Cursor::at_user(user)
            });
        }
    }
    None
}

/// push_changed is only used first on a page, where a warning fits.
fn push_changed(page: &mut Page, user: &str, path: &str, what: &str) {
    let msg = format!("{what} changed while it was collected: keys or other items may be missing or repeated, line numbers off");
    page.push(Item::Warning {
        user: clean(user, MAX_NAME),
        warning: Warning::new("file_changed", path, 0, &msg),
    });
}

fn short_digest(data: &[u8]) -> String {
    sha256_hex(data)[..12].to_string()
}

fn key_paths(
    host: &dyn Host,
    a: &Account,
    key_files: &KeyFiles,
    warnings: &mut Vec<Warning>,
) -> Vec<String> {
    let (patterns, superset) = key_files.patterns(host, &a.user);
    if superset {
        warnings.push(Warning::new(
            "authorized_keys_file_uncertain",
            "",
            0,
            "which Match applies is not known for every connection: files that may not be used are listed too",
        ));
    }
    let mut paths: Vec<String> = Vec::new();
    for pattern in patterns.iter().filter(|p| !p.eq_ignore_ascii_case("none")) {
        match expand_pattern(pattern, a) {
            Ok(path) if path.len() > MAX_PATH => {
                warnings.push(Warning::new("path_too_long", &path, 0, "not read"));
            }
            Ok(path) if !paths.contains(&path) => paths.push(path),
            Ok(_) => {}
            Err(reason) => warnings.push(Warning::new(
                "authorized_keys_file_unresolved",
                pattern,
                0,
                reason,
            )),
        }
    }
    if paths.len() > MAX_KEY_FILES {
        warnings.push(Warning::new(
            "too_many_key_files",
            "",
            0,
            "more than 16 authorized keys files, the rest not read",
        ));
        paths.truncate(MAX_KEY_FILES);
    }
    paths
}

// ---------- an account's fixed part ----------

fn fixed_items(page: &mut Page, a: &Account, warnings: Vec<Warning>) -> Vec<Item> {
    let home_dir = dir_state(page, a.home.trim_end_matches('/'));
    let ssh_dir = dir_state(page, &a.path(".ssh"));
    let has_ssh = ssh_dir.status == "ok";
    let mut out = vec![Item::User(UserItem {
        user: clean(&a.user, MAX_NAME),
        uid: a.uid,
        gid: a.gid,
        home: clean(&a.home, MAX_PATH),
        shell: clean(&a.shell, MAX_PATH),
        login_shell: a.login_shell(),
        source: if a.from_passwd { "passwd" } else { "home_dir" },
        home_dir,
        ssh_dir,
    })];
    let mut sink = Sink {
        user: clean(&a.user, MAX_NAME),
        items: &mut out,
    };
    warnings.into_iter().for_each(|w| sink.warning(w));
    if has_ssh {
        private_keys(page, a, &mut sink);
        known_hosts(page, a, &mut sink);
        client_config(page, a, &mut sink);
    }
    out
}

struct Sink<'a> {
    user: String,
    items: &'a mut Vec<Item>,
}

impl Sink<'_> {
    fn warning(&mut self, warning: Warning) {
        self.items.push(Item::Warning {
            user: self.user.clone(),
            warning,
        });
    }

    fn failed(&mut self, path: &str, e: &HostError) {
        if *e != HostError::NotFound {
            self.warning(Warning::new(e.code(), path, 0, &e.message()));
        }
    }
}

fn dir_state(page: &mut Page, path: &str) -> DirState {
    let path = if path.is_empty() { "/" } else { path };
    match page.stat(path) {
        Ok(st) if !st.is_dir => DirState {
            status: "not_a_directory",
            ..Default::default()
        },
        Ok(st) => DirState {
            status: "ok",
            mode: Some(st.mode),
            uid: st.uid,
            gid: st.gid,
        },
        Err(e) => DirState {
            status: e.code(),
            ..Default::default()
        },
    }
}

fn private_keys(page: &mut Page, a: &Account, sink: &mut Sink) {
    let dir = a.path(".ssh");
    page.charge(0);
    let (entries, more) = match page.host.list(&dir, MAX_SSH_DIR_ENTRIES) {
        Ok(listed) => listed,
        Err(e) => return sink.failed(&dir, &e),
    };
    if more {
        page.truncated = true;
        sink.warning(Warning::new(
            "directory_too_large",
            &dir,
            0,
            "more than 500 entries, the rest not searched for private keys",
        ));
    }
    let subdirs = entries.iter().filter(|e| e.is_dir).count();
    if subdirs > 0 {
        let msg = format!("{subdirs} subdirectories not searched for private keys");
        sink.warning(Warning::new("subdirectories_not_searched", &dir, 0, &msg));
    }
    for e in entries
        .iter()
        .filter(|e| !e.is_dir && may_be_private_key(&e.name))
    {
        private_key(page, &format!("{dir}/{}", e.name), &e.name, sink);
    }
}

fn may_be_private_key(name: &str) -> bool {
    let other = ["known_hosts", "authorized_keys"];
    !name.ends_with(".pub")
        && !matches!(name, "config" | "environment" | "rc")
        && !other.iter().any(|p| name.starts_with(p))
}

/// Names ssh itself looks for; such a file is reported even when its
/// content does not tell that it is a key.
const DEFAULT_KEY_NAMES: &[&str] = &[
    "id_dsa",
    "id_ecdsa",
    "id_ecdsa_sk",
    "id_ed25519",
    "id_ed25519_sk",
    "id_rsa",
    "id_xmss",
    "identity",
];

fn private_key(page: &mut Page, path: &str, name: &str, sink: &mut Sink) {
    let by_name = DEFAULT_KEY_NAMES.contains(&name);
    let st = match page.stat(path) {
        Ok(st) if st.is_dir => {
            let msg = "a link to a directory, not searched for private keys";
            return sink.warning(Warning::new("subdirectories_not_searched", path, 0, msg));
        }
        Ok(st) => st,
        Err(e @ HostError::NotFound) => {
            // The listing had it: a dangling symlink, or just removed.
            let msg = "listed but does not exist, a dangling link?";
            return sink.warning(Warning::new(e.code(), path, 0, msg));
        }
        Err(e) => return sink.failed(path, &e),
    };
    // Size 0 is not opened, it may be a FIFO (see host::stat_file).
    let head = match st.size {
        0 => Ok((Vec::new(), true)),
        _ => page.host.read_range(path, 0, PRIVATE_KEY_HEAD),
    };
    page.charge(PRIVATE_KEY_HEAD);
    let encrypted = match head {
        Ok((head, _)) => match classify_private_key(&head) {
            PrivateKeyHead::Key(encrypted) => encrypted,
            PrivateKeyHead::NotAKey if by_name => None,
            PrivateKeyHead::NotAKey => return,
        },
        Err(e) => {
            sink.failed(path, &e);
            if !by_name {
                return;
            }
            None
        }
    };
    sink.items.push(Item::PrivateKey {
        user: sink.user.clone(),
        path: clean(path, MAX_PATH),
        mode: st.mode,
        uid: st.uid,
        gid: st.gid,
        encrypted,
    });
}

/// open_file stats and reads one file of ~/.ssh; None when it is not
/// there or could not be read (which is reported).
fn open_file(
    page: &mut Page,
    path: &str,
    max: usize,
    sink: &mut Sink,
) -> Option<(FileItem, Vec<u8>, bool)> {
    let st = match page.stat(path) {
        Ok(st) => st,
        Err(e) => {
            sink.failed(path, &e);
            return None;
        }
    };
    if st.is_dir {
        sink.failed(path, &HostError::Other("is a directory".into()));
        return None;
    }
    match page.read(path, st.size, max) {
        Ok((data, more)) => {
            page.truncated |= more;
            Some((FileItem::new(&sink.user, path, &st), data, more))
        }
        Err(e) => {
            sink.failed(path, &e);
            None
        }
    }
}

fn known_hosts(page: &mut Page, a: &Account, sink: &mut Sink) {
    for name in [".ssh/known_hosts", ".ssh/known_hosts2"] {
        let Some((file, data, truncated)) = open_file(page, &a.path(name), MAX_KNOWN_HOSTS, sink)
        else {
            continue;
        };
        let counts = count_known_hosts(&data);
        sink.items.push(Item::KnownHosts {
            file,
            total: counts.total,
            hashed: counts.hashed,
            truncated,
        });
    }
}

fn client_config(page: &mut Page, a: &Account, sink: &mut Sink) {
    let path = a.path(".ssh/config");
    let Some((file, data, truncated)) = open_file(page, &path, MAX_CLIENT_CONFIG, sink) else {
        return;
    };
    let config = if holds_private_key(&data) {
        let msg = "holds a private key, not parsed";
        sink.warning(Warning::new("private_key_in_config", &path, 0, msg));
        ClientConfig::default()
    } else {
        parse_client_config(&data)
    };
    let shown = file.path.clone();
    sink.items.push(Item::ClientConfig {
        file,
        hosts: config.blocks.len(),
        includes: config.includes,
        other_settings: config.other_settings,
        invalid_lines: config.invalid_lines,
        truncated,
    });
    for host in config.blocks {
        page.truncated |= host.truncated;
        sink.items.push(Item::ClientHost {
            user: sink.user.clone(),
            file: shown.clone(),
            host,
        });
    }
}

// ---------- authorized keys ----------

/// key_file streams one authorized keys file from the cursor; the
/// result is where to go on when the page is full.
fn key_file(page: &mut Page, a: &Account, path: &str, mut at: Cursor) -> Option<Cursor> {
    let user = clean(&a.user, MAX_NAME);
    let st = match page.stat(path) {
        Ok(st) if !st.is_dir => st,
        Ok(_) => return report(page, &user, path, at, "error", "is a directory"),
        Err(HostError::NotFound) if at.pos == 0 => return None,
        Err(e) => return report(page, &user, path, at, e.code(), &e.message()),
    };
    // The path is part of it, as step may now be another file.
    let id = short_digest(path.as_bytes());
    let stamp = format!("{id}-{}-{}", st.size, st.mtime_unix);
    let same = match at.pos {
        0 => at.stamp.is_empty() || at.stamp.starts_with(&id),
        _ => at.stamp == stamp,
    };
    if !same {
        push_changed(page, &a.user, path, "the file");
    }
    at.stamp = stamp;
    if at.pos == 0 {
        if !page.push(Item::AuthorizedKeysFile(FileItem::new(&user, path, &st))) {
            return Some(at);
        }
        (at.pos, at.line) = (1, 1);
    }
    if st.size == 0 {
        return None; // also a FIFO, which must not be opened
    }
    if !same {
        at.pos = match next_line_start(page.host, path, at.pos - 1) {
            Ok(offset) => offset + 1,
            Err(e) => return report(page, &user, path, at, e.code(), &e.message()),
        };
    }
    let mut lines = Lines {
        host: page.host,
        path,
        offset: at.pos - 1,
        line: at.line,
    };
    let shown = clean(path, MAX_PATH);
    loop {
        let chunk = match lines.next_chunk() {
            Ok(chunk) => chunk,
            Err(e) => return report(page, &user, path, at, e.code(), &e.message()),
        };
        page.charge(CHUNK);
        for l in &chunk.lines {
            if !push_line(page, &user, &shown, l) {
                (at.pos, at.line) = (l.offset + 1, l.number);
                return Some(at);
            }
        }
        (at.pos, at.line) = (lines.offset + 1, lines.line);
        if chunk.eof {
            return None;
        }
        if lines.offset >= MAX_AUTHORIZED_KEYS {
            page.truncated = true;
            return report(
                page,
                &user,
                path,
                at,
                "file_too_large",
                "only the first 8 MiB were read",
            );
        }
        if page.cost.get() > MAX_COST_PER_PAGE {
            return Some(at);
        }
    }
}

/// report ends a file with a warning, or keeps the cursor when the page
/// has no room for it.
fn report(
    page: &mut Page,
    user: &str,
    path: &str,
    at: Cursor,
    code: &'static str,
    msg: &str,
) -> Option<Cursor> {
    let warning = Warning::new(code, path, 0, msg);
    let user = user.to_string();
    let pushed = page.push(Item::Warning { user, warning });
    (!pushed).then_some(at)
}

fn push_line(page: &mut Page, user: &str, file: &str, line: &Line) -> bool {
    let parsed = match &line.data {
        Some(data) => parse_authorized_line(data),
        None => KeyLine::Invalid("line over 128 KiB"),
    };
    match parsed {
        KeyLine::Blank => true,
        KeyLine::Invalid(reason) => page.push_invalid(user, file, line.number, reason),
        KeyLine::Key(k) => {
            let AuthorizedKey {
                key,
                options,
                comment,
                truncated,
            } = *k;
            let pushed = page.push(Item::AuthorizedKey {
                user: user.to_string(),
                file: file.to_string(),
                line: line.number,
                key_type: key.key_type,
                bits: key.bits,
                fingerprint: key.fingerprint,
                comment,
                options,
                truncated,
            });
            page.truncated |= pushed && truncated;
            pushed
        }
    }
}

struct Line {
    offset: u64,
    number: usize,
    /// None for a line that does not fit a chunk.
    data: Option<Vec<u8>>,
}

struct Lines<'a> {
    host: &'a dyn Host,
    path: &'a str,
    offset: u64,
    line: usize,
}

struct Chunk {
    lines: Vec<Line>,
    eof: bool,
}

impl Lines<'_> {
    /// next_chunk returns the whole lines in the next 128 KiB.
    fn next_chunk(&mut self) -> Result<Chunk, HostError> {
        let (data, eof) = self.host.read_range(self.path, self.offset, CHUNK)?;
        let eof = eof || data.is_empty();
        let end = match data.iter().rposition(|b| *b == b'\n') {
            _ if eof => data.len(),
            Some(last) => last + 1,
            None => return self.skip_long_line(),
        };
        let mut lines = Vec::new();
        for raw in data[..end].split_inclusive(|b| *b == b'\n') {
            lines.push(Line {
                offset: self.offset,
                number: self.line,
                data: Some(raw.to_vec()),
            });
            self.offset += raw.len() as u64;
            self.line += 1;
        }
        Ok(Chunk { lines, eof })
    }

    fn skip_long_line(&mut self) -> Result<Chunk, HostError> {
        let long = Line {
            offset: self.offset,
            number: self.line,
            data: None,
        };
        self.offset = next_line_start(self.host, self.path, self.offset + CHUNK as u64)?;
        self.line += 1;
        Ok(Chunk {
            lines: vec![long],
            eof: false,
        })
    }
}

/// next_line_start returns offset when a line starts there, else where
/// the next one does; at most to the end of what is read of a file.
fn next_line_start(host: &dyn Host, path: &str, offset: u64) -> Result<u64, HostError> {
    let mut at = offset.saturating_sub(1);
    if offset == 0 {
        return Ok(0);
    }
    while at < MAX_AUTHORIZED_KEYS {
        let (data, eof) = host.read_range(path, at, CHUNK)?;
        if let Some(i) = data.iter().position(|b| *b == b'\n') {
            return Ok(at + i as u64 + 1);
        }
        at += data.len() as u64;
        if eof || data.is_empty() {
            break;
        }
    }
    Ok(at)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake_host::FakeHost;
    use crate::keys::tests::{openssh_head, ED25519, ED25519_FP};
    use crate::sshd_config::MAIN_CONFIG;
    use serde_json::Value;

    const PASSWD: &str = "root:x:0:0:root:/root:/bin/bash\n\
        pg:x:105:111::/var/lib/pg:/bin/bash\n\
        nobody:x:65534:65534::/nonexistent:/usr/sbin/nologin\n\
        +::::::\nbroken\nodd:x:1:1::rel:/bin/sh\n\
        root:x:9:9::/evil:/bin/sh\n";

    /// Codes of the warnings about an account.
    fn account_codes(items: &[Value]) -> Vec<Value> {
        let warnings = of_kind(items, "warning").into_iter();
        let mine = warnings.filter(|w| w["user"] != "");
        mine.map(|w| w["code"].clone()).collect()
    }

    fn request(cursor: &str, max_items: usize, max_bytes: usize) -> Request {
        Request {
            cursor: cursor.to_string(),
            max_items,
            max_bytes,
            ..Default::default()
        }
    }

    #[test]
    fn skips_the_rest_of_an_account() {
        let page = |cursor: &str, skip: &str| {
            let mut req = request(cursor, 500, 400_000);
            req.skip_user = skip.into();
            let page = collect(&sample(), &req);
            assert!(page.done);
            let items: Vec<Value> = page
                .items
                .iter()
                .map(|i| serde_json::to_value(i).unwrap())
                .collect();
            of_kind(&items, "user")
                .iter()
                .map(|u| u["user"].as_str().unwrap().to_string())
                .collect::<Vec<_>>()
        };
        assert_eq!(page("1:0:0::pg", "pg"), ["plain", "root"]);
        // Only when the cursor is in that account.
        assert_eq!(page("0:0:0::plain", "pg"), ["plain", "root"]);
        assert_eq!(page("", "ldap").len(), 5);
        assert!(page("1:0:0::root", "root").is_empty());
    }

    /// Pages to the end, checking the contract on each page.
    fn collect_all(
        host: &FakeHost,
        max_items: usize,
        max_bytes: usize,
    ) -> (Vec<Value>, Vec<String>, usize) {
        let (mut items, mut errors) = (Vec::new(), Vec::new());
        let mut cursor = String::new();
        for pages in 1..5000 {
            let page = collect(host, &request(&cursor, max_items, max_bytes));
            let json = serde_json::to_string(&page).unwrap();
            assert!(json.len() <= max_bytes, "{} > {max_bytes}", json.len());
            assert!(page.items.len() <= max_items);
            items.extend(page.items.iter().map(|i| serde_json::to_value(i).unwrap()));
            errors.extend(page.errors);
            if page.done {
                assert!(page.next_cursor.is_empty());
                return (items, errors, pages);
            }
            assert_ne!(page.next_cursor, cursor, "no progress");
            cursor = page.next_cursor;
        }
        panic!("did not finish");
    }

    fn of_kind<'a>(items: &'a [Value], kind: &str) -> Vec<&'a Value> {
        items.iter().filter(|i| i["kind"] == kind).collect()
    }

    fn sample() -> FakeHost {
        let keys = format!(
            "# mine\n{ED25519} one\nrestrict,command=\"x\" {ED25519} two\n\nbad\nbad again\nssh-rsa AAAA\n"
        );
        FakeHost::new()
            .file("/etc/passwd", PASSWD)
            .file("/root/.ssh/authorized_keys", &keys)
            .stat_as("/root/.ssh/authorized_keys", |s| s.mode = 0o600)
            .bytes("/root/.ssh/id_ed25519", &openssh_head("aes256-ctr"))
            .bytes("/root/.ssh/deploy.pem", &openssh_head("none"))
            .file("/root/.ssh/id_ed25519.pub", ED25519)
            .file("/root/.ssh/notes", "hello")
            .file("/root/.ssh/sub/x", "")
            .file(
                "/root/.ssh/known_hosts",
                "|1|a|b ssh-rsa A\nsecret.example ssh-rsa A\n",
            )
            .file(
                "/root/.ssh/config",
                "Host h\nProxyCommand hunter2\nUser u\n",
            )
            .file(
                "/var/lib/pg/.ssh/authorized_keys2",
                &format!("{ED25519} pg\n"),
            )
            .file("/home/ldap/.ssh/authorized_keys", ED25519)
            .file("/home/plain/x", "x")
    }

    #[test]
    fn collects_every_account() {
        let (items, errors, pages) = collect_all(&sample(), 500, 400_000);
        assert_eq!((errors.len(), pages), (0, 1));
        let users: Vec<(&str, &str, &str)> = of_kind(&items, "user")
            .iter()
            .map(|u| {
                let s = |v: &'static str| u[v].as_str().unwrap();
                (
                    s("user"),
                    s("source"),
                    u["home_dir"]["status"].as_str().unwrap(),
                )
            })
            .collect();
        assert_eq!(
            users,
            [
                ("ldap", "home_dir", "ok"),
                ("nobody", "passwd", "out_of_scope"),
                ("pg", "passwd", "out_of_scope"),
                ("plain", "home_dir", "ok"),
                ("root", "passwd", "ok"),
            ]
        );
        let keys = of_kind(&items, "authorized_key");
        assert_eq!(keys.len(), 4);
        assert!(keys.iter().all(|k| k["fingerprint"] == ED25519_FP));
        let root = keys
            .iter()
            .filter(|k| k["user"] == "root")
            .collect::<Vec<_>>();
        assert_eq!(
            (root[0]["line"].as_u64(), root[1]["line"].as_u64()),
            (Some(2), Some(3))
        );
        assert_eq!(root[1]["options"][1]["value"], "x");
        let bad = of_kind(&items, "invalid_key_lines");
        assert_eq!(bad.len(), 2);
        assert_eq!(
            (bad[0]["line"].as_u64(), bad[0]["count"].as_u64()),
            (Some(5), Some(2))
        );
        let private = of_kind(&items, "private_key");
        let got: Vec<_> = private
            .iter()
            .map(|p| (p["path"].as_str().unwrap(), p["encrypted"].as_bool()))
            .collect();
        assert_eq!(
            got,
            [
                ("/root/.ssh/deploy.pem", Some(false)),
                ("/root/.ssh/id_ed25519", Some(true))
            ]
        );
        let known = of_kind(&items, "known_hosts");
        assert_eq!(
            (known[0]["total"].as_u64(), known[0]["hashed"].as_u64()),
            (Some(2), Some(1))
        );
        assert_eq!(
            of_kind(&items, "client_host")[0]["dropped"]["proxycommand"],
            1
        );
        let codes = account_codes(&items);
        assert_eq!(codes, ["subdirectories_not_searched"]);
        let text = serde_json::to_string(&items).unwrap();
        for secret in ["hunter2", "secret.example", "b3BlbnNzaC1r", "bad again"] {
            assert!(!text.contains(secret), "{secret} leaked");
        }
    }

    #[test]
    fn small_pages_give_the_same_items() {
        let (want, ..) = collect_all(&sample(), 500, 400_000);
        let (mut got, _, pages) = collect_all(&sample(), 1, MIN_MAX_BYTES);
        assert!(pages > 10);
        // Only the folding of invalid lines depends on the page.
        let mut want = want;
        for items in [&mut want, &mut got] {
            items.retain(|i| i["kind"] != "invalid_key_lines");
        }
        assert_eq!(got, want);
    }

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

        // On the wire: once, first, whatever the page size.
        let host = FakeHost::new().file("/etc/passwd", raw);
        for max_items in [1, 500] {
            let (items, ..) = collect_all(&host, max_items, 400_000);
            let notes = of_kind(&items, "warning");
            assert_eq!(notes.len(), 3);
            assert_eq!((&items[0], &items[0]["user"]), (notes[0], &Value::from("")));
        }
    }

    #[test]
    fn homes_that_are_not_plain_directories() {
        let host = FakeHost::new()
            .file("/etc/passwd", "bob:x:1:1::/srv/bob:/bin/sh\n")
            .file("/home/bob/x", "x")
            .file("/home/.dot/.ssh/authorized_keys", ED25519)
            .file("/home/file", "x")
            .file("/home/link", "")
            .error("/home/link", HostError::OutOfScope);
        let (items, ..) = collect_all(&host, 500, 400_000);
        let users: Vec<_> = of_kind(&items, "user")
            .iter()
            .map(|u| u["user"].clone())
            .collect();
        assert_eq!(users, [".dot", "bob", "link"]);
        let warnings = of_kind(&items, "warning");
        assert_eq!(
            (warnings.len(), &warnings[0]["code"], &warnings[0]["path"]),
            (
                1,
                &Value::from("home_dir_not_listed"),
                &Value::from("/home/bob")
            )
        );
    }

    #[test]
    fn changes_between_pages_are_flagged() {
        let build =
            |config: &str| sample().file(MAIN_CONFIG, &format!("AuthorizedKeysFile {config}\n"));
        let both = ".ssh/authorized_keys .ssh/authorized_keys2";
        let first_code = |cursor: &str, host: &FakeHost| {
            let page = collect(host, &request(cursor, 0, 0));
            serde_json::to_value(&page.items[0]).unwrap()["code"].clone()
        };
        for (step, after) in [
            ("0:", ".ssh/authorized_keys %q"),
            ("2:", ".ssh/authorized_keys"),
        ] {
            let mut cursor = String::new();
            while !(cursor.starts_with(step) && cursor.ends_with(":pg")) {
                cursor = collect(&build(both), &request(&cursor, 1, 0)).next_cursor;
                assert!(!cursor.is_empty());
            }
            if step == "0:" {
                cursor = collect(
                    &build(".ssh/authorized_keys %x"),
                    &request("0:0:0::pg", 1, 0),
                )
                .next_cursor;
            }
            assert_eq!(
                first_code(&cursor, &build(after)),
                "file_changed",
                "{cursor}"
            );
        }
    }

    #[test]
    fn unread_config_and_failed_reads_are_errors_on_every_page() {
        let host = sample()
            .file(MAIN_CONFIG, "Include /srv/x\n")
            .error("/home", HostError::PermissionDenied);
        let (_, errors, pages) = collect_all(&host, 5, 400_000);
        assert!(pages > 1);
        assert_eq!(errors.len(), 2 * pages);
        assert!(errors[1].contains("not read in full"));
    }

    #[test]
    fn long_files_page_by_offset() {
        let mut raw = String::new();
        for i in 0..6000 {
            raw += &format!("command=\"{}\" {ED25519} key-{i}\n", "\\\"".repeat(200));
        }
        raw += &"x".repeat(3 * CHUNK);
        raw += &format!("\n{ED25519} last");
        let host = FakeHost::new()
            .file("/etc/passwd", PASSWD)
            .file("/root/.ssh/authorized_keys", &raw);
        let (items, _, pages) = collect_all(&host, 1000, 400_000);
        assert!(pages > 5);
        let keys = of_kind(&items, "authorized_key");
        assert_eq!(keys.len(), 6001);
        for (i, k) in keys[..6000].iter().enumerate() {
            assert_eq!(k["comment"], format!("key-{i}"));
            assert_eq!(k["line"].as_u64(), Some(i as u64 + 1));
        }
        assert_eq!(
            (keys[6000]["comment"].as_str(), keys[6000]["line"].as_u64()),
            (Some("last"), Some(6002))
        );
        assert_eq!(
            of_kind(&items, "invalid_key_lines")[0]["reason"],
            "line over 128 KiB"
        );
    }

    #[test]
    fn oversized_file_and_junk_are_bounded() {
        let junk = "x\n".repeat((MAX_AUTHORIZED_KEYS as usize + CHUNK) / 2);
        let host = FakeHost::new()
            .file("/etc/passwd", PASSWD)
            .file("/root/.ssh/authorized_keys", &junk)
            .bytes(
                "/root/.ssh/authorized_keys2",
                &vec![0xff; MAX_AUTHORIZED_KEYS as usize * 2],
            );
        let page = collect(&host, &request("", 0, 0));
        assert!(page.truncated && page.done);
        let (items, _, pages) = collect_all(&host, 500, 400_000);
        assert!(pages < 5, "{pages}");
        assert_eq!(account_codes(&items), ["file_too_large", "file_too_large"]);
    }

    #[test]
    fn changed_file_is_flagged_and_realigned() {
        let raw = format!("{ED25519} a\n").repeat(20);
        let build = |raw: &str| {
            FakeHost::new()
                .file("/etc/passwd", PASSWD)
                .file("/root/.ssh/authorized_keys", raw)
        };
        let mut cursor = String::new();
        loop {
            let page = collect(&build(&raw), &request(&cursor, 5, 0));
            cursor = page.next_cursor;
            if cursor.starts_with("1:") {
                break;
            }
        }
        let page = collect(
            &build(&format!("# new line\n{raw}")),
            &request(&cursor, 500, 0),
        );
        let items: Vec<Value> = page
            .items
            .iter()
            .map(|i| serde_json::to_value(i).unwrap())
            .collect();
        assert_eq!(items[0]["code"], "file_changed");
        assert!(of_kind(&items, "invalid_key_lines").is_empty());
        assert!(!of_kind(&items, "authorized_key").is_empty());
        // Shrunk to nothing, or gone: that is said too.
        for host in [build(""), FakeHost::new().file("/etc/passwd", PASSWD)] {
            let page = collect(&host, &request(&cursor, 500, 0));
            assert!(page.done);
            let first = serde_json::to_value(&page.items[0]).unwrap();
            assert!(first["code"] == "file_changed" || first["code"] == "missing");
        }
    }

    #[test]
    fn authorized_keys_file_patterns() {
        let a = Account {
            user: "git".into(),
            uid: Some(7),
            gid: Some(7),
            home: "/srv/git/".into(),
            shell: String::new(),
            from_passwd: true,
        };
        let expand = |p: &str| expand_pattern(p, &a);
        assert_eq!(
            expand(".ssh/authorized_keys").unwrap(),
            "/srv/git/.ssh/authorized_keys"
        );
        assert_eq!(expand("%h/k%%").unwrap(), "/srv/git/k%");
        assert_eq!(
            expand("/etc/ssh/keys/%u-%U").unwrap(),
            "/etc/ssh/keys/git-7"
        );
        assert!(expand("/x/%q").is_err() && expand("/x/%").is_err());

        let host = FakeHost::new()
            .file("/etc/passwd", "a:x:1:1::/home/a:/bin/sh\nb:x:2:2::/home/b:/bin/sh\n")
            .file(MAIN_CONFIG, "AuthorizedKeysFile /etc/ssh/keys/%u /var/keys/%u\nMatch User b\nAuthorizedKeysFile .ssh/other\n")
            .file("/etc/ssh/keys/a", ED25519)
            .file("/home/b/.ssh/other", ED25519)
            .exec_ok("-T", "authorizedkeysfile /etc/ssh/keys/%u /var/keys/%u\n");
        let per_user = |host: &FakeHost| {
            let (items, errors, _) = collect_all(host, 500, 400_000);
            let files: Vec<String> = of_kind(&items, "authorized_key")
                .iter()
                .map(|k| k["file"].as_str().unwrap().into())
                .collect();
            let codes: Vec<String> = of_kind(&items, "warning")
                .iter()
                .map(|w| w["code"].as_str().unwrap().into())
                .collect();
            (files, codes, errors.len())
        };
        let files = ["/etc/ssh/keys/a", "/home/b/.ssh/other"];
        let uncertain = "authorized_keys_file_uncertain";
        assert_eq!(
            per_user(&host),
            (
                files.map(String::from).to_vec(),
                [uncertain, "out_of_scope", uncertain, "out_of_scope"]
                    .map(String::from)
                    .to_vec(),
                0
            )
        );
        let host = host
            .exec_ok(
                "-T -C user=a,host=localhost,addr=127.0.0.1",
                "authorizedkeysfile /etc/ssh/keys/%u /var/keys/%u\n",
            )
            .exec_ok(
                "-T -C user=b,host=localhost,addr=127.0.0.1",
                "authorizedkeysfile .ssh/other\n",
            );
        assert_eq!(
            per_user(&host),
            (
                files.map(String::from).to_vec(),
                vec!["out_of_scope".to_string()],
                0
            )
        );
        // A Match on the address cannot be asked about per user.
        let host = host.file("/etc/ssh/keys/lan-a", ED25519).file(
            MAIN_CONFIG,
            "Match Address 10.0.0.0/8\nAuthorizedKeysFile /etc/ssh/keys/lan-%u\n",
        );
        let (files, codes, _) = per_user(&host);
        assert!(
            files.contains(&"/etc/ssh/keys/lan-a".to_string()),
            "{files:?}"
        );
        assert!(codes.contains(&uncertain.to_string()));
        assert!(only_by_user(&["User=a Group b".into(), "all".into()]));
        assert!(!only_by_user(&["User a LocalPort 2222".into()]));
    }

    #[test]
    fn unreadable_and_odd_files() {
        let host = FakeHost::new()
            .file("/etc/passwd", PASSWD)
            // Size 0 is never opened: the fake host asserts it.
            .file("/root/.ssh/authorized_keys", "")
            .file("/root/.ssh/id_rsa", "")
            .file("/root/.ssh/id_ecdsa", "x")
            .error("/root/.ssh/id_ecdsa", HostError::PermissionDenied)
            .error("/root/.ssh/known_hosts", HostError::OutOfScope)
            .file("/root/.ssh/config/x", "a directory")
            .stat_as("/root/.ssh/id_rsa", |s| (s.uid, s.gid) = (None, None));
        let (items, errors, _) = collect_all(&host, 500, 400_000);
        assert_eq!(
            errors,
            ["this agent does not report file owners: uid and gid are unknown"]
        );
        let private = of_kind(&items, "private_key");
        assert_eq!(
            (private.len(), &private[0]["encrypted"], &private[0]["uid"]),
            (1, &Value::Null, &Value::Null)
        );
        let codes = account_codes(&items);
        assert_eq!(
            codes,
            [
                "subdirectories_not_searched",
                "permission_denied",
                "out_of_scope",
                "error"
            ]
        );
    }

    #[test]
    fn private_key_in_every_readable_file_stays_put() {
        let secret = String::from_utf8(openssh_head("none")).unwrap();
        let body = secret.lines().nth(1).unwrap();
        let oneline = secret.replace('\n', " ");
        let mut host = FakeHost::new().file("/etc/passwd", PASSWD).file(
            "/root/.ssh/authorized_keys",
            &format!("{secret}\n{ED25519} {oneline}\ncommand=\"{oneline}\" {ED25519}\n"),
        );
        for name in ["config", "known_hosts", "id_rsa", "backup"] {
            host = host.file(
                &format!("/root/.ssh/{name}"),
                &format!("{secret}Host {oneline}\nUser {oneline}\n"),
            );
        }
        let (items, ..) = collect_all(&host, 500, 400_000);
        let text = serde_json::to_string(&items).unwrap();
        assert!(!text.contains(&body[..16]));
        assert_eq!(of_kind(&items, "private_key").len(), 2);
        assert_eq!(of_kind(&items, "authorized_key").len(), 2);
    }

    #[test]
    fn many_accounts_without_items_end_a_page() {
        let passwd: String = (0..350)
            .map(|i| format!("u{i:03}:x:{i}:1::/h/{i}:/bin/sh\n"))
            .collect();
        let host = FakeHost::new().file("/etc/passwd", &passwd);
        let (items, _, pages) = collect_all(&host, 1000, 700_000);
        assert_eq!((items.len(), pages), (350, 4));
    }

    #[test]
    fn missing_passwd_and_odd_cursors() {
        let page = collect(&FakeHost::new(), &request("", 0, 0));
        assert!(page.done && page.errors[0].starts_with("/etc/passwd"));
        for cursor in [
            "x",
            "::::",
            "9:9:9:z:root",
            "0:999999:0::root",
            "1:99999999999:3:a:root",
            "1:0:0::zzz",
        ] {
            let mut cursor = cursor.to_string();
            for _ in 0..20 {
                let page = collect(&sample(), &request(&cursor, 0, 0));
                cursor = page.next_cursor;
                if page.done {
                    break;
                }
            }
            assert!(cursor.is_empty());
        }
        let c = Cursor {
            user: "a:b".into(),
            step: 2,
            pos: 77,
            line: 5,
            stamp: "1-2".into(),
        };
        assert_eq!(Cursor::parse(&c.format()), c);
    }

    #[test]
    fn every_scope_entry_is_used() {
        let manifest = include_str!("../plugin.yaml");
        let got: Vec<&str> = manifest
            .lines()
            .map(str::trim)
            .filter_map(|l| l.strip_prefix("- /"))
            .collect();
        let want = [
            "etc/passwd",
            "etc/ssh",
            "etc/crypto-policies/back-ends/opensshserver.config",
            "hom?",
            "home/*",
            "roo?",
            "**/.ssh/**",
        ];
        assert_eq!(got, want);
        assert!(manifest.contains("commands: [/usr/sbin/sshd]"));
    }
}
