//! sys-databases-linux: connections against the limit, replication delay and size
//! of the databases on this host, without a password. See
//! docs/design/databases.md.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod mysql;
mod postgresql;
mod redis;
mod summary;
#[cfg(test)]
mod testing;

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
