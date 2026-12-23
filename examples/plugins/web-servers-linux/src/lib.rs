//! web-servers-linux: the sites of Nginx and Caddy on this host, whether the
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
    use ::report::Commands;
    use collector::host::{ExecOutput, HostError};
    use collector::wasm::{exec, WasmHost};
    use extism_pdk::*;

    // Without a home, old versions of Caddy cannot create ~/.step.
    const ENV: [(&str, &str); 3] = [
        ("HOME", "/dev/null"),
        ("LC_ALL", "C"),
        ("PATH", "/usr/sbin:/usr/bin:/sbin:/bin"),
    ];
    const TIMEOUT_MS: u32 = 8_000;
    const MAX_OUTPUT: usize = 4 << 20;

    struct WasmCommands;

    impl Commands for WasmCommands {
        fn exec(&self, command: &str, args: &[&str]) -> Result<ExecOutput, HostError> {
            let args: Vec<String> = args.iter().map(|a| a.to_string()).collect();
            exec(command, &args, &ENV, TIMEOUT_MS, MAX_OUTPUT)
        }
    }

    #[plugin_fn]
    pub fn report(_: String) -> FnResult<String> {
        Ok(serde_json::to_string(&summary(&WasmHost, &WasmCommands))?)
    }
}
