//! The configuration format of dnf, zypper and pacman.

pub struct Section {
    pub name: String,
    pub line: usize,
    entries: Vec<(String, String)>,
}

impl Section {
    /// all has the values of a key that may be there more than once.
    pub fn all<'a>(&'a self, key: &'a str) -> impl Iterator<Item = &'a str> + 'a {
        let found = self.entries.iter().filter(move |(k, _)| k == key);
        found.map(|(_, v)| v.as_str())
    }

    /// get has the last one, as the package managers do.
    pub fn get(&self, key: &str) -> Option<&str> {
        let found = self.entries.iter().rev().find(|(k, _)| k == key);
        found.map(|(_, v)| v.as_str())
    }

    pub fn flag(&self, key: &str) -> Option<bool> {
        let value = self.get(key)?.to_ascii_lowercase();
        Some(["1", "yes", "true", "on", "enabled"].contains(&value.as_str()))
    }
}

/// parse returns the sections. A line that starts with a space goes on with
/// the value before it, but not for pacman, where people indent.
pub fn parse(text: &str, continued: bool) -> Vec<Section> {
    let mut out: Vec<Section> = Vec::new();
    for (i, raw) in text.lines().enumerate() {
        let line = raw.trim();
        if line.is_empty() || line.starts_with(['#', ';']) {
            continue;
        }
        if let Some(name) = line.strip_prefix('[').and_then(|l| l.split_once(']')) {
            out.push(Section {
                name: name.0.to_string(),
                line: i + 1,
                entries: Vec::new(),
            });
            continue;
        }
        let Some(section) = out.last_mut() else {
            continue;
        };
        if continued && raw.starts_with([' ', '\t']) {
            if let Some((_, value)) = section.entries.last_mut() {
                *value = format!("{value} {line}");
            }
            continue;
        }
        let (key, value) = line.split_once('=').unwrap_or((line, ""));
        let entry = (key.trim().to_string(), value.trim().to_string());
        section.entries.push(entry);
    }
    out
}

/// words splits a list, which may have commas, spaces or both.
pub fn words(value: &str) -> impl Iterator<Item = &str> {
    let parts = value.split(|c: char| c == ',' || c.is_whitespace());
    parts.filter(|w| !w.is_empty())
}
