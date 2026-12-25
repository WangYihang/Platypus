//! The desktop once it is shown.

use ironrdp_connector::connection_activation::{
    ConnectionActivationFactory, ConnectionActivationSequence, ConnectionActivationState,
};
use ironrdp_connector::{ConnectionResult, Sequence as _};
use ironrdp_core::WriteBuf;
use ironrdp_graphics::image_processing::PixelFormat;
use ironrdp_session::image::DecodedImage;
use ironrdp_session::{ActiveStage, ActiveStageBuilder, ActiveStageOutput};

use crate::{Pointer, split, text};

pub struct Shown {
    stage: ActiveStage,
    pub image: DecodedImage,
    pub changes: Vec<u16>,
    pub pointer: Option<Pointer>,
    factory: ConnectionActivationFactory,
    /// The desktop begins again, for example with another size.
    again: Option<Box<ConnectionActivationSequence>>,
}

impl Shown {
    pub fn new(result: ConnectionResult) -> Self {
        let size = result.desktop_size;
        Shown {
            image: DecodedImage::new(PixelFormat::RgbA32, size.width, size.height),
            stage: ActiveStageBuilder {
                static_channels: result.static_channels,
                user_channel_id: result.user_channel_id,
                io_channel_id: result.io_channel_id,
                message_channel_id: result.message_channel_id,
                share_id: result.share_id,
                compression_type: result.compression_type,
                enable_server_pointer: result.enable_server_pointer,
                pointer_software_rendering: result.pointer_software_rendering,
            }
            .build(),
            changes: Vec::new(),
            pointer: None,
            factory: result.activation_factory,
            again: None,
        }
    }

    /// Reads one message, and says whether there was one.
    pub fn read(&mut self, input: &mut Vec<u8>, output: &mut Vec<u8>) -> Result<bool, String> {
        if let Some(sequence) = self.again.take() {
            return self.begin_again(sequence, input, output);
        }
        let info = ironrdp_pdu::find_size(input).map_err(|e| text("message", e))?;
        let Some(info) = info.filter(|i| i.length <= input.len()) else {
            return Ok(false);
        };
        let message = split(input, info.length);
        for out in self
            .stage
            .process(&mut self.image, info.action, &message, None)
            .map_err(|e| text("picture", e.report()))?
        {
            self.take(out, output)?;
        }
        Ok(true)
    }

    fn take(&mut self, out: ActiveStageOutput, output: &mut Vec<u8>) -> Result<(), String> {
        let plain = |hidden| Pointer {
            hidden,
            width: 0,
            height: 0,
            x: 0,
            y: 0,
            rgba: Vec::new(),
        };
        match out {
            ActiveStageOutput::ResponseFrame(frame) => output.extend(frame),
            ActiveStageOutput::GraphicsUpdate(r) => {
                let (right, bottom) = (
                    r.right.min(self.image.width() - 1),
                    r.bottom.min(self.image.height() - 1),
                );
                if r.left <= right && r.top <= bottom {
                    self.changes
                        .extend([r.left, r.top, right - r.left + 1, bottom - r.top + 1]);
                }
            }
            ActiveStageOutput::PointerDefault => self.pointer = Some(plain(false)),
            ActiveStageOutput::PointerHidden => self.pointer = Some(plain(true)),
            ActiveStageOutput::PointerBitmap(p) => {
                self.pointer = Some(Pointer {
                    hidden: p.width == 0 || p.height == 0,
                    width: p.width,
                    height: p.height,
                    x: p.hotspot_x,
                    y: p.hotspot_y,
                    rgba: p.bitmap_data.clone(),
                });
            }
            ActiveStageOutput::DeactivateAll => self.again = Some(Box::new(self.factory.create())),
            ActiveStageOutput::Terminate(why) => return Err(why.to_string()),
            ActiveStageOutput::ServerRedirection(_) => {
                return Err("the desktop is on another host".to_owned());
            }
            _ => {}
        }
        Ok(())
    }

    fn begin_again(
        &mut self,
        mut sequence: Box<ConnectionActivationSequence>,
        input: &mut Vec<u8>,
        output: &mut Vec<u8>,
    ) -> Result<bool, String> {
        let mut out = WriteBuf::new();
        let step = match sequence.next_pdu_hint() {
            None => sequence.step_no_input(&mut out),
            Some(hint) => match hint
                .find_size(input)
                .map_err(|e| text("new beginning", e))?
            {
                Some((_, size)) if size <= input.len() => {
                    let message = split(input, size);
                    sequence.step(&message, None, &mut out)
                }
                _ => {
                    self.again = Some(sequence);
                    return Ok(false);
                }
            },
        };
        step.map_err(|e| text("new beginning", e.report()))?;
        output.extend(out.filled());
        let ConnectionActivationState::Finalized {
            desktop_size,
            share_id,
            enable_server_pointer,
            pointer_software_rendering,
            static_channel_chunk_size,
            ..
        } = sequence.connection_activation_state()
        else {
            self.again = Some(sequence);
            return Ok(true);
        };
        let (main, user) = (sequence.io_channel_id(), sequence.user_channel_id());
        if !self.stage.reactivate(
            main,
            user,
            share_id,
            enable_server_pointer,
            pointer_software_rendering,
            static_channel_chunk_size,
        ) {
            return Err("the desktop began again in a way that is not understood".to_owned());
        }
        self.image =
            DecodedImage::new(PixelFormat::RgbA32, desktop_size.width, desktop_size.height);
        self.changes.clear();
        Ok(true)
    }

    pub fn pixels(&self, x: usize, y: usize, width: usize, height: usize) -> Vec<u8> {
        let (data, stride) = (self.image.data(), self.image.stride());
        let mut out = Vec::with_capacity(4 * width * height);
        for row in y..y + height {
            let from = row * stride + 4 * x;
            out.extend_from_slice(data.get(from..from + 4 * width).unwrap_or_default());
        }
        for pixel in out.chunks_exact_mut(4) {
            pixel[3] = 255;
        }
        out
    }
}
