//! What a page holds.

use collector::source::Count;
use collector::text::{clean, Warning, MAX_PATH};
use serde::Serialize;

#[derive(Serialize, Debug, Clone)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    File(Box<File>),
    Count(Count),
    Warning(Warning),
}

pub type Source<'a> = collector::source::Source<'a, Item>;

/// A file that is there to hold a credential, or may hold one.
#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct File {
    pub kind: &'static str,
    /// Whose home it is in, empty for the files of the system.
    pub user: String,
    pub path: String,
    /// The name says it holds a credential; else it only may.
    pub certain: bool,
    /// The account that owns it, empty when there is none.
    pub owner: String,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
    pub mode: u32,
    pub size: u64,
    pub mtime_unix: i64,
    /// The directory that lets no other user in.
    pub closed_by: String,
    /// The mode of a directory above is not known: it may be closed.
    pub dirs_unknown: bool,
    pub flags: Vec<&'static str>,
}

impl From<File> for Item {
    fn from(mut f: File) -> Self {
        f.path = clean(&f.path, MAX_PATH);
        f.closed_by = clean(&f.closed_by, MAX_PATH);
        Item::File(Box::new(f))
    }
}
impl From<Count> for Item {
    fn from(c: Count) -> Self {
        Item::Count(c)
    }
}
impl From<Warning> for Item {
    fn from(w: Warning) -> Self {
        Item::Warning(w)
    }
}
