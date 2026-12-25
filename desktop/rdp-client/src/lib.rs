//! The browser's side of internal/rdp: bytes of the WebSocket go in with `feed`,
//! and `take_output` is what to send. The page draws and reads the input itself.

mod connect;
mod show;

use std::fmt::Display;

use ironrdp_connector::{ClientConnector, credssp::CredsspSequence};
use wasm_bindgen::prelude::*;

use show::Shown;

enum Phase {
    /// The first message was sent, and the desktop's answer to it is awaited.
    Asked(Box<ClientConnector>),
    SignIn(Box<ClientConnector>, Box<CredsspSequence>),
    Connect(Box<ClientConnector>),
    Shown(Box<Shown>),
    Ended,
}

#[wasm_bindgen]
pub struct Client {
    phase: Phase,
    input: Vec<u8>,
    output: Vec<u8>,
}

/// One message, and what is left after it.
fn split(input: &mut Vec<u8>, size: usize) -> Vec<u8> {
    let rest = input.split_off(size);
    std::mem::replace(input, rest)
}

fn text(what: &str, e: impl Display) -> String {
    format!("{what}: {e}")
}

#[wasm_bindgen]
impl Client {
    #[wasm_bindgen(constructor)]
    pub fn new(
        user: String,
        domain: String,
        password: String,
        width: u16,
        height: u16,
    ) -> Result<Client, String> {
        let mut output = Vec::new();
        let connector = connect::ask(user, domain, password, (width, height), &mut output)?;
        Ok(Client {
            phase: Phase::Asked(Box::new(connector)),
            input: Vec::new(),
            output,
        })
    }

    /// Reads what came. An error ends the desktop.
    pub fn feed(&mut self, data: &[u8]) -> Result<(), String> {
        self.input.extend_from_slice(data);
        loop {
            let (next, more) = match std::mem::replace(&mut self.phase, Phase::Ended) {
                Phase::Asked(c) => connect::answered(c, &mut self.input, &mut self.output)?,
                Phase::SignIn(c, s) => connect::sign_in(c, s, &mut self.input, &mut self.output)?,
                Phase::Connect(c) => connect::connect(c, &mut self.input, &mut self.output)?,
                Phase::Shown(mut s) => {
                    let more = s.read(&mut self.input, &mut self.output)?;
                    (Phase::Shown(s), more)
                }
                Phase::Ended => (Phase::Ended, false),
            };
            self.phase = next;
            if !more {
                return Ok(());
            }
        }
    }

    pub fn take_output(&mut self) -> Vec<u8> {
        std::mem::take(&mut self.output)
    }

    /// Width and height, or nothing before there is a picture.
    pub fn size(&self) -> Vec<u16> {
        self.shown()
            .map_or(Vec::new(), |s| vec![s.image.width(), s.image.height()])
    }

    /// The areas that changed since the last call: x, y, width and height of each.
    pub fn take_changes(&mut self) -> Vec<u16> {
        self.shown_mut()
            .map_or(Vec::new(), |s| std::mem::take(&mut s.changes))
    }

    /// An area as the page draws it: red, green, blue and 255.
    pub fn pixels(&self, x: usize, y: usize, width: usize, height: usize) -> Vec<u8> {
        self.shown()
            .map_or(Vec::new(), |s| s.pixels(x, y, width, height))
    }

    /// The pointer, if it is another one now.
    pub fn take_pointer(&mut self) -> Option<Pointer> {
        self.shown_mut().and_then(|s| s.pointer.take())
    }
}

impl Client {
    fn shown(&self) -> Option<&Shown> {
        match &self.phase {
            Phase::Shown(s) => Some(s),
            _ => None,
        }
    }

    fn shown_mut(&mut self) -> Option<&mut Shown> {
        match &mut self.phase {
            Phase::Shown(s) => Some(s),
            _ => None,
        }
    }
}

/// A pointer without a picture is the usual one, or none if it is hidden.
#[wasm_bindgen]
pub struct Pointer {
    pub hidden: bool,
    pub width: u16,
    pub height: u16,
    pub x: u16,
    pub y: u16,
    rgba: Vec<u8>,
}

#[wasm_bindgen]
impl Pointer {
    pub fn pixels(&self) -> Vec<u8> {
        self.rgba.clone()
    }
}
