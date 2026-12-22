//! What a page holds.

use collector::source::Count;
use collector::text::{clean, Warning, MAX_PATH};
use serde::Serialize;

const MAX_NAME: usize = 256;

#[derive(Serialize, Debug, Clone)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Repository(Box<Repository>),
    Count(Count),
    Warning(Warning),
}

pub type Source<'a> = collector::source::Source<'a, Item>;

#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Repository {
    /// normal, bare or worktree.
    #[serde(rename = "type")]
    pub kind: &'static str,
    pub path: String,
    /// The repository a worktree belongs to.
    pub main: String,
    /// Whose home it is in, empty elsewhere.
    pub user: String,
    /// The account that owns it, empty when there is none.
    pub owner: String,
    pub uid: Option<u32>,
    pub mode: u32,
    /// Empty when a commit is checked out and no branch.
    pub branch: String,
    /// Empty when there is none yet.
    pub commit: String,
    pub upstream: String,
    /// The branch is at the commit its upstream had at the last fetch.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub in_sync: Option<bool>,
    /// What was begun and not ended: merge, rebase, ...
    pub state: &'static str,
    pub remotes: Vec<Remote>,
    pub flags: Vec<&'static str>,
    /// When HEAD last moved.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub changed_unix: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub fetched_unix: Option<i64>,
}

#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Remote {
    pub name: String,
    /// Without user name, password, query and fragment.
    pub url: String,
    /// The configuration has a password or token in it.
    pub credential: bool,
}

impl From<Repository> for Item {
    fn from(mut r: Repository) -> Self {
        for path in [&mut r.path, &mut r.main] {
            *path = clean(path, MAX_PATH);
        }
        for name in [&mut r.branch, &mut r.upstream] {
            *name = clean(name, MAX_NAME);
        }
        for remote in &mut r.remotes {
            remote.name = clean(&remote.name, MAX_NAME);
            remote.url = clean(&remote.url, MAX_PATH);
        }
        Item::Repository(Box::new(r))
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
