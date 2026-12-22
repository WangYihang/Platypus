//! What a page holds.

use crate::url;
use collector::host::Stat;
use collector::source::Count;
use collector::text::{clean, Warning};
use serde::Serialize;

#[derive(Serialize, Debug, Clone, PartialEq)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Repository(Repository),
    Key(Key),
    File(File),
    Lists(Lists),
    Automatic(Automatic),
    Restart(Restart),
    Count(Count),
    Warning(Warning),
}

pub type Source<'a> = collector::source::Source<'a, Item>;

const MAX_FIELD: usize = 300;
const MAX_URLS: usize = 10;

pub fn short(s: &str) -> String {
    clean(s.trim(), MAX_FIELD)
}

/// Whether what comes from a repository must be signed.
#[derive(Serialize, Debug, Default, Clone, Copy, PartialEq)]
#[serde(rename_all = "snake_case")]
pub enum Signed {
    Yes,
    No,
    /// No file says so, and the default differs between versions.
    #[default]
    NotKnown,
}

#[derive(Serialize, Debug, Default, Clone, PartialEq)]
pub struct Repository {
    pub manager: &'static str,
    pub name: String,
    /// The first ones, without logins; see url::clean.
    pub urls: Vec<String>,
    pub urls_total: usize,
    /// Some of them are plain HTTP.
    pub plain_http: bool,
    pub enabled: bool,
    pub signed: Signed,
    /// The setting that turns something off, such as trusted=yes.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub setting: String,
    /// The key files or fingerprints it is limited to.
    pub keys: Vec<String>,
    /// It needs a login, which stays on the host.
    pub login: bool,
    pub path: String,
    pub line: usize,
}

impl Repository {
    pub fn add_url(&mut self, raw: &str) {
        let (url, login) = url::clean(raw);
        self.login |= login;
        self.plain_http |= url.to_ascii_lowercase().contains("http://");
        self.urls_total += 1;
        if self.urls.len() < MAX_URLS {
            self.urls.push(short(&url));
        }
    }
}

/// A public key.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Key {
    pub manager: &'static str,
    /// openpgp: the packets of the key and of its first name; pem: a public
    /// key; fingerprint: only that.
    pub format: &'static str,
    /// In base64, but for a fingerprint.
    pub data: String,
    /// It counts for every repository.
    pub all_repositories: bool,
    pub path: String,
}

/// A file or directory that says what is trusted.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct File {
    pub path: String,
    pub is_dir: bool,
    pub mode: u32,
    pub uid: Option<u32>,
    pub gid: Option<u32>,
}

impl File {
    pub fn new(path: &str, st: &Stat) -> Self {
        File {
            path: path.to_string(),
            is_dir: st.is_dir,
            mode: st.mode,
            uid: st.uid,
            gid: st.gid,
        }
    }
}

/// When package lists were refreshed.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Lists {
    pub manager: &'static str,
    /// Empty when the time counts for all of them.
    pub repository: String,
    pub refreshed_unix: i64,
}

/// Something that updates without being asked: a timer that is enabled, a
/// cron job or a setting.
#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Automatic {
    pub name: String,
    pub value: String,
    pub path: String,
}

#[derive(Serialize, Debug, Clone, PartialEq)]
pub struct Restart {
    /// The system asks for one. Not every system does.
    pub required: bool,
    pub running: String,
    /// Kernels with their modules.
    pub installed: Vec<String>,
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
into_item!(Repository, Key, File, Lists, Automatic, Restart, Count, Warning);
