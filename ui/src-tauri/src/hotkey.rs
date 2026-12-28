//! The hotkey that turns the VPN on and off, also with the window closed: one combination held with Windows by a thread
//! of its own, for WM_HOTKEY goes to the thread that asked for it. What a press does is the main window's (live-tray.ts).
use std::ptr::null_mut;
use std::sync::mpsc;

use tokio::sync::oneshot;
use windows_sys::Win32::System::Threading::GetCurrentThreadId;
use windows_sys::Win32::UI::Input::KeyboardAndMouse::{RegisterHotKey, UnregisterHotKey, MOD_ALT, MOD_CONTROL, MOD_NOREPEAT, MOD_SHIFT, VK_F1, VK_F4};
use windows_sys::Win32::UI::WindowsAndMessaging::{GetMessageW, PeekMessageW, PostThreadMessageW, MSG, PM_NOREMOVE, WM_APP, WM_HOTKEY};

/// The modifiers and the key, as RegisterHotKey takes them.
type Keys = (u32, u32);

pub struct Hotkey {
    thread: u32,
    asks: mpsc::Sender<(Option<Keys>, oneshot::Sender<bool>)>,
}

/// "Ctrl+Alt+M": Ctrl, Alt, Shift and a letter, a digit or F1 to F24. None for any other, and for what programs live by:
/// Shift or Ctrl alone with a letter or a digit, and Alt+F4.
fn parse(keys: &str) -> Option<Keys> {
    let (held, key) = keys.rsplit_once('+')?;
    let mut mods = 0;
    for name in held.split('+') {
        mods |= match name {
            "Ctrl" => MOD_CONTROL,
            "Alt" => MOD_ALT,
            "Shift" => MOD_SHIFT,
            _ => return None,
        };
    }
    if let [c @ (b'A'..=b'Z' | b'0'..=b'9')] = key.as_bytes() {
        // Windows' code of a letter or a digit is the character itself
        return (mods != MOD_CONTROL && mods != MOD_SHIFT).then_some((mods, u32::from(*c)));
    }
    let n: u32 = key.strip_prefix('F')?.parse().ok()?;
    if !(1..=24).contains(&n) {
        return None;
    }
    let code = u32::from(VK_F1) + n - 1;
    (mods != MOD_ALT || code != u32::from(VK_F4)).then_some((mods, code))
}

/// `pressed` runs on the hotkey's own thread.
pub fn start(pressed: impl Fn() + Send + 'static) -> Hotkey {
    let (asks, asked) = mpsc::channel::<(Option<Keys>, oneshot::Sender<bool>)>();
    let (ready, started) = mpsc::channel();
    std::thread::spawn(move || unsafe {
        let mut message: MSG = std::mem::zeroed();
        // this call makes the thread its queue: a message posted before it would be lost
        PeekMessageW(&mut message, null_mut(), 0, 0, PM_NOREMOVE);
        let _ = ready.send(GetCurrentThreadId());
        let mut held: Option<Keys> = None;
        let mut id: i32 = 1; // of the combination held: 1 or 2, the next one takes the other
        while GetMessageW(&mut message, null_mut(), 0, 0) > 0 {
            if message.message == WM_HOTKEY && message.wParam == id as usize && held.is_some() {
                pressed();
            }
            while let Ok((wanted, answer)) = asked.try_recv() {
                if answer.is_closed() {
                    continue;
                }
                let same = wanted == held;
                let ok = same || wanted.is_none_or(|(mods, key)| RegisterHotKey(null_mut(), 3 - id, mods | MOD_NOREPEAT, key) != 0);
                // closed: set() could not wake this thread and has said that it failed, so nothing is to change
                let heard = answer.send(ok).is_ok();
                if same || !ok {
                    continue;
                }
                // the old one goes only when Windows has given the new one
                let (gone, id_gone) = if heard { (held, id) } else { (wanted, 3 - id) };
                if gone.is_some() {
                    UnregisterHotKey(null_mut(), id_gone);
                }
                if heard {
                    held = wanted;
                    id = 3 - id;
                }
            }
        }
    });
    Hotkey { thread: started.recv().unwrap_or(0), asks }
}

impl Hotkey {
    /// Empty: none any more. "set"; "need": we do not take such keys from other programs; "busy": Windows did not give them,
    /// another program has them. An error is this program's own: the thread was not reached. After all but "set" the one
    /// before is still held.
    pub async fn set(&self, keys: &str) -> Result<&'static str, &'static str> {
        let wanted = parse(keys);
        if wanted.is_none() && !keys.is_empty() {
            return Ok("need");
        }
        let (answer, mut done) = oneshot::channel();
        // without a thread the answer is dropped here, and `done` fails
        let _ = self.asks.send((wanted, answer));
        if unsafe { PostThreadMessageW(self.thread, WM_APP, 0, 0) } == 0 {
            done.close(); // not woken now, it must not do this at some later message
        }
        match done.await {
            Ok(true) => Ok("set"),
            Ok(false) => Ok("busy"),
            Err(_) => Err("the hotkey's thread does not answer"),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::parse;

    // the numbers are Windows' own: Alt 1, Ctrl 2, Shift 4; F1 is 0x70
    #[test]
    fn a_combination_is_read() {
        assert_eq!(parse("Ctrl+Alt+M"), Some((3, 0x4d)));
        assert_eq!(parse("Ctrl+Alt+Shift+0"), Some((7, 0x30)));
        assert_eq!(parse("Ctrl+Shift+Z"), Some((6, 0x5a)));
        assert_eq!(parse("Alt+9"), Some((1, 0x39)));
        assert_eq!(parse("Shift+F1"), Some((4, 0x70)));
        assert_eq!(parse("Ctrl+F4"), Some((2, 0x73)));
        assert_eq!(parse("Alt+F24"), Some((1, 0x87)));
        assert_eq!(parse("Ctrl+Alt+F"), Some((3, 0x46)));
    }

    #[test]
    fn what_programs_live_by_is_left_to_them() {
        for keys in ["Ctrl+C", "Ctrl+V", "Ctrl+1", "Shift+A", "Shift+5", "Alt+F4"] {
            assert_eq!(parse(keys), None, "{keys}");
        }
    }

    #[test]
    fn anything_else_is_none() {
        for keys in ["", "M", "F5", "+M", "Ctrl+", "Ctrl", "Ctrl+Alt", "Win+M", "Ctrl+Win+M", "ctrl+alt+m", "Ctrl+Alt+m", "Ctrl+Alt+Tab", "Ctrl+Alt+F0", "Ctrl+Alt+F25", "Ctrl+Alt+Ж", "Ctrl+Alt++"] {
            assert_eq!(parse(keys), None, "{keys}");
        }
    }
}
