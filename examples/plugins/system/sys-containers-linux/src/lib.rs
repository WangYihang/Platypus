//! sys-containers-linux: the containers and images of this host, for the
//! server's container inventory. It asks docker, podman and crictl, unless
//! that could start Docker (awake.rs).
//!
//! runtime.rs has every command that can be run. Environment variables,
//! their names too, label values but for a few, health checks, log options
//! and registry settings are dropped here: those may hold secrets.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod awake;
mod collect;
mod cri;
mod engine;
mod item;
mod runtime;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::{collect, Request};
    use crate::runtime::{Commands, ENV, MAX_OUTPUT, TIMEOUT_MS};
    use collector::host::{ExecOutput, HostError};
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    struct WasmCommands;

    impl Commands for WasmCommands {
        fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
            exec(command, args, &ENV, TIMEOUT_MS, MAX_OUTPUT)
        }
    }

    #[plugin_fn]
    pub fn collect_containers(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &WasmCommands, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
