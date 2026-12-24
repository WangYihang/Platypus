// sys-logins-linux — logins, failed logins, sudo and su (#445).
//
// collect_auth_events (collect.rs) is paged by cursor, see
// docs/plugins/COLLECTORS.md. It is written against the Host trait, so
// `cargo test` runs it natively on a fake host; the wasm host calls are
// in wasm_host.
//
//   collect  the request, the cursor and the order of the sources
//   page     what fits a reply, errors and source statuses
//   logfile  walks utmp, wtmp, btmp and text logs backwards
//   files    rotated files, reading parts of them, gzip
//   utmp     the binary records
//   journal  the systemd journal
//   lines    log lines to events, for the journal and text logs
//   message  what sshd, sudo and su write
//
// Two rules hold everywhere:
//   - names, hosts and commands are hostile input: bounded, stripped of
//     control characters, and never able to change another field;
//   - what is not read, not parsed or cut is said so, never the text
//     itself: no log line leaves the plugin.

// The plugin entry points and host calls only exist on wasm32, so a
// native build sees what only they use as dead code.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod collect;
mod event;
mod files;
mod host;
mod journal;
mod lines;
mod logfile;
mod message;
mod page;
mod text;
mod time;
mod utmp;

#[cfg(test)]
mod collect_tests;
#[cfg(test)]
mod fake_host;

#[cfg(target_arch = "wasm32")]
mod wasm_host {
    use crate::collect;
    use crate::host::{ExecOutput, Host, HostError, Stat};
    use base64::Engine;
    use extism_pdk::*;
    use serde::Deserialize;
    use serde_json::json;

    #[host_fn("platypus")]
    extern "ExtismHost" {
        fn host_fs_read_range(req: String) -> Json<Envelope>;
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

        fn read_range(&self, path: &str, offset: u64, len: usize) -> Result<Vec<u8>, HostError> {
            let req = json!({"path": path, "offset": offset, "length": len}).to_string();
            let range: RangeData = call(host_fs_read_range, req)?;
            base64::engine::general_purpose::STANDARD
                .decode(range.data.unwrap_or_default())
                .map_err(|_| HostError::Other("bad host reply".into()))
        }

        /// Two of these fit in max_invocation_ms.
        fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
            let req = json!({
                "command": command,
                "args": args,
                "env": {"LC_ALL": "C", "PATH": "/usr/sbin:/usr/bin:/sbin:/bin"},
                "timeout_ms": 13_000,
                "max_output_bytes": 4 << 20,
            });
            call(host_exec, req.to_string())
        }
    }

    #[plugin_fn]
    pub fn collect_auth_events(req: Json<collect::Request>) -> FnResult<String> {
        Ok(serde_json::to_string(&collect::collect(&WasmHost, &req.0))?)
    }
}
