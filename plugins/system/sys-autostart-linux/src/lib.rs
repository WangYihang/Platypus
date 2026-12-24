//! sys-autostart-linux: what starts by itself on this host, and what sudo
//! allows, for the server's autostart inventory. It only reads files.
//!
//! No value of an environment variable, no text of a startup file and no
//! line that is not understood is returned: those may hold secrets.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod collect;
mod entry;
mod flags;
mod jobs;
mod shell;
mod startup;
mod sudoers;
mod systemd;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use collector::walk::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_autostart(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
