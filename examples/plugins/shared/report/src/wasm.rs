//! Commands on the host.

use crate::FixedCommands;
use collector::host::{ExecOutput, HostError};
use collector::wasm::call;

#[link(wasm_import_module = "platypus")]
extern "C" {
    fn host_command(name: u64) -> u64;
}

pub struct WasmFixedCommands;

impl FixedCommands for WasmFixedCommands {
    fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
        call(host_command, name.to_string())
    }
}
