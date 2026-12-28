//! The jails of fail2ban and who is banned, from `fail2ban-client status`.

// The entry point only exists on wasm32.
#![cfg_attr(not(target_arch = "wasm32"), allow(dead_code))]

mod agent;
mod jails;

#[cfg(target_arch = "wasm32")]
#[extism_pdk::plugin_fn]
pub fn report(_: String) -> extism_pdk::FnResult<String> {
    Ok(serde_json::to_string(&jails::report(agent::command))?)
}
