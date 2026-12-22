//! Command history: the files of shells and prompts, their formats, and
//! pages of what is in them. A plugin says where homes are and which files
//! to look for; the answer is the same on every system.

use crate::host::{read_file, stat_file, Host, HostError};
use crate::text::{cut, decode, decode_lossy, json_len, BOM};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};

const MAX_DIR_ENTRIES: usize = 10_000;
const MAX_FILE_BYTES: usize = 4 << 20;
const DEFAULT_MAX_ENTRIES: usize = 500;
const MAX_ENTRIES_LIMIT: usize = 1000;
const DEFAULT_MAX_BYTES: usize = 400_000;
const MIN_MAX_BYTES: usize = 16_384;
const MAX_MAX_BYTES: usize = 700_000;
const MAX_COMMAND_BYTES: usize = 64 * 1024;
const MAX_ERRORS: usize = 20;
const MAX_ERROR_LEN: usize = 240;

/// Files in a home on Linux and macOS, and what writes them.
pub const HOME_FILES: &[(&str, &str)] = &[
    (".bash_history", "bash"),
    (".zsh_history", "zsh"),
    (".zhistory", "zsh"),
    (".sh_history", "sh"),
    (".ksh_history", "ksh"),
    (".history", "sh"),
    (".local/share/fish/fish_history", "fish"),
    (".config/fish/fish_history", "fish"),
    (".python_history", "python"),
    (".mysql_history", "mysql"),
    (".psql_history", "psql"),
    (".rediscli_history", "redis"),
    (".redis_history", "redis"),
    (".node_repl_history", "node"),
    (".sqlite_history", "sqlite"),
    (".irb_history", "ruby"),
    (".php_history", "php"),
    (".scala_history", "scala"),
    (".ghci_history", "ghci"),
    (".csh_history", "csh"),
    (".tcsh_history", "tcsh"),
];

// ---------- request and answer ----------

#[derive(Deserialize, Default)]
pub struct Request {
    #[serde(default)]
    pub cursor: String,
    #[serde(default)]
    pub max_entries: usize,
    #[serde(default)]
    pub max_bytes: usize,
}

#[derive(Serialize, Clone)]
pub struct Entry {
    pub user: String,
    pub shell: String,
    pub source_path: String,
    /// The place in the file, from 0.
    pub entry_index: usize,
    pub line_no: usize,
    pub timestamp_unix: i64,
    pub command: String,
    pub truncated: bool,
}

#[derive(Serialize)]
pub struct Response {
    pub entries: Vec<Entry>,
    /// "<file>:<entry>", empty when done.
    pub next_cursor: String,
    pub done: bool,
    pub truncated: bool,
    pub files_total: usize,
    pub files_scanned: usize,
    pub errors: Vec<String>,
}

fn parse_cursor(cursor: &str) -> (usize, usize) {
    match cursor.split_once(':') {
        Some((a, b)) => (a.parse().unwrap_or(0), b.parse().unwrap_or(0)),
        None => (0, 0),
    }
}

// ---------- which files ----------

#[derive(Clone)]
pub struct HistoryFile {
    pub path: String,
    pub user: String,
    pub home: String,
    pub shell: &'static str,
}

/// Files are the ones to read, by path and each once.
#[derive(Default)]
pub struct Files(BTreeMap<String, HistoryFile>);

impl Files {
    pub fn add(&mut self, home: &str, user: &str, path: String, shell: &'static str) {
        self.0.entry(path.clone()).or_insert_with(|| HistoryFile {
            path,
            user: user.to_string(),
            home: home.to_string(),
            shell,
        });
    }

    /// add_home adds the files of HOME_FILES, whatever else in the home has
    /// "history" in its name (a HISTFILE of one's own), and the sessions of
    /// zsh, which macOS writes. A home that cannot be listed has only the
    /// first.
    pub fn add_home(&mut self, host: &dyn Host, home: &str, user: &str) {
        for (rel, shell) in HOME_FILES {
            self.add(home, user, format!("{home}/{rel}"), shell);
        }
        self.add_matching(host, home, user, home, "/", guess_shell);
        let sessions = format!("{home}/.zsh_sessions");
        self.add_matching(host, home, user, &sessions, "/", |name| {
            // Not .historynew, a copy the shell works on.
            name.ends_with(".history").then_some("zsh")
        });
    }

    /// add_matching adds the files of a directory that shell_of names a
    /// shell for.
    pub fn add_matching(
        &mut self,
        host: &dyn Host,
        home: &str,
        user: &str,
        dir: &str,
        separator: &str,
        shell_of: fn(&str) -> Option<&'static str>,
    ) {
        let (entries, _) = host.list(dir, MAX_DIR_ENTRIES).unwrap_or_default();
        for e in entries.iter().filter(|e| !e.stat.is_dir) {
            if let Some(shell) = shell_of(&e.name) {
                self.add(home, user, format!("{dir}{separator}{}", e.name), shell);
            }
        }
    }

    pub fn iter(&self) -> impl Iterator<Item = &HistoryFile> {
        self.0.values()
    }
}

/// guess_shell tells the format of a file from a name with "history" in it.
fn guess_shell(name: &str) -> Option<&'static str> {
    let name = name.to_ascii_lowercase();
    if !name.contains("history") {
        return None;
    }
    let known = ["zsh", "bash", "fish", "csh", "ksh"];
    Some(
        known
            .into_iter()
            .find(|s| name.contains(s))
            .unwrap_or("plain"),
    )
}

/// powershell_file is for the directory of PSReadLine: one file per program
/// that has a prompt, ConsoleHost_history.txt for the usual one.
pub fn powershell_file(name: &str) -> Option<&'static str> {
    name.ends_with("_history.txt").then_some("powershell")
}

// ---------- formats ----------

#[derive(Default, Clone, Debug, PartialEq)]
pub struct Parsed {
    pub line_no: usize,
    pub timestamp_unix: i64,
    pub command: String,
}

/// How the commands of zsh and of libedit are read.
#[derive(Clone, Copy, PartialEq)]
pub enum Reading {
    /// As the user typed them.
    Typed,
    /// As the file has them: a zsh command of several lines keeps the
    /// backslashes, without times it is one command per line, and what
    /// libedit encodes stays so. The Linux plugin always did, and other text
    /// would look like new commands to the server.
    Stored,
}

/// parse reads a file of a shell.
pub fn parse(shell: &str, data: &[u8], reading: Reading) -> Vec<Parsed> {
    if reading == Reading::Typed {
        if let Some(rest) = data.strip_prefix(LIBEDIT_HEADER) {
            return parse_libedit(rest);
        }
    }
    match shell {
        "bash" => parse_bash(&decode(data)),
        "zsh" if reading == Reading::Typed => parse_zsh(&decode_zsh(data)),
        "zsh" => parse_zsh_stored(&decode_zsh(data)),
        "fish" => parse_fish(&decode(data)),
        "powershell" => parse_powershell(&decode(data)),
        _ => parse_plain(&decode(data)),
    }
}

/// lines are those that are not blank, with their number.
fn lines(content: &str) -> impl Iterator<Item = (usize, &str)> {
    let numbered = content.lines().enumerate();
    let trimmed = numbered.map(|(i, l)| (i + 1, l.trim_end_matches('\r')));
    trimmed.filter(|(_, l)| !l.trim().is_empty())
}

fn parse_plain(content: &str) -> Vec<Parsed> {
    let entry = |(line_no, l): (usize, &str)| Parsed {
        line_no,
        command: l.to_string(),
        ..Default::default()
    };
    lines(content).map(entry).collect()
}

/// parse_bash: with HISTTIMEFORMAT a "#<time>" line is before each command.
fn parse_bash(content: &str) -> Vec<Parsed> {
    let mut out = Vec::new();
    let mut time = 0;
    for (line_no, line) in lines(content) {
        if let Some(t) = bash_time(line) {
            time = t;
            continue;
        }
        out.push(Parsed {
            line_no,
            timestamp_unix: std::mem::take(&mut time),
            command: line.to_string(),
        });
    }
    out
}

fn bash_time(line: &str) -> Option<i64> {
    let digits = line.strip_prefix('#')?;
    let all = !digits.is_empty() && digits.bytes().all(|c| c.is_ascii_digit());
    all.then(|| digits.parse().ok())?
}

/// decode_zsh undoes how zsh writes the bytes 0, 0x83 to 0xA2: as 0x83 and
/// the byte with bit 0x20 flipped. Most text beyond ASCII has some of them.
/// A line in UTF-8 is as another program wrote it: what zsh changes in UTF-8
/// is none any more.
fn decode_zsh(data: &[u8]) -> String {
    const META: u8 = 0x83;
    let data = data.strip_prefix(BOM).unwrap_or(data);
    let mut out = String::with_capacity(data.len());
    for line in data.split_inclusive(|b| *b == b'\n') {
        if let Ok(s) = std::str::from_utf8(line) {
            out.push_str(s);
            continue;
        }
        let mut plain = Vec::with_capacity(line.len());
        let mut rest = line;
        while let Some((&first, tail)) = rest.split_first() {
            let (byte, used) = match (first, tail) {
                (META, [b, ..]) => (b ^ 0x20, 2),
                _ => (first, 1),
            };
            plain.push(byte);
            rest = &rest[used..];
        }
        out.push_str(&decode_lossy(&plain));
    }
    out
}

/// zsh_time splits ": <start>:<seconds>;<command>", which EXTENDED_HISTORY
/// writes.
fn zsh_time(line: &str) -> Option<(i64, &str)> {
    let (stamp, command) = line.strip_prefix(": ")?.split_once(';')?;
    let (start, seconds) = stamp.split_once(':')?;
    let digits = !seconds.is_empty() && seconds.bytes().all(|c| c.is_ascii_digit());
    digits.then_some((start.parse().ok()?, command))
}

/// parse_zsh: a line that goes on ends with a backslash.
fn parse_zsh(content: &str) -> Vec<Parsed> {
    joined(content, '\\')
        .into_iter()
        .map(|p| match zsh_time(&p.command) {
            Some((time, command)) => Parsed {
                line_no: p.line_no,
                timestamp_unix: time,
                command: command.to_string(),
            },
            None => p,
        })
        .filter(|p| !p.command.trim().is_empty())
        .collect()
}

fn parse_zsh_stored(content: &str) -> Vec<Parsed> {
    let line_of = |l: &str| l.trim_end_matches('\r').to_string();
    if !content.lines().any(|l| zsh_time(&line_of(l)).is_some()) {
        return parse_plain(content);
    }
    let mut out: Vec<Parsed> = Vec::new();
    for (i, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        let (time, command) = zsh_time(line).unwrap_or((0, line));
        match out.last_mut() {
            Some(last) if zsh_time(line).is_none() => {
                last.command.push('\n');
                last.command.push_str(line);
            }
            None if line.trim().is_empty() => {}
            _ => out.push(Parsed {
                line_no: i + 1,
                timestamp_unix: time,
                command: command.to_string(),
            }),
        }
    }
    out
}

/// parse_powershell: PSReadLine writes no times, and a backtick at the end
/// of a line that goes on.
fn parse_powershell(content: &str) -> Vec<Parsed> {
    joined(content, '`')
}

/// joined puts lines that end with mark together with the next.
fn joined(content: &str, mark: char) -> Vec<Parsed> {
    let mut out: Vec<Parsed> = Vec::new();
    let mut open = false;
    for (i, raw) in content.lines().enumerate() {
        let line = raw.trim_end_matches('\r');
        let (text, goes_on) = match line.strip_suffix(mark) {
            Some(text) => (text, true),
            None => (line, false),
        };
        match out.last_mut() {
            Some(last) if open => {
                last.command.push('\n');
                last.command.push_str(text);
            }
            _ if line.trim().is_empty() => continue,
            _ => out.push(Parsed {
                line_no: i + 1,
                command: text.to_string(),
                ..Default::default()
            }),
        }
        open = goes_on;
    }
    out
}

/// parse_fish reads "- cmd: <command>" and "  when: <time>".
fn parse_fish(content: &str) -> Vec<Parsed> {
    let mut out: Vec<Parsed> = Vec::new();
    for (line_no, line) in lines(content) {
        if let Some(command) = line.strip_prefix("- cmd: ") {
            out.push(Parsed {
                line_no,
                command: unescape_fish(command),
                ..Default::default()
            });
        } else if let Some(when) = line.trim_start().strip_prefix("when:") {
            if let Some(last) = out.last_mut() {
                last.timestamp_unix = when.trim().parse().unwrap_or(0);
            }
        }
    }
    out
}

fn unescape_fish(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    let mut chars = s.chars();
    while let Some(c) = chars.next() {
        out.push(match c {
            '\\' => match chars.next() {
                Some('n') => '\n',
                Some('t') => '\t',
                Some('r') => '\r',
                Some(other) => other,
                None => '\\',
            },
            c => c,
        });
    }
    out
}

const LIBEDIT_HEADER: &[u8] = b"_HiStOrY_V2_\n";

/// parse_libedit reads what programs of macOS write instead of readline's
/// format: a command per line, encoded by vis(3).
fn parse_libedit(data: &[u8]) -> Vec<Parsed> {
    let mut out = Vec::new();
    for (i, line) in data.split(|b| *b == b'\n').enumerate() {
        let command = decode_lossy(&unvis(line)).trim_end().to_string();
        if !command.is_empty() {
            out.push(Parsed {
                // The header is line 1.
                line_no: i + 2,
                command,
                ..Default::default()
            });
        }
    }
    out
}

/// unvis undoes \ooo, \\, \M-x (bit 0x80), \^x and \M^x (control
/// characters).
fn unvis(line: &[u8]) -> Vec<u8> {
    let control = |c: u8| if c == b'?' { 0x7f } else { c & 0x1f };
    let mut out = Vec::with_capacity(line.len());
    let mut rest = line;
    while let Some((&first, tail)) = rest.split_first() {
        let (byte, used) = match (first, tail) {
            (b'\\', [a @ b'0'..=b'3', b @ b'0'..=b'7', c @ b'0'..=b'7', ..]) => {
                ((a - b'0') << 6 | (b - b'0') << 3 | (c - b'0'), 4)
            }
            (b'\\', [b'M', b'-', c, ..]) => (c | 0x80, 4),
            (b'\\', [b'M', b'^', c, ..]) => (control(*c) | 0x80, 4),
            (b'\\', [b'^', c, ..]) => (control(*c), 3),
            (b'\\', [b'\\', ..]) => (b'\\', 2),
            _ => (first, 1),
        };
        out.push(byte);
        rest = &rest[used..];
    }
    out
}

// ---------- pages ----------

/// fit makes the entry of a command, cut when it does not fit even alone,
/// and its size. None: it belongs on the next page.
fn fit(p: &Parsed, file: &HistoryFile, index: usize, room: usize) -> Option<(Entry, usize)> {
    let entry_of = |max: usize| {
        let (command, truncated) = cut(&p.command, max);
        Entry {
            user: file.user.clone(),
            shell: file.shell.to_string(),
            source_path: file.path.clone(),
            entry_index: index,
            line_no: p.line_no,
            timestamp_unix: p.timestamp_unix,
            command: command.to_string(),
            truncated,
        }
    };
    let mut max = MAX_COMMAND_BYTES;
    loop {
        let entry = entry_of(max);
        let size = json_len(&entry);
        if size <= room {
            return Some((entry, size));
        }
        if max == 0 {
            return None;
        }
        max /= 2;
    }
}

/// Notes are a page's errors: one for a home that cannot be read.
#[derive(Default)]
pub(crate) struct Notes {
    pub errors: Vec<String>,
    seen: BTreeSet<String>,
}

impl Notes {
    pub fn push(&mut self, key: &str, message: &str) {
        if self.errors.len() < MAX_ERRORS && self.seen.insert(key.to_string()) {
            self.errors.push(cut(message, MAX_ERROR_LEN).0.to_string());
        }
    }

    /// failed says why the file at path was not read, for what is to be
    /// collected. That it is not there is no error.
    pub fn failed(&mut self, home: &str, user: &str, path: &str, what: &str, err: &HostError) {
        match err {
            HostError::NotFound => {}
            HostError::PermissionDenied => self.push(
                &format!("denied {home}"),
                &format!("{home} (user {user}): permission denied, {what} not collected"),
            ),
            HostError::OutOfScope => self.push(
                &format!("scope {home}"),
                &format!(
                    "{path}: outside the plugin's read scope (a symlink out of it?), not read"
                ),
            ),
            HostError::Other(e) => self.push(path, &format!("{path}: {e}")),
        }
    }
}

/// read is a file's content. One without content is not opened: it may be a
/// FIFO, which would block the agent.
pub(crate) fn read(host: &dyn Host, path: &str) -> Result<Vec<u8>, HostError> {
    let size = stat_file(host, path)?.size;
    let (data, more) = match size > MAX_FILE_BYTES as u64 {
        true => (Vec::new(), true),
        false => read_file(host, path, size, MAX_FILE_BYTES)?,
    };
    match more {
        true => Err(HostError::Other(format!(
            "file_too_large: more than {MAX_FILE_BYTES} bytes"
        ))),
        false => Ok(data),
    }
}

/// collect answers one request. Every one of a collection has to get the same
/// files. notes are for the first page.
pub fn collect(
    host: &dyn Host,
    req: &Request,
    files: &Files,
    notes: &[String],
    reading: Reading,
) -> Response {
    let or_default = |v: usize, default: usize| if v == 0 { default } else { v };
    let max_entries = or_default(req.max_entries, DEFAULT_MAX_ENTRIES).min(MAX_ENTRIES_LIMIT);
    let max_bytes =
        or_default(req.max_bytes, DEFAULT_MAX_BYTES).clamp(MIN_MAX_BYTES, MAX_MAX_BYTES);
    let mut said = Notes::default();
    if req.cursor.is_empty() {
        notes.iter().for_each(|n| said.push(n, n));
    }
    let mut page = Response {
        entries: Vec::new(),
        next_cursor: String::new(),
        done: true,
        truncated: false,
        files_total: files.0.len(),
        files_scanned: 0,
        errors: Vec::new(),
    };
    let mut used = 64;
    let (first, mut from) = parse_cursor(&req.cursor);
    'files: for (n, file) in files.0.values().enumerate().skip(first) {
        let start = std::mem::take(&mut from);
        let data = match read(host, &file.path) {
            Ok(data) => data,
            Err(e) => {
                page.truncated |= matches!(&e, HostError::Other(m) if m.contains("too_large"));
                said.failed(&file.home, &file.user, &file.path, "history", &e);
                continue;
            }
        };
        page.files_scanned += 1;
        let parsed = parse(file.shell, &data, reading);
        for (i, p) in parsed.iter().enumerate().skip(start) {
            let room = match page.entries.len() < max_entries {
                true => max_bytes - used,
                false => 0,
            };
            // A command is only cut on a page of its own.
            let fitted = fit(p, file, i, room)
                .filter(|(e, _)| page.entries.is_empty() || !cut_for_room(e, p));
            let Some((entry, size)) = fitted else {
                page.done = false;
                page.next_cursor = format!("{n}:{i}");
                break 'files;
            };
            page.truncated |= entry.truncated;
            used += size;
            page.entries.push(entry);
        }
    }
    page.errors = said.errors;
    page
}

/// cut_for_room: shorter than a command may be anyway.
fn cut_for_room(e: &Entry, p: &Parsed) -> bool {
    e.truncated && e.command.len() < cut(&p.command, MAX_COMMAND_BYTES).0.len()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fake::FakeHost;

    // Written by the programs themselves: bash 5.2, zsh 5.9, fish 3.7,
    // PSReadLine 2.3.5 in pwsh 7.4, and libedit's history_save.
    const BASH: &[u8] = include_bytes!("../testdata/history/bash");
    const ZSH: &[u8] = include_bytes!("../testdata/history/zsh_extended");
    const ZSH_PLAIN: &[u8] = include_bytes!("../testdata/history/zsh_plain");
    const FISH: &[u8] = include_bytes!("../testdata/history/fish");
    const POWERSHELL: &[u8] = include_bytes!("../testdata/history/powershell");
    const LIBEDIT: &[u8] = include_bytes!("../testdata/history/libedit");

    fn commands(shell: &str, data: &[u8], reading: Reading) -> Vec<String> {
        let parsed = parse(shell, data, reading);
        parsed.into_iter().map(|p| p.command).collect()
    }

    #[test]
    fn real_zsh() {
        let want = [
            "echo één 日本語 Ä 😀",
            "for i in 1 2; do\necho $i\ndone",
            "echo a \\\nb",
            // zsh adds the space, so that the line does not go on.
            "echo ends\\\\\\\\ ",
            "echo \"tab\\there\"",
            "exit",
        ];
        assert_eq!(commands("zsh", ZSH, Reading::Typed), want);
        assert_eq!(commands("zsh", ZSH_PLAIN, Reading::Typed), want);
        let parsed = parse("zsh", ZSH, Reading::Typed);
        assert_eq!(
            (parsed[2].line_no, parsed[2].timestamp_unix),
            (5, 1797965539)
        );

        let stored = commands("zsh", ZSH, Reading::Stored);
        assert_eq!(
            stored[..2],
            [want[0], "for i in 1 2; do\\\necho $i\\\ndone"]
        );
        assert_eq!(stored.len(), want.len());
        let stored = commands("zsh", ZSH_PLAIN, Reading::Stored);
        assert_eq!(stored[..3], [want[0], "for i in 1 2; do\\", "echo $i\\"]);
    }

    #[test]
    fn zsh_lines_of_other_programs_are_not_decoded() {
        // E3 83 A0 has the byte that zsh puts before a changed one.
        assert_eq!(
            commands("zsh", "echo ム\n".as_bytes(), Reading::Stored),
            ["echo ム"]
        );
        // At the end of a file that was cut.
        assert_eq!(
            commands("zsh", b"echo \x83", Reading::Stored),
            ["echo \u{fffd}"]
        );
    }

    #[test]
    fn real_bash_and_fish() {
        let got = parse("bash", BASH, Reading::Typed);
        assert_eq!(got.len(), 4);
        assert_eq!(got[1].command, "echo één 日本語");
        assert_eq!((got[1].line_no, got[1].timestamp_unix), (4, 1797965596));

        let got = parse("fish", FISH, Reading::Typed);
        let texts: Vec<_> = got.iter().map(|p| p.command.as_str()).collect();
        let want = [
            "echo één 日本語 Ä 😀",
            "for i in 1 2\necho $i\nend",
            "echo a\\\\nb",
            "printf \"x\\ty\"",
            "exit",
        ];
        assert_eq!(texts, want);
        assert_eq!((got[1].line_no, got[1].timestamp_unix), (3, 1797965549));
    }

    #[test]
    fn real_powershell() {
        let got = parse("powershell", POWERSHELL, Reading::Typed);
        let texts: Vec<_> = got
            .iter()
            .map(|p| (p.line_no, p.command.as_str()))
            .collect();
        // A line with $env:MY_TOKEN was typed too: PSReadLine left it out.
        let want = [
            (1, "echo \"één 日本語\""),
            (2, "1..2 | % {\n$_\n}"),
            (5, "\"a`\"b\""),
            (6, "echo tick\nnext"),
            (8, "exit"),
        ];
        assert_eq!(texts, want);
        // As on Windows.
        let crlf = b"\xef\xbb\xbfa {`\r\n}\r\n\r\nb\r\n";
        assert_eq!(
            commands("powershell", crlf, Reading::Typed),
            ["a {\n}", "b"]
        );
    }

    #[test]
    fn real_libedit() {
        let want = [
            "select 1;",
            "select 'a\\b', 'één';",
            "create table t (\n  a int);",
        ];
        assert_eq!(commands("sqlite", LIBEDIT, Reading::Typed), want);
        assert_eq!(
            commands("sqlite", LIBEDIT, Reading::Stored)[1],
            "select\\0401;\\012"
        );
        assert_eq!(unvis(b"\\^A\\M^A\\^?\\x\\"), b"\x01\x81\x7f\\x\\");
    }

    fn collect_all(
        host: &FakeHost,
        files: &Files,
        max_entries: usize,
    ) -> (Vec<Entry>, Vec<String>) {
        let (mut entries, mut errors) = (vec![], vec![]);
        let mut req = Request {
            max_entries,
            max_bytes: 1,
            ..Default::default()
        };
        loop {
            let page = collect(host, &req, files, &["a note".into()], Reading::Typed);
            assert!(serde_json::to_string(&page.entries).unwrap().len() <= MIN_MAX_BYTES);
            entries.extend(page.entries);
            errors.extend(page.errors);
            if page.done {
                return (entries, errors);
            }
            assert_ne!(page.next_cursor, req.cursor);
            req.cursor = page.next_cursor;
        }
    }

    #[test]
    fn pages_have_every_entry_once() {
        let long = "x".repeat(20_000);
        let lines: String = (0..60)
            .map(|i| format!("echo {i} {}\n", "y".repeat(900)))
            .collect();
        let host = FakeHost::new(|_| true)
            .file("/h/a/.bash_history", &format!("one\n{long}\ntwo\n"))
            .file("/h/a/.my_zsh_history", ": 5:0;three\n")
            .file("/h/a/.zsh_sessions/1.history", "four\n")
            .file("/h/a/.zsh_sessions/1.historynew", "four\n")
            .file("/h/a/.sh_history", &lines)
            .file("/h/a/.psql_history", "");
        let mut files = Files::default();
        files.add_home(&host, "/h/a", "a");
        for max in [1, 7, 500] {
            let (got, errors) = collect_all(&host, &files, max);
            assert_eq!(errors, ["a note"]);
            assert_eq!(got.len(), 3 + 1 + 1 + 60, "pages of {max}");
            assert!(got[1].truncated && got[1].command.len() > 7_000);
            assert_eq!(got.iter().filter(|e| e.truncated).count(), 1);
            assert_eq!((got[2].entry_index, got[2].line_no), (2, 3));
            let zsh: Vec<_> = got.iter().filter(|e| e.shell == "zsh").collect();
            assert_eq!(
                (zsh[0].command.as_str(), zsh[0].timestamp_unix),
                ("three", 5)
            );
        }
    }

    #[test]
    fn what_cannot_be_read_is_said_once_per_home() {
        let denied = HostError::PermissionDenied;
        let host = FakeHost::new(|p| !p.starts_with("/secret"))
            .error("/h/a/.bash_history", denied.clone())
            .error("/h/a/.zsh_history", denied)
            .link("/h/b/.bash_history", "/secret/x")
            .stat_as("/h/c/.bash_history", |s| {
                (s.size, s.is_dir) = (5 << 20, false)
            });
        let mut files = Files::default();
        for user in ["a", "b", "c"] {
            files.add_home(&host, &format!("/h/{user}"), user);
        }
        let page = collect(&host, &Request::default(), &files, &[], Reading::Typed);
        assert!(page.done && page.truncated);
        let want = [
            "/h/a (user a): permission denied, history not collected",
            "/h/b/.bash_history: outside the plugin's read scope (a symlink out of it?), not read",
            "/h/c/.bash_history: file_too_large: more than 4194304 bytes",
        ];
        assert_eq!(page.errors, want);
    }
}
