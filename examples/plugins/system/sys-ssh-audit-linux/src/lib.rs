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
    use crate::host::{ExecOutput, Host, HostError};
    use crate::{config, users};
    use collector::wasm::{call, Envelope, WasmHost};
    use extism_pdk::*;
    use serde_json::json;

    #[host_fn("platypus")]
    extern "ExtismHost" {
        fn host_exec(req: String) -> Json<Envelope>;
    }

    impl Host for WasmHost {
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
