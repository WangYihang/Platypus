//! Shared parts of the inventory collectors. Everything but wasm.rs
//! runs natively, so the plugins test their collectors on fake::FakeHost.

pub mod accounts;
pub mod cron;
pub mod env;
pub mod glob;
pub mod history;
pub mod homes;
pub mod host;
pub mod owners;
pub mod page;
pub mod sockets;
pub mod source;
pub mod text;
pub mod tree;
pub mod walk;

#[cfg(any(test, feature = "fake"))]
pub mod fake;

#[cfg(target_arch = "wasm32")]
pub mod wasm;
