// sys-net-linux — TCP socket enumeration via /proc/net/tcp{,6}, whose
// format is in collector::procnet.

// The plugin entry points and host calls only exist on wasm32, so a
// native `cargo test` build sees everything they use as dead code.
// The wasm build still reports real dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code, unused_imports))]

use collector::procnet::parse;
use extism_pdk::*;
use serde::{Deserialize, Serialize};

#[cfg(target_arch = "wasm32")]
#[host_fn("platypus")]
extern "ExtismHost" {
    fn host_fs_read(path: String) -> Json<Envelope>;
}

#[derive(Deserialize, Default)]
struct Envelope {
    ok: bool,
    #[serde(default)]
    data: serde_json::Value,
    #[serde(default)]
    error: String,
}

// ---------- request / response shapes ----------

#[derive(Deserialize, Default)]
struct ListListenersRequest {
    #[serde(default)]
    offset: u32,
    #[serde(default)]
    limit: u32,
}

#[derive(Deserialize, Default)]
struct ListConnectionsRequest {
    /// Filter by TCP state name (case-insensitive). Empty = all.
    /// Examples: "ESTABLISHED", "TIME_WAIT", "CLOSE_WAIT".
    #[serde(default)]
    state: String,
    #[serde(default)]
    offset: u32,
    #[serde(default)]
    limit: u32,
}

#[derive(Serialize, Default)]
pub struct Listener {
    pub proto: String,
    #[serde(rename = "localAddr")]
    pub local_addr: String,
    #[serde(rename = "localPort")]
    pub local_port: u16,
}

#[derive(Serialize, Default)]
pub struct Connection {
    pub proto: String,
    #[serde(rename = "localAddr")]
    pub local_addr: String,
    #[serde(rename = "localPort")]
    pub local_port: u16,
    #[serde(rename = "peerAddr")]
    pub peer_addr: String,
    #[serde(rename = "peerPort")]
    pub peer_port: u16,
    pub state: String,
}

#[derive(Serialize, Default)]
struct ListListenersResponse {
    listeners: Vec<Listener>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "totalCount", skip_serializing_if = "is_zero_u32")]
    total_count: u32,
    #[serde(rename = "hasMore", skip_serializing_if = "is_false")]
    has_more: bool,
}

#[derive(Serialize, Default)]
struct ListConnectionsResponse {
    connections: Vec<Connection>,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    #[serde(rename = "totalCount", skip_serializing_if = "is_zero_u32")]
    total_count: u32,
    #[serde(rename = "hasMore", skip_serializing_if = "is_false")]
    has_more: bool,
}

fn is_zero_u32(n: &u32) -> bool {
    *n == 0
}
fn is_false(b: &bool) -> bool {
    !*b
}

// Default page size + hard cap. 200 matches the operator's typical
// "what's listening" view; the cap bounds wasm output size on hosts
// with thousands of connections.
const DEFAULT_LIMIT: u32 = 200;
const HARD_LIMIT: u32 = 5_000;

fn effective_limit(requested: u32) -> u32 {
    let n = if requested == 0 {
        DEFAULT_LIMIT
    } else {
        requested
    };
    n.min(HARD_LIMIT)
}

// paginate slices `items` to (offset, offset+limit) and returns
// (slice, total_before_slice, has_more).
fn paginate<T>(items: Vec<T>, offset: u32, limit: u32) -> (Vec<T>, u32, bool) {
    let total = items.len() as u32;
    let off = (offset as usize).min(items.len());
    let lim = effective_limit(limit) as usize;
    let end = (off + lim).min(items.len());
    let slice: Vec<T> = items.into_iter().skip(off).take(end - off).collect();
    let has_more = (off + slice.len()) < total as usize;
    (slice, total, has_more)
}

// ---------- entry points ----------

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_listeners(req: Json<ListListenersRequest>) -> FnResult<String> {
    let r = req.0;
    let mut listeners = Vec::new();

    if let Ok(text) = read_proc("/proc/net/tcp") {
        for row in parse(&text) {
            if row.state == "LISTEN" {
                listeners.push(Listener {
                    proto: "tcp".to_string(),
                    local_addr: row.local_addr,
                    local_port: row.local_port,
                });
            }
        }
    }
    if let Ok(text) = read_proc("/proc/net/tcp6") {
        for row in parse(&text) {
            if row.state == "LISTEN" {
                listeners.push(Listener {
                    proto: "tcp6".to_string(),
                    local_addr: row.local_addr,
                    local_port: row.local_port,
                });
            }
        }
    }

    let (sliced, total, has_more) = paginate(listeners, r.offset, r.limit);
    Ok(serde_json::to_string(&ListListenersResponse {
        listeners: sliced,
        error: String::new(),
        total_count: total,
        has_more,
    })?)
}

#[cfg(target_arch = "wasm32")]
#[plugin_fn]
pub fn list_connections(req: Json<ListConnectionsRequest>) -> FnResult<String> {
    let want_state = req.0.state.to_uppercase();
    let mut connections = Vec::new();

    if let Ok(text) = read_proc("/proc/net/tcp") {
        for row in parse(&text) {
            if !want_state.is_empty() && row.state != want_state {
                continue;
            }
            connections.push(Connection {
                proto: "tcp".to_string(),
                local_addr: row.local_addr,
                local_port: row.local_port,
                peer_addr: row.peer_addr,
                peer_port: row.peer_port,
                state: row.state.to_string(),
            });
        }
    }
    if let Ok(text) = read_proc("/proc/net/tcp6") {
        for row in parse(&text) {
            if !want_state.is_empty() && row.state != want_state {
                continue;
            }
            connections.push(Connection {
                proto: "tcp6".to_string(),
                local_addr: row.local_addr,
                local_port: row.local_port,
                peer_addr: row.peer_addr,
                peer_port: row.peer_port,
                state: row.state.to_string(),
            });
        }
    }

    let (sliced, total, has_more) = paginate(connections, req.0.offset, req.0.limit);
    Ok(serde_json::to_string(&ListConnectionsResponse {
        connections: sliced,
        error: String::new(),
        total_count: total,
        has_more,
    })?)
}

// ---------- host fn helper ----------

#[cfg(target_arch = "wasm32")]
fn read_proc(path: &str) -> Result<String, String> {
    let env: Envelope = unsafe {
        host_fs_read(path.to_string())
            .map_err(|e| format!("host_fs_read: {}", e))?
            .0
    };
    if !env.ok {
        return Err(env.error);
    }
    // host_fs_read returns the file contents as a JSON string.
    env.data
        .as_str()
        .map(|s| s.to_string())
        .ok_or_else(|| "host_fs_read: data not a string".to_string())
}

#[cfg(not(target_arch = "wasm32"))]
fn read_proc(_path: &str) -> Result<String, String> {
    Err("not available on host build".to_string())
}
