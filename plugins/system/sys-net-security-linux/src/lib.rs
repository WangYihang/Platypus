//! sys-net-security-linux: which sockets of this host wait for others, who
//! answers its DNS questions, and which certificates it has, for the server's
//! inventory.
//!
//! It reads files and /proc, looks nothing up and connects to nothing.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod certificates;
mod collect;
mod item;
mod listeners;
mod resolver;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::Network;
    use collector::walk::{collect, Request};
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_network_security(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0, |_| Network).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
