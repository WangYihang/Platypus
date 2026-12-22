//! The agent's host functions behind the Host trait.

use crate::host::{DirEntry, Host, HostError, Stat};
use base64::Engine;
use extism_pdk::*;
use serde::{Deserialize, Serialize};
use serde_json::json;

#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_read_range(req: String) -> Json<Envelope>;
    fn host_fs_listdir_page(req: String) -> Json<Envelope>;
    fn host_fs_stat(path: String) -> Json<Envelope>;
    fn host_fs_readlink(path: String) -> Json<Envelope>;
}

/// What every host function answers with.
#[derive(Deserialize, Default)]
pub struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

#[derive(Deserialize)]
struct RangeData {
    #[serde(default)]
    data: Option<String>,
    #[serde(default)]
    eof: bool,
}

#[derive(Deserialize)]
struct ListPage {
    #[serde(default)]
    entries: Option<Vec<DirEntry>>,
    #[serde(default)]
    next_cursor: String,
}

#[derive(Deserialize)]
struct Link {
    target: String,
}

#[derive(Serialize)]
struct ListRequest<'a> {
    path: &'a str,
    cursor: &'a str,
    limit: usize,
}

type HostFn = unsafe fn(String) -> Result<Json<Envelope>, Error>;

/// call runs a host function and decodes its answer.
pub fn call<T: for<'de> Deserialize<'de>>(f: HostFn, arg: String) -> Result<T, HostError> {
    let env = unsafe { f(arg) }.map_err(|e| HostError::Other(e.to_string()))?;
    if !env.0.ok {
        return Err(HostError::classify(&env.0.error));
    }
    serde_json::from_value(env.0.data).map_err(|_| HostError::Other("bad host reply".into()))
}

pub struct WasmHost;

impl Host for WasmHost {
    fn stat(&self, path: &str) -> Result<Stat, HostError> {
        call(host_fs_stat, path.to_string())
    }

    fn list(&self, path: &str, max: usize) -> Result<(Vec<DirEntry>, bool), HostError> {
        let mut out: Vec<DirEntry> = Vec::new();
        let mut cursor = String::new();
        loop {
            let req = ListRequest {
                path,
                cursor: &cursor,
                limit: (max - out.len()).clamp(1, 1000),
            };
            let req = serde_json::to_string(&req).unwrap_or_default();
            let page: ListPage = call(host_fs_listdir_page, req)?;
            out.extend(page.entries.unwrap_or_default());
            if page.next_cursor.is_empty() || out.len() >= max {
                let more = !page.next_cursor.is_empty();
                return Ok((out, more));
            }
            cursor = page.next_cursor;
        }
    }

    fn read_range(
        &self,
        path: &str,
        offset: u64,
        len: usize,
    ) -> Result<(Vec<u8>, bool), HostError> {
        let req = json!({"path": path, "offset": offset, "length": len}).to_string();
        let range: RangeData = call(host_fs_read_range, req)?;
        let bytes = base64::engine::general_purpose::STANDARD
            .decode(range.data.unwrap_or_default())
            .map_err(|_| HostError::Other("bad host reply".into()))?;
        Ok((bytes, range.eof))
    }

    fn readlink(&self, path: &str) -> Result<String, HostError> {
        call(host_fs_readlink, path.to_string()).map(|l: Link| l.target)
    }
}
