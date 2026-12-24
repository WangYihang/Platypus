//! What a page holds.

use collector::source::Count;
use collector::text::{clean, Warning, MAX_PATH};
use serde::Serialize;

const MAX_TEXT: usize = 128;

#[derive(Serialize, Debug, Clone)]
#[serde(tag = "item", rename_all = "snake_case")]
pub enum Item {
    Tool(Box<Tool>),
    Count(Count),
    Warning(Warning),
}

pub type Source<'a> = collector::source::Source<'a, Item>;

/// One version of a tool.
#[derive(Serialize, Debug, Clone, Default, PartialEq)]
pub struct Tool {
    pub tool: &'static str,
    /// Empty when it is not known.
    pub version: String,
    /// The program, or the directory of the version.
    pub path: String,
    /// package, directory, program or the name of a version manager.
    pub source: &'static str,
    pub package: String,
    pub package_version: String,
    pub arch: String,
    /// Whose home it is in, empty for the system.
    pub user: String,
    /// What the plain name of the tool leads to.
    pub default: bool,
}

impl From<Tool> for Item {
    fn from(mut t: Tool) -> Self {
        t.path = clean(&t.path, MAX_PATH);
        for text in [
            &mut t.version,
            &mut t.package,
            &mut t.package_version,
            &mut t.arch,
        ] {
            *text = clean(text, MAX_TEXT);
        }
        Item::Tool(Box::new(t))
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
