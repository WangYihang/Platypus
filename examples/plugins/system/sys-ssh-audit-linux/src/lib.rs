// sys-ssh-audit-linux — SSH server configuration, authorized keys and
// key hygiene (#444).
//
// collect_ssh_config (config.rs) returns one bounded page; collect_ssh_keys
// (users.rs) is paged by cursor, see docs/plugins/COLLECTORS.md. Both are
// written against the Host trait, so `cargo test` runs them natively on a
// fake host; the wasm host calls are in wasm_host.
//
// Two rules hold everywhere:
//   - every file is hostile input (users write their own ~/.ssh);
//   - no private key material leaves the plugin. Lines that do not parse
//     are reported by number and a fixed reason, never by content, and
//     free text goes through text::Clean.

// The plugin entry points and host calls only exist on wasm32, so a
// native build sees what only they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod client_config;
mod config;
mod derive;
mod host;
mod keys;
mod sshd_config;
mod text;
mod users;

#[cfg(test)]
mod fake_host;

#[cfg(target_arch = "wasm32")]
mod wasm_host {
    use crate::host::{DirEntry, ExecOutput, Host, HostError, Stat};
    use crate::{config, users};
    use base64::Engine;
    use extism_pdk::*;
    use serde::{Deserialize, Serialize};
    use serde_json::json;

    #[host_fn("platypus")]
    extern "ExtismHost" {
        fn host_fs_read_range(req: String) -> Json<Envelope>;
        fn host_fs_listdir_page(req: String) -> Json<Envelope>;
        fn host_fs_stat(path: String) -> Json<Envelope>;
        fn host_exec(req: String) -> Json<Envelope>;
    }

    #[derive(Deserialize, Default)]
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

    #[derive(Serialize)]
    struct ListRequest<'a> {
        path: &'a str,
        cursor: &'a str,
        limit: usize,
    }

    type HostFn = unsafe fn(String) -> Result<Json<Envelope>, Error>;

    fn call<T: for<'de> Deserialize<'de>>(f: HostFn, arg: String) -> Result<T, HostError> {
        let env = unsafe { f(arg) }.map_err(|e| HostError::Other(e.to_string()))?;
        if !env.0.ok {
            return Err(HostError::classify(&env.0.error));
        }
        serde_json::from_value(env.0.data).map_err(|_| HostError::Other("bad host reply".into()))
    }

    struct WasmHost;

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

        fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
            let req = json!({
                "command": command,
                "args": args,
                "env": {"LC_ALL": "C", "PATH": "/usr/sbin:/usr/bin:/sbin:/bin"},
                "timeout_ms": 5000,
                "max_output_bytes": 1 << 20,
            });
            call(host_exec, req.to_string())
        }
    }

    #[plugin_fn]
    pub fn collect_ssh_config(_req: String) -> FnResult<String> {
        Ok(serde_json::to_string(&config::collect(&WasmHost))?)
    }

    #[plugin_fn]
    pub fn collect_ssh_keys(req: Json<users::Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&users::collect(&WasmHost, &req.0))?)
    }
}
