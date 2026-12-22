//! /etc/sudoers and what it includes: who may run what as whom.

use crate::entry::Entry;
use crate::flags;
use crate::source::Source;
use collector::host::Stat;
use collector::text::LineSet;

const MAX_FILES: usize = 500;
const MAX_RULES: usize = 2000;
/// Then sudo asks for the password of the target, so a rule for everyone
/// lets nobody in who does not know it.
const OTHER_PASSWORD: &[&str] = &["targetpw", "rootpw", "runaspw"];

pub fn collect(src: &mut Source, path: &str) {
    let mut files = Vec::new();
    read(src, path, &mut files);
    let asks_other = files.iter().flat_map(|f| &f.rules).any(|r| {
        r.name == "Defaults"
            && r.settings
                .iter()
                .any(|s| OTHER_PASSWORD.contains(&s.as_str()))
    });
    let (mut listed, mut left_out) = (0, 0);
    for f in files {
        let mut malformed = LineSet::default();
        for rule in f.rules {
            if rule.malformed {
                malformed.add(rule.line);
            } else if listed == MAX_RULES {
                left_out += 1;
            } else {
                listed += 1;
                src.push(rule.entry(&f.path, &f.stat, asks_other));
            }
        }
        let mut notes = Vec::new();
        malformed.warn(
            "malformed_lines",
            &f.path,
            "lines not understood",
            &mut notes,
        );
        for w in notes {
            src.warn(w.code, &w.path, w.line, &w.message);
        }
    }
    if left_out > 0 {
        let msg = format!("{left_out} rules not listed, over {MAX_RULES}");
        src.warn("too_many_entries", path, 0, &msg);
    }
}

struct File {
    path: String,
    stat: Stat,
    rules: Vec<Rule>,
}

/// read adds a file and what it includes, each file once.
fn read(src: &mut Source, path: &str, files: &mut Vec<File>) {
    if files.iter().any(|f| f.path == path) {
        return;
    }
    if files.len() == MAX_FILES {
        src.warn("not_read", path, 0, "not read: over 500 sudoers files");
        return;
    }
    let Some(stat) = src.file(path) else {
        if !files.is_empty() {
            src.warn("missing", path, 0, "included, but not read");
        }
        return;
    };
    let text = src.text(path, &stat).unwrap_or_default();
    let mut includes = Vec::new();
    let mut rules = Vec::new();
    for (line, text) in logical_lines(&text) {
        match parse_include(&text) {
            Some((dir, target)) => includes.push((line, dir, target)),
            None => rules.extend(parse_line(line, &text)),
        }
    }
    files.push(File {
        path: path.to_string(),
        stat,
        rules,
    });
    for (line, dir, target) in includes {
        if target.contains("%h") {
            src.warn(
                "not_read",
                path,
                line,
                "includes a file named after the host, not read",
            );
            continue;
        }
        let parent = path.rsplit_once('/').map_or("", |(p, _)| p);
        let target = match target.starts_with('/') {
            true => target,
            false => format!("{parent}/{target}"),
        };
        if !dir {
            read(src, &target, files);
            continue;
        }
        let target = target.trim_end_matches('/');
        for e in src.list(target, MAX_FILES) {
            // As sudo does: not "x.dpkg-old" or "x~".
            if !e.stat.is_dir && !e.name.contains('.') && !e.name.ends_with('~') {
                read(src, &format!("{target}/{}", e.name), files);
            }
        }
    }
}

/// logical_lines joins continued lines and drops comments and blanks.
fn logical_lines(text: &str) -> Vec<(usize, String)> {
    let mut out = Vec::new();
    let mut lines = text.lines().enumerate();
    while let Some((i, first)) = lines.next() {
        let mut line = first.to_string();
        while line.ends_with('\\') {
            line.pop();
            match lines.next() {
                Some((_, more)) => line.push_str(more.trim_start()),
                None => break,
            }
        }
        let line = strip_comment(&line).trim();
        if !line.is_empty() {
            out.push((i + 1, line.to_string()));
        }
    }
    out
}

/// strip_comment: "#1000" is a user ID and "#include" a directive.
fn strip_comment(line: &str) -> &str {
    if line.trim_start().starts_with("#include") {
        return line;
    }
    let mut quoted = false;
    let mut escaped = false;
    for (i, c) in line.char_indices() {
        let id = line[i + c.len_utf8()..]
            .trim_start_matches('-')
            .starts_with(|c: char| c.is_ascii_digit());
        match c {
            _ if escaped => escaped = false,
            '\\' => escaped = true,
            '"' => quoted = !quoted,
            '#' if !quoted && !id => return &line[..i],
            _ => {}
        }
    }
    line
}

/// parse_include returns whether it is a directory, and the path.
fn parse_include(line: &str) -> Option<(bool, String)> {
    let line = line.strip_prefix(['#', '@'])?;
    let (word, path) = line.split_once(char::is_whitespace)?;
    let path = path.trim().trim_matches('"').replace('\\', "");
    match word {
        "include" => Some((false, path)),
        "includedir" => Some((true, path)),
        _ => None,
    }
}

#[derive(Default, Debug)]
struct Rule {
    line: usize,
    malformed: bool,
    who: String,
    name: String,
    /// Of a Defaults line: the names, never the values.
    settings: Vec<String>,
    /// "(run as) TAG:" and the command.
    commands: Vec<(String, String)>,
}

fn parse_line(line: usize, text: &str) -> Vec<Rule> {
    let first = text.split(char::is_whitespace).next().unwrap_or("");
    let rules = if first.starts_with("Defaults") {
        vec![parse_defaults(text)]
    } else if matches!(
        first,
        "User_Alias" | "Runas_Alias" | "Host_Alias" | "Cmnd_Alias" | "Cmd_Alias"
    ) {
        parse_aliases(first, &text[first.len()..])
    } else {
        parse_rule(text)
    };
    let at = |mut r: Rule| {
        r.line = line;
        r
    };
    match rules.is_empty() {
        true => vec![at(Rule {
            malformed: true,
            ..Default::default()
        })],
        false => rules.into_iter().map(at).collect(),
    }
}

/// split_list splits at a separator that is not escaped, quoted or in
/// parentheses.
fn split_list(s: &str, sep: char) -> Vec<&str> {
    let mut out = Vec::new();
    let (mut start, mut depth, mut quoted, mut escaped) = (0, 0usize, false, false);
    for (i, c) in s.char_indices() {
        match c {
            _ if escaped => escaped = false,
            '\\' => escaped = true,
            '"' => quoted = !quoted,
            '(' if !quoted => depth += 1,
            ')' if !quoted => depth = depth.saturating_sub(1),
            c if c == sep && !quoted && depth == 0 => {
                out.push(s[start..i].trim());
                start = i + c.len_utf8();
            }
            _ => {}
        }
    }
    out.push(s[start..].trim());
    out
}

fn parse_defaults(text: &str) -> Rule {
    let text = &text["Defaults".len()..];
    let (who, settings) = match text.starts_with(char::is_whitespace) {
        true => ("", text),
        // Defaults:user, Defaults@host, Defaults>runas, Defaults!command.
        false => text.split_once(char::is_whitespace).unwrap_or((text, "")),
    };
    let name = |s: &str| {
        let end = s.find(['=', '+', '-', ' ']).unwrap_or(s.len());
        s[..end].to_string()
    };
    let settings: Vec<String> = split_list(settings, ',').into_iter().map(name).collect();
    Rule {
        who: who.to_string(),
        name: "Defaults".into(),
        commands: vec![("Defaults".into(), settings.join(", "))],
        settings,
        ..Default::default()
    }
}

fn parse_aliases(kind: &str, text: &str) -> Vec<Rule> {
    let mut out: Vec<Rule> = Vec::new();
    for def in split_list(text, ':') {
        match def.split_once('=') {
            Some((name, members)) if is_alias(name.trim()) => out.push(Rule {
                name: format!("{kind} {}", name.trim()),
                commands: split_list(members, ',')
                    .into_iter()
                    .map(|m| (kind.to_string(), m.to_string()))
                    .collect(),
                ..Default::default()
            }),
            // "sha256:... /bin/x" is part of the list before it.
            _ => match out.last_mut().and_then(|r| r.commands.last_mut()) {
                Some((_, member)) => *member = format!("{member}:{def}"),
                None => return Vec::new(),
            },
        }
    }
    out
}

fn is_alias(name: &str) -> bool {
    name.starts_with(|c: char| c.is_ascii_uppercase())
        && name
            .chars()
            .all(|c| c.is_ascii_uppercase() || c.is_ascii_digit() || c == '_')
}

fn parse_rule(text: &str) -> Vec<Rule> {
    let Some((left, right)) = split_assignment(text) else {
        return Vec::new();
    };
    // "ann, bob  web1, web2": the hosts start after the last blank that
    // no comma is next to.
    let blank = left.char_indices().rev().find(|(i, c)| {
        c.is_whitespace()
            && !left[..*i].trim_end().ends_with(',')
            && !left[*i..].trim_start().starts_with(',')
            && !left[..*i].ends_with('\\')
    });
    let Some((at, _)) = blank else {
        return Vec::new();
    };
    let who = left[..at].trim();
    let mut hosts = left[at..].trim();
    let mut rest = right;
    let mut out = Vec::new();
    loop {
        // "who h1 = cmds : h2 = cmds"
        let next = rest.match_indices(" : ").find_map(|(i, sep)| {
            let after = &rest[i + sep.len()..];
            let (h, r) = split_assignment(after)?;
            (!h.contains('/')).then_some((i, h.trim(), r))
        });
        let commands = parse_commands(next.map_or(rest, |(i, ..)| &rest[..i]));
        if commands.is_empty() {
            return Vec::new();
        }
        out.push(Rule {
            who: who.to_string(),
            name: hosts.to_string(),
            commands,
            ..Default::default()
        });
        match next {
            Some((_, h, r)) => (hosts, rest) = (h, r),
            None => return out,
        }
    }
}

/// split_assignment splits at the first '=' that is not escaped or quoted.
fn split_assignment(s: &str) -> Option<(&str, &str)> {
    let left = *split_list(s, '=').first()?;
    let at = left.as_ptr() as usize - s.as_ptr() as usize + left.len();
    let eq = at + s[at..].find('=')?;
    Some((left, &s[eq + 1..]))
}

/// parse_commands gives each command the run-as list and the tags in
/// front of it, which hold until others are given.
fn parse_commands(list: &str) -> Vec<(String, String)> {
    let mut runas = String::new();
    let mut tags: Vec<&str> = Vec::new();
    let mut out = Vec::new();
    for item in split_list(list, ',') {
        let mut item = item;
        if item.starts_with('(') {
            let Some(end) = item.find(')') else {
                return Vec::new();
            };
            runas = item[..=end].to_string();
            item = item[end + 1..].trim_start();
        }
        while let Some((tag, rest)) = item.split_once(':').filter(|(t, _)| is_alias(t.trim())) {
            let tag = tag.trim();
            let opposite =
                |t: &str| t.strip_prefix("NO") == Some(tag) || tag.strip_prefix("NO") == Some(t);
            tags.retain(|t| *t != tag && !opposite(t));
            tags.push(tag);
            item = rest.trim_start();
        }
        if item.is_empty() {
            return Vec::new();
        }
        let mut directive = vec![runas.clone()];
        directive.extend(tags.iter().map(|t| t.to_string()));
        directive.retain(|d| !d.is_empty());
        out.push((directive.join(" "), item.to_string()));
    }
    out
}

/// as_root says whether a run-as list, "(users : groups)", has root in it.
fn as_root(directive: &str) -> bool {
    let Some(list) = directive.strip_prefix('(') else {
        return true;
    };
    let users = list.split([')', ':']).next().unwrap_or("");
    users
        .split(',')
        .any(|u| matches!(u.trim(), "ALL" | "root" | "#0"))
}

impl Rule {
    fn flags(&self, asks_other: bool) -> Vec<&'static str> {
        let mut out = Vec::new();
        if self.settings.iter().any(|s| s == "!authenticate") {
            out.push(flags::SUDO_NO_AUTHENTICATION);
        }
        if self.name == "Defaults"
            || self.name.contains("_Alias ")
            || matches!(self.who.as_str(), "root" | "#0")
        {
            return out;
        }
        let allowed = || self.commands.iter().filter(|(_, c)| !c.starts_with('!'));
        let free = |d: &str| d.split(' ').any(|t| t == "NOPASSWD");
        if allowed().any(|(d, c)| c == "ALL" && free(d) && as_root(d)) {
            out.push(flags::SUDO_ALL_WITHOUT_PASSWORD);
        } else if allowed().any(|(d, _)| free(d)) {
            out.push(flags::SUDO_COMMAND_WITHOUT_PASSWORD);
        }
        if self.who == "ALL" && !asks_other && allowed().next().is_some() {
            out.push(flags::SUDO_EVERYONE);
        }
        let all = self.commands.iter().any(|(_, c)| c == "ALL");
        if all && self.commands.iter().any(|(_, c)| c.starts_with('!')) {
            out.push(flags::SUDO_NEGATED_COMMAND);
        }
        out
    }

    fn entry(self, path: &str, st: &Stat, asks_other: bool) -> Entry {
        let mut e = Entry::new("sudo", path, st)
            .commands(self.commands.iter().map(|(d, c)| (d.as_str(), c.as_str())))
            .check_file(st, None);
        for flag in self.flags(asks_other) {
            flags::add(&mut e.flags, flag, 0);
        }
        Entry {
            line: self.line,
            user: self.who,
            name: self.name,
            trigger: "sudo",
            ..e
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::entry::{too_large, Item};
    use collector::fake::FakeHost;
    use collector::page::Page;

    fn rules(text: &str) -> Vec<Rule> {
        let lines = logical_lines(text);
        lines.iter().flat_map(|(n, l)| parse_line(*n, l)).collect()
    }

    fn pairs(r: &Rule) -> Vec<(&str, &str)> {
        r.commands
            .iter()
            .map(|(d, c)| (d.as_str(), c.as_str()))
            .collect()
    }

    #[test]
    fn rules_and_their_commands() {
        let got = rules(
            "ann,  %web  h1, h2 = (www : www) NOPASSWD: /bin/a -x\\, y, SETENV: /bin/b, PASSWD: (root) /bin/c # no\n\
             #1000 ALL=(ALL:ALL) ALL, !/bin/sh : db = sha256:abc= /bin/d\n",
        );
        assert_eq!(
            (got[0].who.as_str(), got[0].name.as_str()),
            ("ann,  %web", "h1, h2")
        );
        assert_eq!(
            pairs(&got[0]),
            [
                ("(www : www) NOPASSWD", "/bin/a -x\\, y"),
                ("(www : www) NOPASSWD SETENV", "/bin/b"),
                ("(www : www) SETENV PASSWD", "(root) /bin/c"),
            ]
        );
        assert_eq!((got[1].who.as_str(), got[1].line), ("#1000", 2));
        assert_eq!(
            pairs(&got[1]),
            [("(ALL:ALL)", "ALL"), ("(ALL:ALL)", "!/bin/sh")]
        );
        assert_eq!((got[2].who.as_str(), got[2].name.as_str()), ("#1000", "db"));
        assert_eq!(pairs(&got[2]), [("", "sha256:abc= /bin/d")]);
    }

    #[test]
    fn defaults_and_aliases() {
        let got = rules(
            "Defaults env_reset, badpass_message=\"s3cret, x\", secure_path=\"/bin:/x\"\n\
             Defaults:ann !authenticate\n\
             Cmnd_Alias A = /bin/a, /bin/b : B_2 = sha224:aa /bin/c\n",
        );
        assert_eq!(
            pairs(&got[0]),
            [("Defaults", "env_reset, badpass_message, secure_path")]
        );
        assert!(!format!("{got:?}").contains("s3cret"));
        assert_eq!(
            (got[1].who.as_str(), got[1].flags(false)),
            (":ann", vec![flags::SUDO_NO_AUTHENTICATION])
        );
        assert_eq!(got[2].name, "Cmnd_Alias A");
        assert_eq!(
            pairs(&got[2]),
            [("Cmnd_Alias", "/bin/a"), ("Cmnd_Alias", "/bin/b")]
        );
        assert_eq!(pairs(&got[3]), [("Cmnd_Alias", "sha224:aa /bin/c")]);
    }

    #[test]
    fn what_is_flagged() {
        for (text, want) in [
            ("root ALL=(ALL) NOPASSWD: ALL", &[][..]),
            ("%sudo ALL=(ALL:ALL) ALL", &[]),
            (
                "ann ALL=(ALL) NOPASSWD:ALL",
                &[flags::SUDO_ALL_WITHOUT_PASSWORD],
            ),
            (
                "ann ALL = NOPASSWD: ALL",
                &[flags::SUDO_ALL_WITHOUT_PASSWORD],
            ),
            (
                "ann ALL=(pg) NOPASSWD: ALL",
                &[flags::SUDO_COMMAND_WITHOUT_PASSWORD],
            ),
            (
                "ann ALL=(ALL) NOPASSWD: /bin/a, PASSWD: ALL",
                &[flags::SUDO_COMMAND_WITHOUT_PASSWORD],
            ),
            ("ALL ALL=(ALL) ALL", &[flags::SUDO_EVERYONE]),
            ("ann ALL=ALL, !/bin/sh", &[flags::SUDO_NEGATED_COMMAND]),
        ] {
            assert_eq!(rules(text)[0].flags(false), want, "{text}");
        }
        assert!(rules("ALL ALL=(ALL) ALL")[0].flags(true).is_empty());
        for text in [
            "hunter2",
            "ann ALL",
            "ann ALL =",
            "ann ALL=(root ALL",
            "User_Alias = x",
            "=",
            "é =",
        ] {
            assert!(rules(text)[0].malformed, "{text}");
        }
    }

    #[test]
    fn includes_are_followed_once() {
        let host = FakeHost::new(|p| p.starts_with("/etc/sudoers"))
            .file("/etc/sudoers", "@includedir /etc/sudoers.d\n#include /etc/sudoers\n@include /opt/x\nhunter2\nann ALL=ALL\n")
            .file("/etc/sudoers.d/a", "Defaults targetpw\nALL ALL=(ALL) ALL\n")
            .file("/etc/sudoers.d/a.old", "old ALL=ALL\n")
            .stat_as("/etc/sudoers.d/a", |st| st.mode = 0o446);
        let page = Page::new(&host, 0, 0, too_large);
        let mut src = Source::new(&page);
        collect(&mut src, "/etc/sudoers");
        let got = format!("{:?}", src.items);
        let entries = src.items.iter().filter(|i| matches!(i, Item::Entry(_)));
        assert_eq!(entries.count(), 3, "{got}");
        for want in [
            "outside the plugin's read scope",
            "1 lines not understood: line 4",
            "writable_by_everyone",
        ] {
            assert!(got.contains(want), "{want}: {got}");
        }
        assert!(
            !got.contains("hunter2") && !got.contains("sudo_everyone"),
            "{got}"
        );
    }
}
