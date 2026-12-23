//! sys-hardware-linux: the hardware of this host, its kernel modules and the
//! state of its kernel, for the server's hardware inventory. It reads files,
//! and asks smartctl about disks (smart.rs).

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod arrays;
mod collect;
mod devices;
mod disks;
mod ids;
mod item;
mod kernel;
mod reader;
mod smart;
mod system;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use crate::smart::{Commands, ENV, MAX_OUTPUT, TIMEOUT_MS};
    use collector::host::{ExecOutput, HostError};
    use collector::walk::Request;
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    struct WasmCommands;

    impl Commands for WasmCommands {
        fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
            exec(command, args, &ENV, TIMEOUT_MS, MAX_OUTPUT)
        }
    }

    #[plugin_fn]
    pub fn collect_hardware(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &WasmCommands, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
