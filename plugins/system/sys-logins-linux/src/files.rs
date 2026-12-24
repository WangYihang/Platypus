//! Log files and their rotated copies, read backwards from the end.
//!
//! /var/log is not listed (the manifest does not allow it): rotated
//! files are found by asking for the names logrotate gives them.

use crate::host::{read_exact, Host, HostError, CHUNK};
use crate::text::digest;
use crate::time::{civil_from_days, DAY};
use flate2::read::MultiGzDecoder;
use serde::{Deserialize, Serialize};
use std::io::Read;

/// The highest N of name.N looked for, and how many N in a row may be
/// missing before the search ends.
const MAX_NUMBER: i64 = 99;
const MAX_GAP: i64 = 2;
/// How far back dated names (name-YYYYMMDD) are looked for.
pub const MAX_DATED_DAYS: i64 = 400;
/// What one step backwards reads. A compressed file is unpacked from its
/// start for each step, so its steps are larger.
const STEP: usize = CHUNK - GUARD;
const STEP_GZ: usize = 4 << 20;
/// Unpacked bytes of one compressed file that are looked at. It takes
/// about 4 seconds on a fast machine, and a call has 30.
pub const MAX_UNPACKED: u64 = 128 << 20;
/// Bytes after a position that are compared to know the file again.
const GUARD: usize = 384;
const MAX_TIME: i64 = 1 << 40;
/// Days before since that dated names are looked for: a file that ended
/// before it shows that the log goes back that far. Logs are rotated
/// every month at least.
const DATED_BEFORE: i64 = 32;

/// One file of a log: the current one (suffix ""), or a rotated one.
#[derive(Debug, Clone, PartialEq)]
pub struct LogFile {
    pub path: String,
    pub suffix: String,
    /// Newest first.
    pub order: (u8, i64),
    pub size: u64,
    pub mtime: i64,
}

impl LogFile {
    fn gz(&self) -> bool {
        self.suffix.ends_with(".gz")
    }
}

const EXTENSIONS: [&str; 5] = ["", ".gz", ".xz", ".bz2", ".zst"];

/// order_of puts suffixes in the order their files were written, newest
/// first: "", ".1", ".2.gz", ..., "-20261201", "-20261124.gz", ...
pub fn order_of(suffix: &str) -> Option<(u8, i64)> {
    let mut exts = EXTENSIONS.iter().filter(|e| !e.is_empty());
    let plain = exts.find_map(|e| suffix.strip_suffix(e)).unwrap_or(suffix);
    if plain.is_empty() {
        return Some((0, 0));
    }
    if let Some(n) = plain.strip_prefix('.') {
        return Some((1, n.parse().ok()?));
    }
    Some((2, -plain.strip_prefix('-')?.parse::<i64>().ok()?))
}

#[derive(Default)]
pub struct Listing {
    /// Files with something to read, newest first.
    pub files: Vec<LogFile>,
    /// What is wrong with the current file; None when it can be read.
    pub current: Option<HostError>,
    /// Rotated files that are not read.
    pub skipped: Vec<Skipped>,
    /// When the newest of the files that ended before since was written.
    pub older: Option<i64>,
}

pub struct Skipped {
    pub path: String,
    pub why: String,
    order: (u8, i64),
}

impl Listing {
    /// Whether a file newer than the one at order (None: any) is not
    /// read, and no other form of it is.
    pub fn has_gap(&self, order: Option<(u8, i64)>) -> bool {
        self.skipped.iter().any(|s| {
            order.is_none_or(|o| s.order < o) && self.files.iter().all(|f| f.order != s.order)
        })
    }
}

struct Finder<'a> {
    host: &'a dyn Host,
    base: &'a str,
    since: i64,
    found: Listing,
}

impl Finder<'_> {
    fn skip(&mut self, suffix: &str, why: String) {
        if let Some(order) = order_of(suffix).filter(|_| !suffix.is_empty()) {
            let path = format!("{}{suffix}", self.base);
            self.found.skipped.push(Skipped { path, why, order });
        }
    }

    /// probe looks at one name and says whether it exists.
    fn probe(&mut self, suffix: String) -> bool {
        let path = format!("{}{suffix}", self.base);
        let st = match self.host.stat(&path) {
            Ok(st) if !st.is_dir => st,
            Err(HostError::NotFound) => {
                self.set_current(&suffix, HostError::NotFound);
                return false;
            }
            other => {
                let e = other.err();
                let e = e.unwrap_or(HostError::Other("is a directory".into()));
                self.skip(&suffix, e.message());
                self.set_current(&suffix, e);
                return true;
            }
        };
        let unpackable = [".xz", ".bz2", ".zst"].iter().any(|e| suffix.ends_with(e));
        // Nothing was written since the time asked for. An empty file is
        // not opened, it could be a FIFO.
        let older = !suffix.is_empty() && st.mtime_unix < self.since;
        if older {
            self.found.older = self.found.older.max(Some(st.mtime_unix));
        }
        if older || st.size == 0 {
            return true;
        }
        if unpackable {
            self.skip(
                &suffix,
                "this compression is not supported, not read".into(),
            );
        } else if let Some(order) = order_of(&suffix) {
            self.found.files.push(LogFile {
                path,
                suffix,
                order,
                size: st.size,
                mtime: st.mtime_unix.clamp(0, MAX_TIME),
            });
        }
        true
    }

    fn set_current(&mut self, suffix: &str, e: HostError) {
        if suffix.is_empty() {
            self.found.current = Some(e);
        }
    }

    fn probe_all(&mut self, stem: &str) -> bool {
        let mut any = false;
        for ext in EXTENSIONS {
            any |= self.probe(format!("{stem}{ext}"));
        }
        any
    }
}

/// list finds the files of base written since a time. now bounds the
/// dates in names. Without rotated only base itself is looked at.
pub fn list(host: &dyn Host, base: &str, rotated: bool, since: i64, now: i64) -> Listing {
    let mut f = Finder {
        host,
        base,
        since,
        found: Listing::default(),
    };
    f.probe(String::new());
    if !rotated {
        return f.found;
    }
    let mut gap = 0;
    for n in 1..=MAX_NUMBER {
        if !f.probe_all(&format!(".{n}")) {
            gap += 1;
            if gap > MAX_GAP {
                break;
            }
            continue;
        }
        if gap > 0 {
            let why = "not found, though there is an older one";
            f.skip(&format!(".{}", n - 1), why.into());
        }
        gap = 0;
    }
    // The date is in local time, and that of the rotation: the file ends
    // on that day.
    let today = now.clamp(0, MAX_TIME).div_euclid(DAY) + 1;
    let oldest = (since.div_euclid(DAY) - DATED_BEFORE).max(today - MAX_DATED_DAYS);
    for day in (oldest..=today).rev() {
        let (y, m, d) = civil_from_days(day);
        f.probe_all(&format!("-{y:04}{m:02}{d:02}"));
    }
    f.found
}

/// Whether since is further back than dated names are looked for.
pub fn before_dated(since: i64, now: i64) -> bool {
    since <= 0 || since < now - MAX_DATED_DAYS * DAY
}

/// Knows a file again after it was renamed: the bytes after a position.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct Guard {
    len: usize,
    hash: String,
}

impl Guard {
    fn of(data: &[u8]) -> Self {
        Guard {
            len: data.len(),
            hash: digest(&[data]),
        }
    }
}

/// Part of a file. data ends at end.
#[derive(Default)]
pub struct Chunk {
    pub start: u64,
    pub end: u64,
    pub data: Vec<u8>,
    /// The bytes that followed end, as far as the guard asked for them.
    after: Vec<u8>,
    /// Bytes read or unpacked to get here.
    pub cost: u64,
    /// The file cannot be unpacked further than this chunk.
    pub damaged: Option<String>,
}

impl Chunk {
    /// guard is the guard for the position pos in this chunk.
    pub fn guard(&self, pos: u64) -> Guard {
        let from = pos.saturating_sub(self.start) as usize;
        let mut bytes = self.data.get(from..).unwrap_or_default().to_vec();
        bytes.extend(&self.after);
        bytes.truncate(GUARD);
        Guard::of(&bytes)
    }
}

pub enum ReadError {
    Host(HostError),
    /// The guard does not match: another file has this name now.
    Changed,
}

impl From<HostError> for ReadError {
    fn from(e: HostError) -> Self {
        ReadError::Host(e)
    }
}

/// read_back returns the part of file that ends at end (None: the end of
/// the file) and checks the bytes after it.
pub fn read_back(
    host: &dyn Host,
    file: &LogFile,
    end: Option<u64>,
    guard: &Guard,
) -> Result<Chunk, ReadError> {
    let mut chunk = if file.gz() {
        unpack(host, file, end.map(|e| e + guard.len as u64))?
    } else {
        let stop = end.map_or(file.size, |e| e + guard.len as u64);
        let start = stop.saturating_sub((STEP + guard.len) as u64);
        let data = read_exact(host, &file.path, start, (stop - start) as usize)?;
        Chunk {
            start,
            end: start + data.len() as u64,
            cost: data.len() as u64,
            data,
            ..Default::default()
        }
    };
    let Some(end) = end else {
        return Ok(chunk);
    };
    if chunk.end != end + guard.len as u64 {
        return Err(ReadError::Changed);
    }
    chunk.after = chunk.data.split_off(chunk.data.len() - guard.len);
    chunk.end = end;
    if Guard::of(&chunk.after) != *guard {
        return Err(ReadError::Changed);
    }
    Ok(chunk)
}

struct RangeReader<'a> {
    host: &'a dyn Host,
    file: &'a LogFile,
    pos: u64,
    buf: Vec<u8>,
    used: usize,
    error: Option<HostError>,
}

impl Read for RangeReader<'_> {
    fn read(&mut self, out: &mut [u8]) -> std::io::Result<usize> {
        if self.used == self.buf.len() {
            self.used = 0;
            match self.host.read_range(&self.file.path, self.pos, CHUNK) {
                Ok(data) => self.buf = data,
                Err(e) => {
                    let failed = std::io::Error::other(e.message());
                    self.buf.clear();
                    self.error = Some(e);
                    return Err(failed);
                }
            }
            self.pos += self.buf.len() as u64;
        }
        let n = out.len().min(self.buf.len() - self.used);
        out[..n].copy_from_slice(&self.buf[self.used..self.used + n]);
        self.used += n;
        Ok(n)
    }
}

/// unpack returns the last STEP_GZ bytes before stop (None: the end) of
/// a gzip file.
fn unpack(host: &dyn Host, file: &LogFile, stop: Option<u64>) -> Result<Chunk, ReadError> {
    let limit = stop.unwrap_or(MAX_UNPACKED);
    let mut gz = MultiGzDecoder::new(RangeReader {
        host,
        file,
        pos: 0,
        buf: Vec::new(),
        used: 0,
        error: None,
    });
    let mut out = Chunk::default();
    let mut buf = vec![0; 64 * 1024];
    while out.end < limit {
        let want = buf.len().min((limit - out.end) as usize);
        match gz.read(&mut buf[..want]) {
            Ok(0) => break,
            Ok(n) => {
                out.end += n as u64;
                out.data.extend(&buf[..n]);
            }
            Err(e) => {
                if let Some(e) = gz.get_mut().error.take() {
                    return Err(e.into());
                }
                out.damaged = Some(format!("cannot be unpacked in full: {e}"));
                break;
            }
        }
        if out.data.len() > 2 * STEP_GZ {
            out.data.drain(..out.data.len() - STEP_GZ);
        }
    }
    if stop.is_none() && out.end == limit {
        out.damaged = Some(format!(
            "only the first {} MiB of its content were read",
            MAX_UNPACKED >> 20
        ));
    }
    out.data.drain(..out.data.len().saturating_sub(STEP_GZ));
    out.start = out.end - out.data.len() as u64;
    out.cost = out.end;
    Ok(out)
}
