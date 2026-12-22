//! What the collectors need from the agent, as a trait so tests can run
//! them on a fake host.

use serde::Deserialize;

#[derive(Debug, Clone, PartialEq)]
pub enum HostError {
    NotFound,
    /// Refused by the manifest's allowlist, usually a symlink out of it.
    OutOfScope,
    PermissionDenied,
    Other(String),
}

impl HostError {
    pub fn classify(raw: &str) -> Self {
        let lower = raw.to_ascii_lowercase();
        let has = |parts: &[&str]| parts.iter().any(|p| lower.contains(p));
        // Windows and macOS have words of their own.
        if has(&[
            "no such file",
            "not a directory",
            "cannot find the file",
            "cannot find the path",
        ]) {
            Self::NotFound
        } else if lower.contains("capability_denied") {
            Self::OutOfScope
        } else if has(&[
            "permission denied",
            "operation not permitted",
            "access is denied",
        ]) {
            Self::PermissionDenied
        } else {
            Self::Other(raw.to_string())
        }
    }

    pub fn code(&self) -> &'static str {
        match self {
            Self::NotFound => "missing",
            Self::OutOfScope => "out_of_scope",
            Self::PermissionDenied => "permission_denied",
            Self::Other(_) => "error",
        }
    }

    pub fn message(&self) -> String {
        match self {
            Self::NotFound => "no such file".into(),
            Self::OutOfScope => "outside the plugin's read scope, not read".into(),
            Self::PermissionDenied => "permission denied".into(),
            Self::Other(msg) => msg.clone(),
        }
    }
}

/// Stat of a path after symlinks are resolved. uid and gid are missing
/// on agents without the fs_stat_owner feature.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct Stat {
    #[serde(default)]
    pub is_dir: bool,
    #[serde(default)]
    pub size: u64,
    #[serde(default)]
    pub mtime_unix: i64,
    #[serde(default)]
    pub mode: u32,
    #[serde(default)]
    pub uid: Option<u32>,
    #[serde(default)]
    pub gid: Option<u32>,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct DirEntry {
    pub name: String,
    /// Of the entry itself: a symlink has mode 0777 and its own owner.
    #[serde(flatten)]
    pub stat: Stat,
}

impl DirEntry {
    /// may_be_link: only a readlink tells for sure.
    pub fn may_be_link(&self) -> bool {
        !self.stat.is_dir && self.stat.mode & 0o777 == 0o777
    }
}

/// What a command printed. exit_code is -1 when it was killed, as after its
/// timeout.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct ExecOutput {
    #[serde(default)]
    pub exit_code: i32,
    #[serde(default)]
    pub stdout: String,
    #[serde(default)]
    pub stderr: String,
    #[serde(default)]
    pub stdout_truncated: bool,
    #[serde(default)]
    pub stderr_truncated: bool,
}

pub trait Host {
    fn stat(&self, path: &str) -> Result<Stat, HostError>;
    /// The first `max` entries in name order, and whether more exist.
    /// Entries are not resolved: use stat for the mode behind a symlink.
    fn list(&self, path: &str, max: usize) -> Result<(Vec<DirEntry>, bool), HostError>;
    /// Bytes from offset and whether the file ends there.
    fn read_range(&self, path: &str, offset: u64, len: usize)
        -> Result<(Vec<u8>, bool), HostError>;
    /// A whole file in one go, whatever its size says: a table in /proc could
    /// change between two parts. Too large for the agent is an error.
    fn read_text(&self, path: &str) -> Result<String, HostError> {
        Err(HostError::Other(format!("{path}: cannot be read whole")))
    }
    /// What a symlink says, unresolved; an error when path is none.
    fn readlink(&self, path: &str) -> Result<String, HostError>;
}

pub const CHUNK: usize = 128 * 1024;

/// stat_file is stat for a path that will be read: a directory is an
/// error. Callers must not read a file whose size is 0: a FIFO also has
/// size 0, and opening one a user planted would block the agent.
pub fn stat_file(host: &dyn Host, path: &str) -> Result<Stat, HostError> {
    let st = host.stat(path)?;
    if st.is_dir {
        return Err(HostError::Other("is a directory".into()));
    }
    Ok(st)
}

/// read_file reads up to max bytes and says whether the file has more.
pub fn read_file(
    host: &dyn Host,
    path: &str,
    size: u64,
    max: usize,
) -> Result<(Vec<u8>, bool), HostError> {
    let mut out = Vec::new();
    if size == 0 {
        return Ok((out, false));
    }
    loop {
        let want = (max + 1 - out.len()).min(CHUNK);
        let (chunk, eof) = host.read_range(path, out.len() as u64, want)?;
        let empty = chunk.is_empty();
        out.extend(chunk);
        if out.len() > max {
            out.truncate(max);
            return Ok((out, true));
        }
        if eof || empty {
            return Ok((out, false));
        }
    }
}
