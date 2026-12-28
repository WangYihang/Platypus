//! What NVIDIA cards do, from one call of `nvidia-smi -q -x`.

// The entry point only exists on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod agent;
mod smi;

#[cfg(target_arch = "wasm32")]
#[extism_pdk::plugin_fn]
pub fn report(request: String) -> extism_pdk::FnResult<String> {
    let run = agent::command("nvidia-smi");
    let report = smi::report(agent::Lang::of(&request), run);
    Ok(serde_json::to_string(&report)?)
}
