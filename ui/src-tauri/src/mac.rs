//! What the window asks of macOS itself: an address opened, the clipboard read, a file chosen.
use std::sync::mpsc;

use block2::RcBlock;
use objc2::rc::Retained;
use objc2::MainThreadMarker;
use objc2_app_kit::{NSModalResponse, NSModalResponseOK, NSOpenPanel, NSPasteboard, NSPasteboardTypeString, NSSavePanel, NSWindow, NSWorkspace};
use objc2_foundation::{NSArray, NSString, NSURL};
use tauri::{AppHandle, Manager};

/// The page a Mac itself opens to see whether a network asks to sign in: such a network answers with its own page.
pub const SIGN_IN: &str = "http://captive.apple.com/hotspot-detect.html";
/// "Date & Time" of System Settings.
pub const TIME_SETTINGS: &str = "x-apple.systempreferences:com.apple.Date-Time-Settings.extension";

const CLIPBOARD_MOST: usize = 1 << 20; // in UTF-16 units: a subscription is never this long

/// An address opened by the program the Mac has for it. False: nothing took it.
pub fn open(address: &str) -> bool {
    NSURL::URLWithString(&NSString::from_str(address)).is_some_and(|url| NSWorkspace::sharedWorkspace().openURL(&url))
}

pub fn clipboard_text() -> String {
    text_of(&NSPasteboard::generalPasteboard())
}

fn text_of(board: &NSPasteboard) -> String {
    // one that is longer is no link: it is left where it is, not copied
    board.stringForType(unsafe { NSPasteboardTypeString }).filter(|t| t.length() <= CLIPBOARD_MOST).map(|t| t.to_string()).unwrap_or_default()
}

/// The system's own panel for one file with this extension, on the main window; empty when it was closed. With a name it
/// asks where to save. Not to be called on the main thread: that is where the panel lives, and this waits for it.
pub fn file_dialog(app: &AppHandle, extension: &str, save_as: &str) -> String {
    let (say, hear) = mpsc::channel();
    let (handle, extension, save_as) = (app.clone(), extension.to_string(), save_as.to_string());
    // when the panel cannot be shown, `say` is dropped, and the wait below ends with nothing
    let _ = app.run_on_main_thread(move || {
        let Some(main) = MainThreadMarker::new() else { return };
        let Some(window) = handle.get_webview_window("main").and_then(|w| w.ns_window().ok()) else { return };
        // the main window is only ever hidden, never closed: it is there for as long as the app runs
        let Some(window) = (unsafe { Retained::retain(window.cast::<NSWindow>()) }) else { return };
        let panel = if save_as.is_empty() {
            Retained::into_super(NSOpenPanel::openPanel(main))
        } else {
            let panel = NSSavePanel::savePanel(main);
            panel.setNameFieldStringValue(&NSString::from_str(&save_as));
            panel
        };
        #[allow(deprecated)] // the newer way needs one more library for the same filter
        panel.setAllowedFileTypes(Some(&NSArray::from_retained_slice(&[NSString::from_str(&extension)])));
        let chosen = panel.clone();
        let done = RcBlock::new(move |answer: NSModalResponse| {
            let path = (answer == NSModalResponseOK).then(|| chosen.URL().and_then(|url| url.path())).flatten();
            let _ = say.send(path.map(|p| p.to_string()).unwrap_or_default());
        });
        panel.beginSheetModalForWindow_completionHandler(&window, &done);
    });
    hear.recv().unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use super::*;

    // on a pasteboard of its own: the clipboard of whoever runs the tests is left alone
    #[test]
    fn the_text_of_the_clipboard() {
        let board = NSPasteboard::pasteboardWithUniqueName();
        assert_eq!(text_of(&board), "", "an empty clipboard");
        for text in ["https://vpn.example.com/s/abc", "ссылка: пример"] {
            board.clearContents();
            assert!(board.setString_forType(&NSString::from_str(text), unsafe { NSPasteboardTypeString }));
            assert_eq!(text_of(&board), text);
        }
        for (long, taken) in [(CLIPBOARD_MOST, CLIPBOARD_MOST), (CLIPBOARD_MOST + 1, 0)] {
            board.clearContents();
            board.setString_forType(&NSString::from_str(&"я".repeat(long)), unsafe { NSPasteboardTypeString });
            assert_eq!(text_of(&board).chars().count(), taken);
        }
    }

    // Nothing is opened here: that there is a program for each address, and a part of System Settings by the name in it.
    // Were that renamed, the button would open System Settings on some other page, without a word.
    #[test]
    fn macos_has_what_the_addresses_name() {
        let taker = |address: &str| NSWorkspace::sharedWorkspace().URLForApplicationToOpenURL(&NSURL::URLWithString(&NSString::from_str(address)).unwrap());
        assert!(taker(TIME_SETTINGS).is_some());
        assert!(taker(SIGN_IN).is_some());
        assert!(taker("mistgate-test-of-no-program:x").is_none());

        let name = TIME_SETTINGS.split_once(':').unwrap().1.as_bytes();
        let pages = std::fs::read_dir("/System/Library/ExtensionKit/Extensions").unwrap();
        let named = |page: std::fs::DirEntry| std::fs::read(page.path().join("Contents/Info.plist")).is_ok_and(|info| info.windows(name.len()).any(|w| w == name));
        assert!(pages.flatten().any(named), "System Settings have no such page");
    }
}
