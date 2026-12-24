//! sys-git-repos-linux: which Git repositories are on this host, for the
//! server's inventory. Git is never run and no file of a project is opened;
//! see docs/design/devtools-git.md.

// The entry point and the host calls only exist on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod collect;
mod config;
mod item;
mod repo;
mod url;

#[cfg(target_arch = "wasm32")]
mod entry_point {
    use crate::collect::collect;
    use collector::walk::Request;
    use collector::wasm::WasmHost;
    use extism_pdk::*;

    #[plugin_fn]
    pub fn collect_git_repos(req: Json<Request>) -> FnResult<String> {
        let page = collect(&WasmHost, &req.0).map_err(Error::msg)?;
        Ok(serde_json::to_string(&page)?)
    }
}
