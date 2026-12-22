//! The home directories of macOS and Windows, which no file lists.

use crate::host::Host;

const MAX_HOMES: usize = 10_000;

pub struct Home {
    pub path: String,
    pub user: String,
}

/// homes are the directories of dir, but for hidden ones and "Shared"
/// (macOS) and "Public" (Windows), and why there are none, if so.
pub fn homes(host: &dyn Host, dir: &str, separator: &str) -> (Vec<Home>, Option<String>) {
    let entries = match host.list(dir, MAX_HOMES) {
        Ok((entries, _)) => entries,
        Err(e) => return (Vec::new(), Some(format!("{dir}: {}", e.message()))),
    };
    let own = |name: &str| !name.starts_with('.') && !["Shared", "Public"].contains(&name);
    let dirs = entries
        .into_iter()
        .filter(|e| e.stat.is_dir && own(&e.name));
    let home = |name: String| Home {
        path: format!("{dir}{separator}{name}"),
        user: name,
    };
    (dirs.map(|e| home(e.name)).collect(), None)
}
