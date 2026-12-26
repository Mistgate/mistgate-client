// How many times VPN was switched on or off, in this window and in the tray's: whoever was last says how it is to be.
// live-what.ts asks this before it stops an attempt of its own that was cancelled.
import { invoke } from '@tauri-apps/api/core';

let own = 0; // without the storage this window at least knows of itself
const kept = () => { try { return Number(localStorage.getItem('asks')) || 0; } catch { return 0; } };
export const asks = () => Math.max(own, kept());
export function noteAsk() {
  own = asks() + 1;
  try { localStorage.setItem('asks', String(own)); } catch { /* lasts this start */ }
}
export const disconnectVPN = <T = unknown>() => { noteAsk(); return invoke<T>('rpc', { method: 'disconnect', params: {} }); };
