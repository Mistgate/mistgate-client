//! What the window asks of macOS itself: an address opened, the clipboard read, a file chosen. And the app's place in
//! macOS: its menu at the top of the screen, its icon in the Dock, and the links macOS hands over.
use std::sync::{mpsc, Mutex};

use block2::RcBlock;
use objc2::rc::Retained;
use objc2::MainThreadMarker;
use objc2_app_kit::{NSModalResponse, NSModalResponseOK, NSOpenPanel, NSPasteboard, NSPasteboardTypeString, NSSavePanel, NSWindow, NSWorkspace};
use objc2_foundation::{NSArray, NSString, NSURL};
use tauri::menu::{Menu, MenuEvent, MenuItem, MenuItemKind, PredefinedMenuItem, Submenu};
use tauri::{ActivationPolicy, AppHandle, LogicalPosition, Manager, Rect, RunEvent, WebviewWindow, Wry};

/// The page a Mac itself opens to see whether a network asks to sign in: such a network answers with its own page.
pub const SIGN_IN: &str = "http://captive.apple.com/hotspot-detect.html";
/// "Date & Time" of System Settings.
pub const TIME_SETTINGS: &str = "x-apple.systempreferences:com.apple.Date-Time-Settings.extension";

const CLIPBOARD_MOST: usize = 1 << 20; // in UTF-16 units: a subscription is never this long

/// An address opened by the program the Mac has for it. False: nothing took it. Whether there is one is asked first:
/// macOS may tell the person itself of an address that nothing opens.
pub fn open(address: &str) -> bool {
    url_of(address).is_some_and(|url| {
        let workspace = NSWorkspace::sharedWorkspace();
        workspace.URLForApplicationToOpenURL(&url).is_some() && workspace.openURL(&url)
    })
}

// a link may have letters of any language in it, and not every macOS takes them as they are
fn url_of(address: &str) -> Option<Retained<NSURL>> {
    NSURL::URLWithString(&NSString::from_str(tauri::Url::parse(address).ok()?.as_str()))
}

pub fn clipboard_text() -> String {
    text_of(&NSPasteboard::generalPasteboard())
}

fn text_of(board: &NSPasteboard) -> String {
    // a longer one is no link: the window is not given it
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

/// The items of the menu at the top of the screen that have words of ours, in the order of WORDS.
pub struct AppMenu(Vec<MenuItemKind<Wry>>);

// until the window says them in its language (src/mac-menu.ts, the same order)
const WORDS: [&str; 15] = [
    "Settings…", "Hide Mistgate", "Hide Others", "Show All", "Quit Mistgate", "Edit", "Undo", "Redo", "Cut", "Copy", "Paste", "Select All",
    "Window", "Minimize", "Close",
];

/// Without this menu a text field knows no ⌘C and ⌘V: macOS finds them by the items of "Edit". Closing and quitting are
/// items of our own, for they go the way of the window's own buttons and of the menu bar icon.
pub fn make_menu(app: &AppHandle) -> tauri::Result<()> {
    let [settings, hide, others, all, quit, edit, undo, redo, cut, copy, paste, select, window, minimize, close] = WORDS;
    let own = |id: &str, text: &str, keys: &str| MenuItem::with_id(app, id, text, true, Some(keys));
    let line = || PredefinedMenuItem::separator(app);
    let settings = own("mac-settings", settings, "Cmd+,")?;
    let hide = PredefinedMenuItem::hide(app, Some(hide))?;
    let others = PredefinedMenuItem::hide_others(app, Some(others))?;
    let all = PredefinedMenuItem::show_all(app, Some(all))?;
    let quit = own("mac-quit", quit, "Cmd+Q")?;
    let first = Submenu::with_items(app, "Mistgate", true, &[&settings, &line()?, &hide, &others, &all, &line()?, &quit])?;
    let undo = PredefinedMenuItem::undo(app, Some(undo))?;
    let redo = PredefinedMenuItem::redo(app, Some(redo))?;
    let cut = PredefinedMenuItem::cut(app, Some(cut))?;
    let copy = PredefinedMenuItem::copy(app, Some(copy))?;
    let paste = PredefinedMenuItem::paste(app, Some(paste))?;
    let select = PredefinedMenuItem::select_all(app, Some(select))?;
    let edit = Submenu::with_items(app, edit, true, &[&undo, &redo, &line()?, &cut, &copy, &paste, &select])?;
    let minimize = own("mac-minimize", minimize, "Cmd+M")?;
    let close = own("mac-close", close, "Cmd+W")?;
    let window = Submenu::with_items(app, window, true, &[&minimize, &close])?;
    app.set_menu(Menu::with_items(app, &[&first, &edit, &window])?)?;
    app.on_menu_event(on_menu);
    app.manage(AppMenu(vec![
        MenuItemKind::MenuItem(settings), MenuItemKind::Predefined(hide), MenuItemKind::Predefined(others), MenuItemKind::Predefined(all),
        MenuItemKind::MenuItem(quit), MenuItemKind::Submenu(edit), MenuItemKind::Predefined(undo), MenuItemKind::Predefined(redo),
        MenuItemKind::Predefined(cut), MenuItemKind::Predefined(copy), MenuItemKind::Predefined(paste), MenuItemKind::Predefined(select),
        MenuItemKind::Submenu(window), MenuItemKind::MenuItem(minimize), MenuItemKind::MenuItem(close),
    ]));
    Ok(())
}

impl AppMenu {
    pub fn say(&self, words: &[String]) {
        if words.len() != self.0.len() || !words.iter().all(|w| crate::is_label(w)) {
            return;
        }
        for (item, word) in self.0.iter().zip(words) {
            let _ = match item {
                MenuItemKind::MenuItem(item) => item.set_text(word),
                MenuItemKind::Submenu(item) => item.set_text(word),
                MenuItemKind::Predefined(item) => item.set_text(word),
                _ => Ok(()),
            };
        }
    }
}

fn on_menu(app: &AppHandle, event: MenuEvent) {
    let main = app.get_webview_window("main");
    match event.id().as_ref() {
        "mac-settings" => crate::show_main_window(app, Some("Settings".into())),
        "mac-quit" => crate::quit_app(app),
        "mac-minimize" => {
            let _ = main.filter(|w| w.is_visible().unwrap_or(false)).map(|w| w.minimize()); // a closed one is not in the Dock either
        }
        // the quick panel, when it is the one in front; the main window goes the way of its own button
        "mac-close" => {
            let panel = app.get_webview_window("tray").filter(|w| w.is_visible().unwrap_or(false));
            let _ = panel.map_or_else(|| main.map(|w| w.close()), |w| Some(w.hide()));
        }
        _ => {}
    }
}

/// The menu bar icon until the window has drawn the first one: the shape "off" of src/mac-icon.ts, 36 by 36.
pub const ICON_OFF: &[u8] = include_bytes!("../icons/menu-bar-off.rgba");

// where the quick panel hangs, in points: the icon's centre, the end of the menu bar, the left and the right of that screen
static PANEL: Mutex<Option<[f64; 4]>> = Mutex::new(None);

/// The icon was pressed: the panel goes under it, on the screen of that menu bar. The rectangle is in pixels of that screen,
/// and screens differ in density, so the screen is found by the pointer, which is on the icon.
pub fn panel_under(app: &AppHandle, icon: Rect) {
    let place = || {
        let density = app.primary_monitor().ok()??.scale_factor(); // the pointer is told in pixels of the main screen
        let pointer = app.cursor_position().ok()?.to_logical::<f64>(density);
        let screens: Vec<Screen> = app.available_monitors().ok()?.iter().map(|m| {
            let density = m.scale_factor();
            let (at, size) = (m.position().to_logical::<f64>(density), m.size().to_logical::<f64>(density));
            Screen { density, left: at.x, top: at.y, right: at.x + size.width, bottom: at.y + size.height }
        }).collect();
        let (at, size) = (icon.position.to_physical::<f64>(1.0), icon.size.to_physical::<f64>(1.0)); // pixels already
        under((pointer.x, pointer.y), [at.x, at.y, size.width, size.height], &screens)
    };
    if let Some(place) = place() {
        *PANEL.lock().unwrap() = Some(place);
    }
}

// one screen, in points; of two that touch, the line between them is of the second alone
struct Screen { density: f64, left: f64, top: f64, right: f64, bottom: f64 }

fn under((x, y): (f64, f64), icon: [f64; 4], screens: &[Screen]) -> Option<[f64; 4]> {
    let screen = screens.iter().find(|s| (s.left..s.right).contains(&x) && (s.top..s.bottom).contains(&y))?;
    let [left, top, width, height] = icon.map(|px| px / screen.density);
    Some([left + width / 2.0, top + height, screen.left, screen.right])
}

/// False: the icon was not pressed yet.
pub fn place_panel(window: &WebviewWindow) -> bool {
    let Some([centre, top, left, right]) = *PANEL.lock().unwrap() else { return false };
    let _ = window.set_position(LogicalPosition::new(panel_left(centre, left, right), top));
    true
}

/// The window has 8 points of air at each side of the panel: at the edge of the screen the panel is 8 from it.
fn panel_left(centre: f64, left: f64, right: f64) -> f64 {
    (centre - crate::TRAY_WIDTH / 2.0).min(right - crate::TRAY_WIDTH).max(left)
}

/// The icon in the Dock is there while the main window is: after that Mistgate lives in the menu bar.
/// Not by set_dock_visibility: that one passes over a "hide" within a second of a "show", and takes from every window
/// for good that "Hide Mistgate" hides it.
pub fn dock(app: &AppHandle, shown: bool) {
    let _ = app.set_activation_policy(if shown { ActivationPolicy::Regular } else { ActivationPolicy::Accessory });
}

pub fn on_event(app: &AppHandle, event: RunEvent) {
    match event {
        // a mistgate:// link: macOS tells the app that runs, or the one it has just started, and gives it no argument
        RunEvent::Opened { urls } => {
            // the first good one, as the window asks about one; without any the window comes up, as on Windows
            if !urls.iter().any(|u| crate::offer_link(app, &[u.to_string()])) {
                crate::show_main_window(app, None);
            }
        }
        // a click on the icon in the Dock, or Mistgate opened once more: the window, also when the menu bar has no room
        // for our icon
        RunEvent::Reopen { .. } => crate::show_main_window(app, None),
        _ => {}
    }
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

    #[test]
    fn the_panel_is_under_the_icon_and_on_its_screen() {
        let half = crate::TRAY_WIDTH / 2.0;
        assert_eq!(panel_left(1000.0, 0.0, 1512.0), 1000.0 - half);
        assert_eq!(panel_left(1500.0, 0.0, 1512.0), 1512.0 - crate::TRAY_WIDTH, "at the right edge");
        assert_eq!(panel_left(-1900.0, -1920.0, 0.0), -1920.0, "on a screen at the left of the main one");
        assert_eq!(ICON_OFF.len(), 36 * 36 * 4);

        // the main screen of the usual density, a dense one under it, and the pointer at the very top of that
        let screens = [
            Screen { density: 1.0, left: 0.0, top: 0.0, right: 1920.0, bottom: 1080.0 },
            Screen { density: 2.0, left: 200.0, top: 1080.0, right: 1712.0, bottom: 2062.0 },
        ];
        assert_eq!(under((1010.0, 1080.0), [2000.0, 2160.0, 40.0, 74.0], &screens), Some([1010.0, 1117.0, 200.0, 1712.0]));
        assert_eq!(under((1010.0, 0.0), [1000.0, 0.0, 20.0, 24.0], &screens), Some([1010.0, 24.0, 0.0, 1920.0]));
        assert_eq!(under((5000.0, 0.0), [1000.0, 0.0, 20.0, 24.0], &screens), None);
    }

    #[test]
    fn a_saved_file_is_for_its_owner_only() {
        use std::os::unix::fs::PermissionsExt;
        let path = std::env::temp_dir().join(format!("mistgate-test-{}.json", std::process::id()));
        for text in ["new", "in place of the one that was there"] {
            crate::write_whole(&path, text.as_bytes()).unwrap();
            assert_eq!(std::fs::read_to_string(&path).unwrap(), text);
            assert_eq!(std::fs::metadata(&path).unwrap().permissions().mode() & 0o777, 0o600);
        }
        std::fs::remove_file(&path).unwrap();
    }

    // Nothing is opened here: that there is a program for each address, and a part of System Settings by the name in it.
    // Were that renamed, the button would open System Settings on some other page, without a word.
    #[test]
    fn macos_has_what_the_addresses_name() {
        let taker = |address: &str| NSWorkspace::sharedWorkspace().URLForApplicationToOpenURL(&url_of(address).unwrap());
        assert!(taker(TIME_SETTINGS).is_some());
        assert!(taker(SIGN_IN).is_some() && taker(crate::mac_service::LOGIN_ITEMS).is_some());
        assert!(taker("mistgate-test-of-no-program:x").is_none());
        assert!(!open("mistgate-test-of-no-program:x"));
        assert_eq!(url_of("https://vpn.example.com/s/abc#Пример").unwrap().absoluteString().unwrap().to_string(), "https://vpn.example.com/s/abc#%D0%9F%D1%80%D0%B8%D0%BC%D0%B5%D1%80");

        let pages = std::fs::read_dir("/System/Library/ExtensionKit/Extensions").expect("this macOS keeps the pages of its settings elsewhere");
        let pages: Vec<_> = pages.flatten().collect();
        let named = |name: &[u8], page: &std::fs::DirEntry| std::fs::read(page.path().join("Contents/Info.plist")).is_ok_and(|info| info.windows(name.len()).any(|w| w == name));
        for address in [TIME_SETTINGS, crate::mac_service::LOGIN_ITEMS] {
            let name = address.split_once(':').unwrap().1.as_bytes();
            assert!(pages.iter().any(|page| named(name, page)), "System Settings have no such page: {address}");
        }
    }
}
