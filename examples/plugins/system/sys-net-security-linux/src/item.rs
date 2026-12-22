//! What a page holds.

use collector::source::Count;
use collector::text::Warning;
use serde::Serialize;

#[derive(Serialize, Debug, Clone, PartialEq)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Listener(Listener),
    Resolver(Resolver),
    ResolverFile(ResolverFile),
    Setting(Setting),
    Certificate(Certificate),
    Count(Count),
    Warning(Warning),
}

pub type Source<'a> = collector::source::Source<'a, Item>;

/// A socket that waits for others: TCP that listens, UDP without a peer.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Listener {
    /// tcp, tcp6, udp or udp6
    pub proto: &'static str,
    pub address: String,
    pub port: u16,
    /// Those that have it open.
    pub programs: Vec<Program>,
}

#[derive(Serialize, Debug, Clone, PartialEq, Eq, PartialOrd, Ord)]
pub struct Program {
    pub name: String,
    pub user: String,
    /// The systemd service it runs in.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub unit: String,
}

/// A server that is asked for names.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Resolver {
    pub address: String,
    pub path: &'static str,
    pub line: usize,
}

/// A file that says who is asked.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct ResolverFile {
    pub path: String,
    /// Where it links to, empty for a file of its own.
    pub target: String,
    pub mode: u32,
    pub uid: Option<u32>,
}

#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Setting {
    pub name: String,
    pub value: String,
    pub path: String,
    pub line: usize,
}

/// The first certificate of a file.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Certificate {
    pub path: String,
    /// The base64 of its PEM block. The server reads it and drops it.
    pub der: String,
    /// Certificates after it in the file, usually those of the issuers.
    pub more: usize,
}

macro_rules! into_item {
    ($($t:ident),*) => {$(
        impl From<$t> for Item {
            fn from(v: $t) -> Self {
                Item::$t(v)
            }
        }
    )*};
}
into_item!(
    Listener,
    Resolver,
    ResolverFile,
    Setting,
    Certificate,
    Count,
    Warning
);
