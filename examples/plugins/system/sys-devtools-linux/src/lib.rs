//! sys-devtools-linux: which runtimes and developer tools are on this host,
//! in which versions, for the server's inventory. No tool is started, and
//! rpm only to ask for packages; see docs/design/devtools-git.md.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod collect;
mod item;
mod managers;
mod packages;
mod system;
mod tools;
mod version;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use collector::walk::Request;
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    /// rpm gets these variables alone, so it reads no settings of a user.
    const ENV: &[(&str, &str)] = &[("LC_ALL", "C"), ("HOME", "/nonexistent")];

    #[plugin_fn]
    pub fn collect_devtools(req: Json<Request>) -> FnResult<String> {
        let rpm = |args: &[String]| exec("/usr/bin/rpm", args, ENV, 10_000, 256 * 1024);
        let page = collect(&WasmHost, &rpm, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
