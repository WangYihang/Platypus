//! Lab: stdin is the tap (ms, len, bytes) of what an RDP desktop sent, after its TLS;
//! stdout the same as a VNC desktop would have sent it, decoded here.
use std::io::{Read as _, Write as _};

use ironrdp_graphics::image_processing::PixelFormat;
use ironrdp_session::image::DecodedImage;
use ironrdp_web_replay::{PduSource, ProcessResult, ReplayProcessor, ReplayProcessorConfig, UpdateKind};

fn u32le(b: &[u8]) -> usize { u32::from_le_bytes([b[0], b[1], b[2], b[3]]) as usize }
fn out(o: &mut Vec<u8>, ms: usize, m: &[u8]) {
    o.extend((ms as u32).to_le_bytes()); o.extend((m.len() as u32).to_le_bytes()); o.extend(m);
}
/// Raw rectangles, blue-green-red-0.
fn update(img: &DecodedImage, rects: &[(usize, usize, usize, usize)], size: bool) -> Vec<u8> {
    let mut m = vec![0, 0]; m.extend(((rects.len() + usize::from(size)) as u16).to_be_bytes());
    let be = |m: &mut Vec<u8>, v: usize| m.extend((v as u16).to_be_bytes());
    if size { be(&mut m, 0); be(&mut m, 0); be(&mut m, img.width().into()); be(&mut m, img.height().into()); m.extend((-223i32).to_be_bytes()); }
    for &(x, y, w, h) in rects {
        for v in [x, y, w, h] { be(&mut m, v); }
        m.extend([0; 4]);
        for row in y..y + h {
            let at = (row * usize::from(img.width()) + x) * 4;
            for p in img.data()[at..at + w * 4].chunks_exact(4) { m.extend([p[2], p[1], p[0], 0]); }
        }
    }
    m
}

fn main() {
    let every: usize = std::env::args().nth(1).and_then(|a| a.parse().ok()).unwrap_or(30000);
    // At most one picture in so many ms, each with all that changed since the last.
    let gap: usize = std::env::args().nth(2).and_then(|a| a.parse().ok()).unwrap_or(0);
    let (mut last, mut written) = (0usize, 0usize);
    let mut pending: Option<(usize, usize, usize, usize)> = None;
    let mut stdout = std::io::stdout().lock();
    let mut raw = Vec::new(); std::io::stdin().read_to_end(&mut raw).unwrap();
    let (mut all, mut marks, mut p) = (Vec::new(), Vec::new(), 0);
    while p + 8 <= raw.len() {
        let (ms, n) = (u32le(&raw[p..]), u32le(&raw[p + 4..]));
        all.extend_from_slice(&raw[p + 8..p + 8 + n]); marks.push((all.len(), ms)); p += 8 + n;
    }
    let mut config = ReplayProcessorConfig::default();
    config.io_channel_id = 1003;
    let mut proc = ReplayProcessor::new(&config);
    let mut img = DecodedImage::new(PixelFormat::RgbA32, 1280, 800);
    let mut shown: Vec<u8> = Vec::new();
    let mut o = Vec::new();
    let (mut started, mut i, mut mark, mut key, mut errors, mut slow, mut same) = (false, 0, 0, 0usize, 0, 0, 0);
    while i + 3 < all.len() {
        while marks[mark].0 <= i { mark += 1; }
        let ms = marks[mark].1;
        let n = match all[i] {
            3 => usize::from(u16::from_be_bytes([all[i + 2], all[i + 3]])),
            0x30 => match all[i + 1] { 0x82 => 4 + usize::from(u16::from_be_bytes([all[i + 2], all[i + 3]])), 0x81 => 3 + usize::from(all[i + 2]), l => 2 + usize::from(l) },
            _ if all[i + 1] & 0x80 != 0 => usize::from(u16::from_be_bytes([all[i + 1] & 0x7f, all[i + 2]])),
            _ => usize::from(all[i + 1]),
        };
        if n == 0 || i + n > all.len() { break; }
        let pdu = &all[i..i + n]; i += n;
        if pdu[0] == 0x30 { continue; }
        // A picture by the slow path (xrdp): the same data as by the fast path. Only the pictures' channel is read.
        let mut fast = Vec::new();
        if pdu[0] == 3 {
            if pdu.len() < 16 || pdu[7] != 0x68 || pdu[10..12] != [3, 0xeb] { continue; }
            let h = if pdu[13] & 0x80 != 0 { 15 } else { 14 };
            if pdu.len() > h + 20 && pdu[h + 2] & 0xf == 7 && pdu[h + 14] == 2 {
                let body = &pdu[h + 18..];
                if body[0] != 1 { continue; } // a bitmap
                slow += 1;
                let size = body.len() + 3 + 3;
                fast.push(0); fast.extend((size as u16 | 0x8000).to_be_bytes()); fast.push(1); fast.extend((body.len() as u16).to_le_bytes()); fast.extend(body);
            }
        }
        let results = match proc.process_pdu(&mut img, PduSource::Server, if fast.is_empty() { pdu } else { &fast }) { Ok(r) => r, Err(e) => { errors += 1; if errors < 4 { eprintln!("{e:?}"); } continue } };
        let mut dirty: Option<(usize, usize, usize, usize)> = None;
        for r in results { match r {
            ProcessResult::ResolutionChanged { width, height } => {
                img = DecodedImage::new(PixelFormat::RgbA32, width, height);
                shown = vec![0; img.data().len()];
                if !started {
                    let mut hs = b"RFB 003.008\n\x01\x02".to_vec(); hs.extend([0; 20]);
                    hs.extend(width.to_be_bytes()); hs.extend(height.to_be_bytes());
                    hs.extend([32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0, 0, 0, 0, 0]);
                    out(&mut o, ms, &hs); started = true;
                }
                key = 0;
            }
            ProcessResult::FastPath(UpdateKind::Region(r)) => {
                let d = (r.left.into(), r.top.into(), usize::from(r.right) + 1, usize::from(r.bottom) + 1);
                dirty = Some(dirty.map_or(d, |a: (usize, usize, usize, usize)| (a.0.min(d.0), a.1.min(d.1), a.2.max(d.2), a.3.max(d.3))));
            }
            _ => {}
        } }
        if let Some(d) = dirty { pending = Some(pending.map_or(d, |a| (a.0.min(d.0), a.1.min(d.1), a.2.max(d.2), a.3.max(d.3)))); }
        if !started || ms < last + gap { continue; }
        let Some((x0, y0, x1, y1)) = pending.take() else { continue };
        last = ms; stdout.write_all(&o).unwrap(); written += o.len(); o.clear();
        let (w, h) = (usize::from(img.width()), usize::from(img.height()));
        if key == 0 || ms >= key + every {
            out(&mut o, ms, &update(&img, &[(0, 0, w, h)], false)); shown.copy_from_slice(img.data()); key = ms.max(1); continue;
        }
        // Only the 32x32 tiles that really changed.
        let mut rects = Vec::new();
        for ty in (y0 / 32 * 32..y1.min(h)).step_by(32) { for tx in (x0 / 32 * 32..x1.min(w)).step_by(32) {
            let (tw, th) = (32.min(w - tx), 32.min(h - ty));
            let mut changed = false;
            for row in ty..ty + th { let at = (row * w + tx) * 4; if shown[at..at + tw * 4] != img.data()[at..at + tw * 4] { changed = true; shown[at..at + tw * 4].copy_from_slice(&img.data()[at..at + tw * 4]); } }
            if changed { rects.push((tx, ty, tw, th)); } else { same += 1; }
        } }
        if !rects.is_empty() { out(&mut o, ms, &update(&img, &rects, false)); }
    }
    eprintln!("{} bytes in, {} out, {slow} slow-path pictures, {errors} errors, {same} tiles unchanged", all.len(), written + o.len());
    stdout.write_all(&o).unwrap();
}
