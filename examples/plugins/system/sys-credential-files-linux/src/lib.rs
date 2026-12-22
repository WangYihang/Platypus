//! sys-credential-files-linux: which credential files are on this host and
//! who can read or change them, for the server's inventory.
//!
//! Only /etc/passwd is opened. Of a credential file this plugin asks for the
//! owner, the mode, the size and the time, and never for its content.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod access;
mod collect;
mod file;
mod places;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use collector::walk::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_credential_files(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
