//! What the collector needs from the agent, as a trait so tests can run
//! it on a fake host.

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
        if lower.contains("no such file") || lower.contains("not a directory") {
            Self::NotFound
        } else if lower.contains("capability_denied") {
            Self::OutOfScope
        } else if lower.contains("permission denied") {
            Self::PermissionDenied
        } else {
            Self::Other(raw.to_string())
        }
    }

    pub fn message(&self) -> String {
        match self {
            Self::NotFound => "no such file".into(),
            Self::OutOfScope => "outside the plugin's scope, not read".into(),
            Self::PermissionDenied => "permission denied".into(),
            Self::Other(msg) => msg.clone(),
        }
    }
}

/// Stat of a path after symlinks are resolved.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct Stat {
    #[serde(default)]
    pub is_dir: bool,
    #[serde(default)]
    pub size: u64,
    #[serde(default)]
    pub mtime_unix: i64,
}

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
}

pub trait Host {
    fn stat(&self, path: &str) -> Result<Stat, HostError>;
    /// At most len bytes from offset. A reply can be shorter than asked
    /// for before the end of the file; it is empty only at the end.
    fn read_range(&self, path: &str, offset: u64, len: usize) -> Result<Vec<u8>, HostError>;
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError>;
}

/// The most host_fs_read_range returns at once.
pub const CHUNK: usize = 256 * 1024;

/// read_exact reads [offset, offset+len), or less where the file ends.
pub fn read_exact(
    host: &dyn Host,
    path: &str,
    offset: u64,
    len: usize,
) -> Result<Vec<u8>, HostError> {
    let mut out = Vec::new();
    while out.len() < len {
        let part = host.read_range(
            path,
            offset + out.len() as u64,
            (len - out.len()).min(CHUNK),
        )?;
        if part.is_empty() {
            break;
        }
        out.extend(part);
    }
    Ok(out)
}

/// read_small reads a whole file of at most max bytes. A file whose size
/// is 0 is not opened: it could be a FIFO, which would block the agent.
pub fn read_small(host: &dyn Host, path: &str, max: usize) -> Result<Vec<u8>, HostError> {
    let st = host.stat(path)?;
    if st.is_dir {
        return Err(HostError::Other("is a directory".into()));
    }
    if st.size > max as u64 {
        return Err(HostError::Other(format!("larger than {max} bytes")));
    }
    read_exact(host, path, 0, st.size as usize)
}
