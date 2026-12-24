//! sys-pkg-audit-linux: whom the package manager of this host trusts, and how
//! old its package lists are, for the server's inventory.
//!
//! It reads files, runs nothing and connects to nothing.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod apt;
mod collect;
mod ini;
mod item;
mod keys;
mod openpgp;
mod pacman;
mod rpm;
mod state;
mod url;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::Packages;
    use collector::walk::{collect, Request};
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_package_audit(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0, |_| Packages).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
