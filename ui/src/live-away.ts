import { listen } from '@tauri-apps/api/event';

// Calls `gone` when nobody sees the main window any more. WebView2 is told neither that its window was minimized nor that it was
// hidden, so document.hidden may stay false. The window has one size: what resizes it is being minimized, and it hides only when
// it is asked to close. Returns what ends the listening.
export function onAway(gone: () => void) {
  const hidden = () => { if (document.hidden) gone(); };
  const off = ['tauri://resize', 'tauri://close-requested'].map((name) => listen(name, () => gone(), { target: { kind: 'Window', label: 'main' } }));
  document.addEventListener('visibilitychange', hidden);
  return () => { off.forEach((p) => void p.then((un) => un())); document.removeEventListener('visibilitychange', hidden); };
}
