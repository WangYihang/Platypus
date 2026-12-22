//! What a page holds.

use crate::flags::{self, Flag};
use collector::accounts::Account;
use collector::host::Stat;
use collector::text::{clean, Clean, Warning, MAX_PATH};
use serde::Serialize;

pub const MAX_COMMANDS: usize = 50;
const MAX_COMMAND: usize = 4096;
const MAX_COMMANDS_BYTES: usize = 64 * 1024;
const MAX_TEXT: usize = 512;

#[derive(Serialize, Debug, Clone)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Entry(Box<Entry>),
    /// Something left out on purpose, and how much of it.
    Count {
        name: &'static str,
        value: usize,
    },
    Warning(Warning),
}

/// One thing that starts by itself, or one sudoers rule.
#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Entry {
    pub kind: &'static str,
    /// "system" or "user": whose configuration it is.
    pub scope: &'static str,
    /// Who it runs as, empty when that is each user. For a sudoers rule,
    /// who may use sudo.
    pub user: String,
    pub path: String,
    #[serde(skip_serializing_if = "is_zero")]
    pub line: usize,
    pub name: String,
    pub trigger: &'static str,
    /// As written in the file, or what starts the unit.
    pub schedule: String,
    /// When an at job runs.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub at_unix: Option<i64>,
    pub commands: Vec<Command>,
    pub enabled: bool,
    #[serde(flatten)]
    pub file: FileInfo,
    /// Other files that make it what it is: drop-ins, and the service of
    /// a timer.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub other_files: Vec<String>,
    pub flags: Vec<Flag>,
    /// Something above was cut or left out.
    pub truncated: bool,
}

fn is_zero(n: &usize) -> bool {
    *n == 0
}

#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Command {
    pub directive: String,
    pub command: String,
}

#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct FileInfo {
    pub mtime_unix: i64,
    pub size: u64,
    pub mode: u32,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

impl From<&Stat> for FileInfo {
    fn from(st: &Stat) -> Self {
        FileInfo {
            mtime_unix: st.mtime_unix,
            size: st.size,
            mode: st.mode,
            uid: st.uid,
            gid: st.gid,
        }
    }
}

impl Entry {
    pub fn new(kind: &'static str, path: &str, st: &Stat) -> Self {
        Entry {
            kind,
            scope: "system",
            user: "root".into(),
            path: path.to_string(),
            name: crate::shell::base(path).to_string(),
            file: st.into(),
            enabled: true,
            ..Default::default()
        }
    }

    pub fn of(mut self, owner: Option<&Account>) -> Self {
        if let Some(a) = owner {
            self.scope = "user";
            self.user = a.user.clone();
        }
        self
    }

    /// commands sets what it runs, in full; finish cuts it.
    pub fn commands<'a>(mut self, commands: impl IntoIterator<Item = (&'a str, &'a str)>) -> Self {
        for (directive, command) in commands {
            self.commands.push(Command {
                directive: directive.to_string(),
                command: command.to_string(),
            });
        }
        self
    }

    /// check_commands flags what the commands do.
    pub fn check_commands(mut self) -> Self {
        let as_root = self.user == "root";
        for c in &self.commands {
            // What systemd allows before a command.
            let command = c.command.trim_start_matches(['-', '@', ':', '+', '!', '|']);
            for flag in flags::check_command(command, as_root) {
                flags::add(&mut self.flags, flag, 0);
            }
        }
        self
    }

    /// check_file flags a file that somebody else than its user can
    /// change: owner is None for the files of the system.
    pub fn check_file(mut self, st: &Stat, owner: Option<&Account>) -> Self {
        let is_owner = |id: Option<u32>, own: fn(&Account) -> Option<u32>| {
            id.is_none() || id == Some(0) || owner.is_some_and(|a| own(a).is_none() || own(a) == id)
        };
        if st.mode & 0o002 != 0 {
            flags::add(&mut self.flags, flags::WRITABLE_BY_EVERYONE, 0);
        } else if st.mode & 0o020 != 0 && !is_owner(st.gid, |a| a.gid) {
            flags::add(&mut self.flags, flags::WRITABLE_BY_GROUP, 0);
        }
        if !is_owner(st.uid, |a| a.uid) {
            flags::add(&mut self.flags, flags::OWNED_BY_OTHER, 0);
        }
        self
    }

    /// finish bounds and cleans the text for the reply.
    pub fn finish(mut self) -> Item {
        let mut text = Clean::new(MAX_COMMANDS_BYTES);
        self.truncated |= self.commands.len() > MAX_COMMANDS;
        self.commands.truncate(MAX_COMMANDS);
        for c in &mut self.commands {
            c.directive = text.text(&c.directive, MAX_TEXT);
            c.command = text.text(&c.command, MAX_COMMAND);
        }
        self.truncated |= text.truncated;
        for s in [&mut self.user, &mut self.name, &mut self.schedule] {
            *s = clean(s, MAX_TEXT);
        }
        self.path = clean(&self.path, MAX_PATH);
        self.truncated |= self.other_files.len() > MAX_COMMANDS;
        self.other_files.truncate(MAX_COMMANDS);
        for f in &mut self.other_files {
            *f = clean(f, MAX_PATH);
        }
        Item::Entry(Box::new(self))
    }
}

/// too_large replaces an item that does not fit a page.
pub fn too_large(item: &Item) -> Item {
    let (path, line) = match item {
        Item::Entry(e) => (e.path.as_str(), e.line),
        Item::Warning(w) => (w.path.as_str(), w.line),
        Item::Count { .. } => ("", 0),
    };
    let msg = "not listed: too large for a page of this size";
    Item::Warning(Warning::new("entry_too_large", path, line, msg))
}
