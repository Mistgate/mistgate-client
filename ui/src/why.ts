// Why there is no connection, as Home and the tray name it: the service's code -> the design's state.
const WHY: Record<string, string> = {
  auth_rejected: 'key', server_not_found: 'addr', verify_failed: 'nodata', tunnel_failed: 'start', unsupported_os: 'start', cert_rejected: 'cert', no_ipv6: 'ipv6',
};
// no_server_answers, and any code this window does not know: no reason is made up for it
export const whyOf = (code?: string) => WHY[code ?? ''] ?? 'error';
// the network is held closed (the kill switch): after a refused key it says so
export const holdOf = (code?: string) => (code === 'auth_rejected' ? 'kskey' : 'ks');
// The bypass did not start, and it was not the VPN. Why, in the words of `bypassOff`; no reason is made up for another code
export const bypassFailed = (s?: { state: string; route?: string } | null) => s?.state === 'error' && s.route === 'bypass';
export const bypassWhy = (code?: string): 'offline' | 'start' | '' => (code === 'offline' ? 'offline' : code === 'tunnel_failed' ? 'start' : '');
// a call that failed because the service is not there
export const downOf = (e: any) => e?.code === 'service_down' || e?.code === 'timeout';
