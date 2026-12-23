//! sys-hardware-linux: the hardware of this host, its kernel modules and the
//! state of its kernel, for the server's hardware inventory. It only reads
//! files.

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
mod system;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use collector::walk::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_hardware(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
