//! The agent's host functions behind the Host trait.

use crate::host::{DirEntry, ExecOutput, Host, HostError, Stat};
use base64::Engine;
use extism_pdk::*;
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::collections::HashMap;

// Plain imports, not #[host_fn]: that one never frees what the host returns,
// and extism goes through all blocks on each call, so many calls would take
// quadratic time.
#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_fs_read(path: u64) -> u64;
    fn host_fs_read_range(req: u64) -> u64;
    fn host_fs_listdir_page(req: u64) -> u64;
    fn host_fs_stat(path: u64) -> u64;
    fn host_fs_readlink(path: u64) -> u64;
    fn host_exec(req: u64) -> u64;
}

/// What every host function answers with.
#[derive(Deserialize)]
struct Envelope {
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

type HostFn = unsafe extern "C" fn(u64) -> u64;

/// call runs a host function and decodes its answer.
fn call<T: for<'de> Deserialize<'de>>(f: HostFn, arg: String) -> Result<T, HostError> {
    let arg = Memory::new(&arg).map_err(|e| HostError::Other(e.to_string()))?;
    let arg = ManagedMemory::new(arg);
    let reply = ManagedMemory::new(Memory::from(unsafe { f(arg.offset()) }));
    let env: Envelope = serde_json::from_slice(&reply.0.to_vec()).map_err(bad_reply)?;
    if !env.ok {
        return Err(HostError::classify(&env.error));
    }
    serde_json::from_value(env.data).map_err(bad_reply)
}

/// host_call is call for the host functions of other crates.
#[cfg(feature = "host_call")]
pub fn host_call<T: for<'de> Deserialize<'de>>(
    f: unsafe extern "C" fn(u64) -> u64,
    arg: String,
) -> Result<T, HostError> {
    call(f, arg)
}

fn bad_reply(_: serde_json::Error) -> HostError {
    HostError::Other("bad host reply".into())
}

/// exec runs a command of the manifest's allowlist. It gets the variables in
/// env and no others.
pub fn exec(
    command: &str,
    args: &[String],
    env: &[(&str, &str)],
    timeout_ms: u32,
    max_output: usize,
) -> Result<ExecOutput, HostError> {
    let env: HashMap<_, _> = env.iter().copied().collect();
    let req = json!({
        "command": command,
        "args": args,
        "env": env,
        "timeout_ms": timeout_ms,
        "max_output_bytes": max_output,
    });
    call(host_exec, req.to_string())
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

    fn read_text(&self, path: &str) -> Result<String, HostError> {
        call(host_fs_read, path.to_string())
    }

    fn readlink(&self, path: &str) -> Result<String, HostError> {
        call(host_fs_readlink, path.to_string()).map(|l: Link| l.target)
    }
}
