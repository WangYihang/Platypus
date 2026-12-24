//! sys-web-servers-linux: the sites of Nginx and Caddy on this host, whether the
//! configuration is valid, when certificates end, and the share of 5xx
//! answers. See docs/design/web-servers.md.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod caddy;
mod certificate;
mod logs;
mod nginx;
mod nginx_conf;
mod summary;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::summary::summary;
    use ::report::wasm::WasmFixedCommands;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn report(_: String) -> FnResult<String> {
        Ok(serde_json::to_string(&summary(
            &WasmHost,
            &WasmFixedCommands,
        ))?)
    }
}
