//! Commands on the host.

use crate::{Commands, FixedCommands};
use collector::host::{ExecOutput, HostError};
use collector::wasm::{call, exec};

#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_command(name: u64) -> u64;
}

/// Without a home, old versions of Caddy cannot create ~/.step, and no client
/// of a database finds a file with passwords.
const ENV: [(&str, &str); 3] = [
    ("HOME", "/dev/null"),
    ("LC_ALL", "C"),
    ("PATH", "/usr/sbin:/usr/bin:/sbin:/bin"),
];
const TIMEOUT_MS: u32 = 8_000;
const MAX_OUTPUT: usize = 4 << 20;

pub struct WasmCommands;

impl Commands for WasmCommands {
    fn exec(&self, command: &str, args: &[&str]) -> Result<ExecOutput, HostError> {
        let args: Vec<String> = args.iter().map(|a| a.to_string()).collect();
        exec(command, &args, &ENV, TIMEOUT_MS, MAX_OUTPUT)
    }
}

/// For plugins with the capability `commands`.
pub struct WasmFixedCommands;

impl FixedCommands for WasmFixedCommands {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
        call(host_command, name.to_string())
    }
}
