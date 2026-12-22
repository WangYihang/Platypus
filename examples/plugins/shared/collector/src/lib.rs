//! Shared parts of the Linux inventory collectors. Everything but wasm.rs
//! runs natively, so the plugins test their collectors on fake::FakeHost.

pub mod accounts;
pub mod cron;
pub mod glob;
pub mod host;
pub mod owners;
pub mod page;
pub mod source;
pub mod sockets;
pub mod text;
pub mod tree;
pub mod walk;

#[cfg(any(test, feature = "fake"))]
pub mod fake;

#[cfg(target_arch = "wasm32")]
pub mod wasm;
