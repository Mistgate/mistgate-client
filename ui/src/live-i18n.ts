// The words Home needs around real numbers and dates. The wording is the design's (its sample subscriptions in each
// language); here it is turned into patterns. ponytail: tr, zh and fa follow the design's samples but were not read
// by a native speaker.
import { dayOf } from './moves';

type KeepCode = 'offline' | 'fetch_failed' | 'server_error' | 'unsupported_format';
type AddCode = 'offline' | 'server_error' | 'service_down' | 'timeout' | 'insecure_link' | 'no_servers' | 'unsupported_format' | 'service_error';
type Words = {
  locale: string;
  server: string; // under the scheme's middle square while no server is known by name
  bypass: string; // the Bypass tab's word on Main.html: the quick panel names the mode with it until the design has the mode's own state
  stalls: [string, string, string]; // a download that freezes, on the Bypass: the mark, the line of a site, the note of a service
  quicOff: string; // QUIC of YouTube on the Bypass while personal things are hidden: the design's words for it say that it is a video
  ethernet: string; // a wired network on the Bypass screen (the design draws Wi-Fi and mobile only)
  days: (n: number) => string;
  left: (days: string) => string;
  until: (date: string) => string;
  lifetime: string;
  noEnd: string;
  noCert: string; // a server whose certificate the subscription asks not to check: the mark on its row, and in full
  noCertFull: string;
  wl: [title: string, answers: string, silent: string]; // the channel for allowlists in the diagnostics table
  trayMenu: [open: string, quit: string]; // the tray icon's menu, in the design's words
  noEndCap: string;
  expired: string;
  expiredOn: (date: string) => string;
  expiredMeta: (date: string) => string;
  servers: (n: number) => string;
  gb: string;
  leftOf: (total: string) => string;
  used: string;
  renew: string;
  link: string;
  file: string;
  stale: (time: string, why?: string) => string; // why: the service's code in words (keep); none: a generic failure
  validUntil: string;
  add: (servers: string) => string;
  dnsReplaced: string;
  dnsReplacedLine: (replaced: number, checked: number) => string;
  foreignCut: string;
  // why a subscription has stopped, by the service's code (inactive: by the panel's status)
  subErr: Record<string, string>;
  // why the last update failed while the saved copy goes on, by the service's code (the head of the "stale" line)
  keep: Record<KeepCode, string>;
  // the add sheet, for a link that failed with no words of the panel's own (they win), by the service's code
  addTitle: Record<string, string>; // the add sheet's title where it is not the subscription's server that is silent
  addErr: Record<AddCode, string>;
  onlyKinds: (kinds: string) => string; // the add sheet, "no_servers": what the subscription holds instead
  // other VPNs and DPI-bypass tools running on this machine (the design has no row for them yet)
  neighbours: [name: string, verdict: string, meta: string];
  throttled: string; // the speed through the VPN falls after the first seconds
  pathMtu: { name: string; ok: (n: number) => string; warn: (n: number) => string; unknown: string }; // the path MTU row of the network check
  // the bypass did not start (its page and the tray): the title of Bypass.html, the two reasons as Home says them (Main.logic.js), the tray's "Try again"
  bypassOff: { t: string; offline: string; start: string; again: string };
  silent: [title: string, text: string]; // Diagnostics, where the speed would be, while the service does not answer: as Home says it (Main.logic.js, svcask)
  home: string; // the way to Home from there, as the pill of the other screens says it
  diagFail: Record<string, [title: string, text: string]>; // why a network check did not run, by the service's code
  // the banner on Home while another VPN is on this PC: a title, the line for a VPN that takes all traffic, the line for one
  // that is only on (both with the VPN's name), and the name for a VPN the service cannot name
  otherVpn: { title: string; hard: (name: string) => string; soft: (name: string) => string; unknown: string };
  fromOwner: string; // over what the VPN's owner announces, on Home and in Settings: the words of Main.logic.js (BN.news)
  newsMore: [more: string, less: string]; // the button under a long one in Settings
  off: string; // a switch that is off, as a short state (the kill switch on the Routes screen)
  modes: [only: string, all: string, smart: string]; // the route modes on Home's chip, worded as on the Routes screen
  allVpn: string; // Routes, "Everything", while the service does not answer: what is set, not whether it is so now. The head of the mode's own line there (Routes.html)
  // the Routes test line, in the design's own words: the three verdicts, then why (%s: the rule's name)
  // Windows notifications, after the design's samples: a title and a text each
  notify: { hotkey: { on: string; off: string; closed: string }; lost: [string, string]; backup: [string, (way: string, note: string) => string]; moved: [string, (way: string) => string]; ends: [(days: string, n: string) => string, (name: string, date: string) => string]; removed: [string, (name: string) => string]; portal: [string, string]; pause: { title: string; open: string; closed: string; maybe: string } };
  // the VPN came back by itself, the subscription is good again (Status.renewed_unix): the line on Home, then the notification's title and text
  renewed: [line: string, title: string, text: string];
  // The moves between servers (live-moves.ts): the tab "Server changes" and the line on Home. {n}: a server or a protocol, {y}: why, {w}: when.
  // why: by the service's code, "other" is any code not here; about a server, then about a protocol of one
  mv: {
    pathNote: (name: string, why: string) => string; // the notification of a move to another path of the same server
    to: string; back: string; proto: string; path: string; pick: string; why: Record<string, [server: string, protocol: string]>; upgrade: string; return: string;
    today: string; yesterday: string; many: (n: number, from: string, to: string, server: boolean) => string; // server: every move was to another server
    since: (date: string) => string; sinceTime: string; week: string;
    home: { to: string; proto: string; path: string }; when: [today: string, yesterday: string, other: string];
  };
  found: (n: number) => string; // Diagnostics, over the network's list and in the summary that is copied: how many problems there are
  // Diagnostics, the row about crashes of the service: how many in 7 days and when the last one was (`when`); today: `mv.when` has no such word
  crash: { today: string; line: (n: number, when: string) => string };
  conns: (vpn: number, direct: number, bypass: number) => string; // "Active now" on Routes: a program's open connections, by their way
  tgAdd: (place: string) => string; // the label of a Telegram proxy's button; the place may be unknown
  // Diagnostics, the "ask for help" sheet: why the diagnostics were not sent
  // support asks for diagnostics: the message on Home and Diagnostics, the notification and the window (its parts in the order of live-ask)
  ask: Record<'title' | 'why' | 'view' | 'later' | 'you' | 'go' | 'no' | 'inside' | 'ph' | 'send' | 'sending' | 'okT' | 'nil' | 'code' | 'copy' | 'done' | 'noT' | 'soon' | 'unrun' | 'again' | 'close', string> & { parts: [name: string, what: string][]; never: string[]; size: (kb: number) => string };
  // a file of the service came damaged from the disk (live-damaged.ts): part, all: of the routing rules
  lost: Record<'settings' | 'part' | 'all' | 'subs', [title: string, why: string, open: string]>;
  dbg: { wait: (min: number) => string; offline: string; gone: string; full: string; fail: string; look: string };
  synced: (time: string) => string; // Settings, Subscription: when it was last taken from the provider
  chk: [vpn: string, direct: string, blocked: string, all: string, on: string, notSelected: string, goesDirect: string, notException: string];
  lists: { region: (cc: string) => string; entries: (n: string) => string; updated: (time: string) => string; failed: string; checking: string }; // rows of the Lists sheet
  // Diagnostics, "What to do" (what.ts): a card's title, the line under it and its button; what follows the button; the facts
  // and the rows that go with a reason. {n}: a server's or a program's name, {t}: a time ("3 days", "2 hours ago")
  wd: Record<'ended' | 'endedAt' | 'endedS' | 'traffic' | 'trafficS' | 'page' | 'removed' | 'removedS' | 'add' | 'portal' | 'portalS' | 'signIn' | 'ks' | 'ksS' | 'connect'
    | 'offline' | 'offlineS' | 'again' | 'behind' | 'ahead' | 'clockS' | 'time' | 'other' | 'otherAny' | 'otherS' | 'key' | 'keyS' | 'refresh' | 'server' | 'serverS' | 'to'
    | 'start' | 'startS' | 'retry' | 'noflow' | 'noflowS' | 'cert' | 'certS' | 'ipv6' | 'ipv6S' | 'pick' | 'silent' | 'silentS' | 'tip' | 'nothing' | 'nothingS' | 'routes' | 'ok' | 'okS' | 'old' | 'oldS'
    | 'checking' | 'cancel' | 'helped' | 'helpedS' | 'subOk' | 'done' | 'also' | 'no' | 'nomore' | 'renewed' | 'renewedB' | 'signed' | 'fixed' | 'check' | 'fail'
    | 'more' | 'recheck' | 'notRun' | 'noNet' | 'cant' | 'cantS' | 'waits' | 'accepted' | 'pc' | 'pcOk' | 'pcBehind' | 'pcAhead' | 'badCert' | 'badCertS' | 'needV6' | 'refused' | 'refusedS' | 'silentOne' | 'silentOneS', string>
    & { rows: Record<'portal' | 'ks' | 'offline', [name: string, verdict: string, meta: string]> };
};

const ruForm = (n: number, one: string, few: string, many: string) =>
  ({ one, few, many, other: many } as Record<string, string>)[new Intl.PluralRules('ru').select(n)];
const enForm = (n: number, one: string, other: string) => (n === 1 ? one : other);
// only the ways there are; what is counted is named once, at the first (in Farsi at each). A number stays on the line of its word
const byWay = (names: [vpn: string, direct: string, bypass: string], first: (n: number, way: string) => string, more: (n: number, way: string) => string, comma = ', ') =>
  (...n: [vpn: number, direct: number, bypass: number]) => names.flatMap((way, i) => (n[i] ? [[n[i], way] as const] : [])).map(([k, way], i) => (i ? more : first)(k, way).replace(' ', '\u00a0')).join(comma);

const WORDS: Record<string, Words> = {
  en: {
    conns: byWay(['through VPN', 'direct', 'through bypass'], (n, w) => `${n} ${enForm(n, 'connection', 'connections')} ${w}`, (n, w) => `${n} ${w}`),
    locale: 'en-US', server: 'Server', bypass: 'Bypass', ethernet: 'Ethernet', quicOff: 'disabled', stalls: ["downloads freeze", "opens, but downloads freeze", "Your internet provider cuts downloads off after the first kilobytes. The bypass did not help, try the VPN"], wl: ["For allowlists","answers","no answer"], trayMenu: ["Open Mistgate", "Quit"], noCert: 'no cert check', noCertFull: 'certificate not checked', days: (n) => `${n} ${enForm(n, 'day', 'days')}`, left: (d) => `${d} left`, until: (d) => `until ${d}`,
    lifetime: 'Lifetime', noEnd: 'no end date', noEndCap: 'No end date', expired: 'Expired', expiredOn: (d) => `on ${d}`,
    expiredMeta: (d) => `expired ${d}`, servers: (n) => `${n} ${enForm(n, 'server', 'servers')}`, gb: 'GB',
    leftOf: (t) => `left of ${t}`, used: 'used · no cap', renew: 'renew to use', link: 'Link', file: 'File',
    stale: (t, why = 'Couldn’t update') => `${why} · using the copy from ${t}`, validUntil: 'valid until', add: (s) => `Add ${s}`,
    dnsReplaced: "Some site addresses are replaced on this network", dnsReplacedLine: (n, m) => `${n} of ${m} test sites got a replaced address`, foreignCut: "Some foreign sites are cut off on this network",
    subErr: {"device_removed":"This device was removed from the subscription · add the link again","device_blocked":"This device is blocked by the VPN owner","link_changed":"The link was replaced · paste the new one","device_limit":"Device limit reached · remove a device on the subscription page","device_exists":"This device is already registered · remove it on the subscription page","app_disabled":"The app is switched off for this account · ask the VPN owner","disabled":"The subscription is turned off by the VPN owner","expired":"The subscription has expired","limited":"The traffic is used up","client_api_off":"The VPN owner doesn’t allow the app for this subscription · ask them","user_inactive":"The subscription isn’t active · ask the VPN owner","too_many_requests":"Too many requests · wait a few minutes and try again"},
    keep: {"offline":"No internet","fetch_failed":"The subscription server didn’t answer","server_error":"The subscription server returned an error","unsupported_format":"Update the app to read this subscription"},
    addTitle: { offline: 'No internet', server_error: 'The subscription server returned an error', service_down: 'The Mistgate service is not responding' },
    addErr: {"offline":"Connect to a network and try again","server_error":"Try again in a minute. If it doesn’t help, message the VPN owner","service_down":"Wait a moment and try again","timeout":"No answer in time. Try again in a minute","insecure_link":"A link without encryption (http) isn’t accepted. Ask for a link that starts with https","no_servers":"This subscription has no servers the app can use","unsupported_format":"The app can’t read this kind of subscription. Update the app or ask the VPN owner for another link","service_error":"The app couldn’t add this. Try again, and restart Mistgate if it repeats"},
    onlyKinds: (k) => `The subscription has only protocols the app doesn’t support: ${k}`,
    neighbours: ["Other VPN programs","Found","They can break the connection: close them while Mistgate is on"],
    throttled: "Speed through the VPN falls after the first seconds",
    pathMtu: { name: "Path MTU", ok: (n) => `${n} bytes · packets pass whole`, warn: (n) => `${n} bytes · less than the tunnel needs; sites may hang`, unknown: "The server doesn’t answer ping · can’t measure" },
    bypassOff: { t: "Bypass did not start", offline: "No internet", start: "Another VPN or an antivirus may have got in the way", again: "Try again" },
    silent: ["Service isn’t responding", "Mistgate needs its background service to connect"],
    home: 'Open Home',
    diagFail: { no_subscription: ["Nothing to check yet", "Add a subscription first: the check tests its servers"], offline: ["No internet", "Connect to a network and run the check again"] },
    fromOwner: 'From the VPN owner',
    newsMore: ['Show full text', 'Show less'],
    otherVpn: { title: 'Another VPN is running', hard: (n) => `${n} is taking all traffic — turn it off, or Mistgate may not work`, soft: (n) => `${n} is on — if sites don’t open, turn it off`, unknown: 'another VPN' },
    off: 'off',
    modes: ['Only selected', 'Everything', 'Smart'],
    allVpn: 'All traffic through VPN',
    notify: { hotkey: { on: 'VPN is on', off: 'VPN is off', closed: 'VPN is off, the internet is blocked' }, pause: { title: 'The pause ended, but VPN didn’t connect', open: 'You’re online without the VPN. Open Mistgate to see why', closed: 'The internet is blocked. Open Mistgate to see why', maybe: 'Open Mistgate to see why' }, lost: ['Connection lost', 'No answer for 30 seconds. Mistgate keeps trying.'], backup: ['Switched to a backup way', (way, note) => `Mistgate moved you to ${way}. ${note}.`], moved: ['Switched to another path', (way) => `Mistgate moved you to ${way}.`], ends: [(days) => `Subscription ends in ${days}`, (name, date) => `${name} ends on ${date}. Renew it to keep VPN working.`], removed: ['This PC was removed', (name) => `It’s no longer in ${name}, so VPN can’t connect.`], portal: ['The network wants you to sign in', 'Open Mistgate to get to the sign-in page'] },
    renewed: ["Subscription is active again, VPN is on", "VPN is back on", "The subscription is active again, so Mistgate connected by itself."],
    mv: {
      pathNote: (name, why) => `New path to ${name}.${why && ` ${why}.`}`,
      to: 'Switched to {n}', back: 'Back on {n}', proto: 'Changed protocol to {n}', path: 'New path to {n}', pick: 'You picked {n}',
      why: {
        no_server_answers: ['{n} didn’t answer', '{n} didn’t answer'], verify_failed: ['{n} passed no traffic', '{n} passed no traffic'], server_not_found: ['the address of {n} wasn’t found', 'the server address for {n} wasn’t found'],
        tunnel_failed: ['couldn’t connect to {n}', 'couldn’t connect over {n}'], session_lost: ['the connection to {n} dropped', 'the {n} connection dropped'], degraded: ['{n} worked poorly', '{n} worked poorly'], other: ['{n} didn’t work', '{n} didn’t work'],
      },
      upgrade: 'This path is faster', return: 'It’s available on this network again', today: 'Today', yesterday: 'Yesterday',
      many: (n, a, b, server) => `The ${server ? 'server' : 'path'} changed ${n} times ${a === b ? `at ${a}` : `between ${a} and ${b}`}`,
      since: (d) => `The server hasn’t changed since ${d}`, sinceTime: 'The server hasn’t changed since {t}', week: 'The server hasn’t changed in 7 days',
      home: { to: 'Switched to {n} {w}: {y}', proto: 'Changed protocol {w}: {y}', path: 'Changed path {w}: {y}' }, when: ['at\u00a0{t}', 'yesterday at\u00a0{t}', 'on {d} at\u00a0{t}'],
    },
    found: (n) => `${n} ${enForm(n, 'problem', 'problems')}`,
    crash: { today: 'today at\u00a0{t}', line: (n, w) => (n === 1 ? `Once in 7 days, ${w}` : `${n} times in 7 days, last ${w}`) },
    tgAdd: (p) => `Add proxy ${p && p + ' '}to Telegram`,
    ask: { title: 'The VPN owner asks for diagnostics', why: 'It helps fix your connection', view: 'Review', later: 'Not now', you: 'You', go: 'Goes only to the VPN owner', no: 'Never included', parts: [['System', 'App, service and Windows versions, settings, service crashes'], ['Checks', 'Latest diagnostics results'], ['Service log', 'Last 24 h, secrets already removed']], never: ['Computer name', 'Sites you open', 'Keys', 'Your IP'], inside: 'Show contents', size: (n) => `About ${n} KB`, ph: 'What happened? Optional', send: 'Send', sending: 'Sending…', okT: 'Sent to the VPN owner', nil: 'Nothing to do', code: 'If the VPN owner asks for a code, give this one', copy: 'Copy', done: 'Done', noT: 'Couldn’t send', soon: 'Try again later', unrun: 'No recent checks. Tick System or Service log', again: 'Try again', close: 'Close' },
    lost: { settings: ['Some settings were reset', 'The settings file was damaged. Check the kill switch and auto-connect', 'Open Settings'], part: ['Some routing rules are gone', 'The rules file was damaged. Check which sites and apps use the VPN', 'Open Routes'], all: ['Routing rules were reset', 'The rules file was damaged. Check which sites and apps use the VPN', 'Open Routes'], subs: ['Subscriptions are gone from this PC', 'Their file couldn’t be read. Add the subscription again with the same link', 'Add subscription'] },
    dbg: { wait: (min) => `You can send again in ${min} min`, offline: 'No connection to the VPN owner’s server. Try again later', gone: 'The VPN owner no longer waits for these diagnostics', full: 'The VPN owner’s storage for diagnostics is full. Tell them directly', fail: 'Couldn’t send. Try again later', look: 'This is what will be sent. Check it and press Send again' },
    synced: (t) => `Updated ${t}`,
    chk: ['VPN', 'Direct', 'Blocked', 'Rule: Everything mode', 'Rule: “%s” is on', 'Rule: not in your selection', 'Rule: “%s” goes direct', 'Rule: not an exception'],
    lists: { region: (cc) => `Addresses of ${cc}`, entries: (n) => `${n} entries`, updated: (t) => `updated ${t}`, failed: 'Couldn’t update', checking: 'Checking the link…' },
    wd: {
      ended: 'The subscription ended', endedAt: 'The subscription ended {t}', endedS: 'Ask the VPN owner to renew it, the link stays the same', traffic: 'The subscription has no traffic left',
      trafficS: 'Wait for the reset or ask the VPN owner to add more', page: 'Open subscription page', removed: 'This PC was removed from the subscription', removedS: 'Add the link again', add: 'Add a subscription',
      portal: 'The network wants you to sign in', portalS: 'Open its page and sign in', signIn: 'Open sign-in page', ks: 'The internet is blocked while VPN is off', ksS: 'This is how “Block internet without VPN” works',
      connect: 'Connect VPN', offline: 'This PC has no internet', offlineS: 'Check the Wi-Fi or the cable, then try again', again: 'Check again', behind: 'The PC clock is {t} behind', ahead: 'The PC clock is {t} ahead',
      clockS: 'Servers may refuse the connection because of this', time: 'Open time settings', other: 'Another VPN is running: {n}', otherAny: 'Another VPN is running',
      otherS: 'Two at once get in each other’s way. Close it, then check again', key: 'The server didn’t accept the key', keyS: 'The subscription may have changed. Update it', refresh: 'Update subscription', server: '{n} doesn’t answer',
      serverS: '{n} does, you can switch to it', to: 'Switch to {n}', start: 'VPN didn’t start on this PC', startS: 'Another VPN or an antivirus may be in the way', retry: 'Try again', noflow: 'Nothing opens through VPN',
      noflowS: 'The server answers, but sites don’t load through it', cert: 'The server’s certificate didn’t match', certS: 'Connecting to it isn’t safe', ipv6: 'This network has no IPv6', ipv6S: '{n} needs it',
      pick: 'Choose another server', silent: 'No server answers', silentS: 'There is internet, but the servers are silent. This network may not let them through, or they are down. It can’t be told from here',
      tip: 'Share internet from your phone and check again. If it works there, the first network is the reason', nothing: 'The check found nothing',
      nothingS: 'Servers answer and the network lets them through. If one site doesn’t open, look it up in Routes', routes: 'Open Routes', ok: 'Everything works', okS: 'Servers answer and the network lets them through',
      old: 'Checked {t}', oldS: 'Check again', checking: 'Checking whether it helped…', cancel: 'Cancel', helped: 'That helped', helpedS: '{n} answers, VPN is on', subOk: 'The subscription is active again', done: 'Done',
      also: 'That didn’t help: {n} doesn’t answer either', no: 'That didn’t help', nomore: 'That didn’t help. No other cause in sight', renewed: 'Renewed? Let’s check the subscription', renewedB: 'Check subscription',
      signed: 'Signed in? Let’s check the network', fixed: 'Fixed the time? Let’s check the connection', check: 'Check', fail: 'Couldn’t check', more: 'Also found: {n}', recheck: 'Check the network again', notRun: 'Not checked',
      noNet: 'No connection', cant: 'Can’t check', cantS: 'The servers don’t answer', waits: 'waiting for sign-in', accepted: '{n} accepted', pc: 'PC clock', pcOk: 'Correct', pcBehind: '{t} behind', pcAhead: '{t} ahead', badCert: 'Didn’t match',
      badCertS: 'Answers, but its certificate didn’t match', needV6: 'Needs IPv6, and this network has none',
      refused: 'Refused', refusedS: 'Answers, but doesn’t accept the connection', silentOne: 'No answer', silentOneS: 'No way to it got an answer', rows: { portal: ['Network sign-in', 'Waiting', 'Without a sign-in this network gives no internet'], ks: ['Protection', 'Internet is blocked', '“Block internet without VPN”: “Always”'], offline: ['Internet', 'None', 'No address answers'] },
    },
  },
  ru: {
    conns: byWay(['через VPN', 'напрямую', 'через обход'], (n, w) => `${n} ${ruForm(n, 'соединение', 'соединения', 'соединений')} ${w}`, (n, w) => `${n} ${w}`),
    locale: 'ru-RU', server: 'Сервер', bypass: 'Обход', ethernet: 'Ethernet', quicOff: 'отключён', stalls: ["загрузка обрывается", "открывается, но загрузка обрывается", "Интернет-провайдер обрывает загрузку после первых килобайт. Обход не помог, попробуйте VPN"], wl: ["Для белых списков","отвечает","не отвечает"], trayMenu: ["Открыть Mistgate", "Выход"], noCert: 'без проверки', noCertFull: 'без проверки сертификата', days: (n) => `${n} ${ruForm(n, 'день', 'дня', 'дней')}`, left: (d) => `осталось ${d}`, until: (d) => `до ${d}`,
    lifetime: 'Бессрочно', noEnd: 'бессрочно', noEndCap: 'Бессрочно', expired: 'Истекла', expiredOn: (d) => d,
    expiredMeta: (d) => `истекла ${d}`, servers: (n) => `${n} ${ruForm(n, 'сервер', 'сервера', 'серверов')}`, gb: 'ГБ',
    leftOf: (t) => `осталось из ${t}`, used: 'израсходовано · без лимита', renew: 'продлите, чтобы пользоваться', link: 'Ссылка', file: 'Файл',
    stale: (t, why = 'Не удалось обновить') => `${why} · используется копия от ${t}`, validUntil: 'действует до', add: (s) => `Добавить ${s}`,
    dnsReplaced: "В этой сети подменяют адреса некоторых сайтов", dnsReplacedLine: (n, m) => `Подменён адрес у ${n} из ${m} проверенных сайтов`, foreignCut: "Часть зарубежных сайтов в этой сети недоступна",
    subErr: {"device_removed":"Это устройство удалено из подписки · добавьте ссылку заново","device_blocked":"Это устройство заблокировано владельцем VPN","link_changed":"Ссылку заменили · вставьте новую","device_limit":"Достигнут лимит устройств · удалите одно на странице подписки","device_exists":"Это устройство уже зарегистрировано · удалите его на странице подписки","app_disabled":"Приложение отключено для этого аккаунта · обратитесь к владельцу VPN","disabled":"Подписка отключена владельцем VPN","expired":"Срок подписки истёк","limited":"Трафик израсходован","client_api_off":"Владелец VPN не разрешает приложение для этой подписки · обратитесь к нему","user_inactive":"Подписка не активна · обратитесь к владельцу VPN","too_many_requests":"Слишком много запросов · подождите несколько минут и повторите"},
    keep: {"offline":"Нет интернета","fetch_failed":"Сервер подписки не ответил","server_error":"Сервер подписки ответил ошибкой","unsupported_format":"Обновите приложение, чтобы читать эту подписку"},
    addTitle: { offline: 'Нет интернета', server_error: 'Сервер подписки ответил ошибкой', service_down: 'Служба Mistgate не отвечает' },
    addErr: {"offline":"Подключитесь к сети и повторите","server_error":"Повторите через минуту. Если не поможет, напишите владельцу VPN","service_down":"Подождите немного и повторите","timeout":"Ответ не пришёл вовремя. Повторите через минуту","insecure_link":"Ссылка без шифрования (http) не принимается. Попросите ссылку, которая начинается с https","no_servers":"В подписке нет серверов, которые приложение умеет использовать","unsupported_format":"Приложение не умеет читать такую подписку. Обновите приложение или попросите у владельца VPN другую ссылку","service_error":"Приложению не удалось это добавить. Повторите; если не помогает, перезапустите Mistgate"},
    onlyKinds: (k) => `В подписке только протоколы, которые приложение не поддерживает: ${k}`,
    neighbours: ["Другие VPN-программы","Найдены","Они могут мешать соединению: закройте их, пока включён Mistgate"],
    throttled: "Скорость через VPN падает после первых секунд",
    pathMtu: { name: "MTU пути", ok: (n) => `${n} байт — пакеты проходят целиком`, warn: (n) => `${n} байт — меньше, чем нужно туннелю; сайты могут зависать`, unknown: "Сервер не отвечает на ping — не измерить" },
    bypassOff: { t: "Обход не запустился", offline: "Нет интернета", start: "Мог помешать другой VPN или антивирус", again: "Повторить" },
    silent: ["Служба не отвечает", "Для подключения Mistgate нужна фоновая служба"],
    home: 'Открыть главную',
    diagFail: { no_subscription: ["Пока нечего проверять", "Сначала добавьте подписку: проверка тестирует её серверы"], offline: ["Нет интернета", "Подключитесь к сети и запустите проверку снова"] },
    fromOwner: 'От владельца VPN',
    newsMore: ['Показать полностью', 'Свернуть'],
    otherVpn: { title: 'Работает другой VPN', hard: (n) => `${n} забирает весь трафик — выключите его, иначе Mistgate может не работать`, soft: (n) => `${n} включён — если сайты не открываются, выключите его`, unknown: 'другой VPN' },
    off: 'выключен',
    modes: ['Только выбранное', 'Всё', 'Умный'],
    allVpn: 'Весь трафик через VPN',
    notify: { hotkey: { on: 'VPN включён', off: 'VPN выключен', closed: 'VPN выключен, интернет закрыт' }, pause: { title: 'Пауза закончилась, но VPN не подключился', open: 'Интернет сейчас без VPN. Откройте Mistgate, чтобы узнать причину', closed: 'Интернет закрыт. Откройте Mistgate, чтобы узнать причину', maybe: 'Откройте Mistgate, чтобы узнать причину' }, lost: ['Связь потеряна', 'Нет ответа 30 секунд. Mistgate пробует снова.'], backup: ['Перешли на резервный путь', (way, note) => `Mistgate перевёл вас на ${way}. ${note}.`], moved: ['Перешли на другой путь', (way) => `Mistgate перевёл вас на ${way}.`], ends: [(days) => `Подписка заканчивается через ${days}`, (name, date) => `«${name}» заканчивается ${date}. Продлите её, чтобы VPN продолжал работать.`], removed: ['Этот ПК удалён', (name) => `Компьютера больше нет в подписке «${name}» — VPN не подключится.`], portal: ['Сеть просит войти', 'Откройте Mistgate, чтобы попасть на страницу входа'] },
    renewed: ["Подписка снова действует, VPN включён", "VPN снова включён", "Подписка снова действует, Mistgate подключился сам."],
    mv: {
      pathNote: (name, why) => `Сменили путь к серверу ${name}.${why && ` ${why}.`}`,
      to: 'Перешли на {n}', back: 'Вернулись на {n}', proto: 'Сменили протокол на {n}', path: 'Сменили путь к серверу {n}', pick: 'Вы выбрали {n}',
      why: {
        no_server_answers: ['{n} не ответил', '{n} не ответил'], verify_failed: ['{n} не пропускал трафик', '{n} не пропускал трафик'], server_not_found: ['не нашли адрес сервера {n}', 'не нашли адрес сервера для {n}'],
        tunnel_failed: ['не удалось подключиться к серверу {n}', 'не удалось подключиться по {n}'], session_lost: ['связь с сервером {n} оборвалась', 'связь по {n} оборвалась'], degraded: ['{n} работал плохо', '{n} работал плохо'], other: ['{n} не работал', '{n} не работал'],
      },
      upgrade: 'Этот путь быстрее', return: 'Он снова доступен в этой сети', today: 'Сегодня', yesterday: 'Вчера',
      many: (n, a, b, server) => `${a === b ? `В ${a}` : `С ${a} до ${b}`} ${server ? 'сервер' : 'путь'} менялся ${n} ${ruForm(n, 'раз', 'раза', 'раз')}`,
      since: (d) => `Сервер не менялся ${/^2\D/.test(d) ? 'со' : 'с'} ${d}`, sinceTime: 'Сервер не менялся с {t}', week: 'За 7 дней сервер не менялся',
      home: { to: 'Перешли на {n} {w}: {y}', proto: 'Сменили протокол {w}: {y}', path: 'Сменили путь {w}: {y}' }, when: ['в\u00a0{t}', 'вчера в\u00a0{t}', '{d} в\u00a0{t}'],
    },
    found: (n) => `${n} ${ruForm(n, 'проблема', 'проблемы', 'проблем')}`,
    crash: { today: 'сегодня в\u00a0{t}', line: (n, w) => `${n} ${ruForm(n, 'раз', 'раза', 'раз')} за 7 дней, ${n === 1 ? '' : 'последний '}${w}` },
    tgAdd: (p) => `Добавить прокси ${p && p + ' '}в Telegram`,
    ask: { title: 'Владелец VPN просит диагностику', why: 'Это поможет починить подключение', view: 'Посмотреть', later: 'Не сейчас', you: 'Вы', go: 'Уйдёт только владельцу VPN', no: 'Никогда не включаем', parts: [['Система', 'Версии приложения, службы и Windows, настройки, сбои службы'], ['Проверки', 'Последние результаты диагностики'], ['Журнал службы', 'Последние 24 ч, секреты уже удалены']], never: ['Имя компьютера', 'Сайты, которые вы открываете', 'Ключи', 'Ваш IP'], inside: 'Что внутри', size: (n) => `Около ${n} КБ`, ph: 'Что случилось? Необязательно', send: 'Отправить', sending: 'Отправляем…', okT: 'Отправлено владельцу VPN', nil: 'Ничего делать не нужно', code: 'Если владелец VPN спросит код, назовите этот', copy: 'Копировать', done: 'Готово', noT: 'Не удалось отправить', soon: 'Попробуйте позже', unrun: 'Свежих проверок нет. Отметьте «Систему» или «Журнал службы»', again: 'Повторить', close: 'Закрыть' },
    lost: { settings: ['Часть настроек сбросилась', 'Файл настроек был повреждён. Проверьте Kill switch и автоподключение', 'Открыть настройки'], part: ['Часть правил маршрутов пропала', 'Файл правил был повреждён. Проверьте, какие сайты и программы идут через VPN', 'Открыть маршруты'], all: ['Правила маршрутов сбросились', 'Файл правил был повреждён. Проверьте, какие сайты и программы идут через VPN', 'Открыть маршруты'], subs: ['Подписки пропали с этого компьютера', 'Файл с ними не удалось прочитать. Добавьте подписку заново по той же ссылке', 'Добавить подписку'] },
    dbg: { wait: (min) => `Отправить снова можно через ${min} мин`, offline: 'Нет связи с сервером владельца VPN. Попробуйте позже', gone: 'Владелец VPN больше не ждёт эту диагностику', full: 'У владельца VPN закончилось место для диагностики. Сообщите ему напрямую', fail: 'Не удалось отправить. Попробуйте позже', look: 'Вот что будет отправлено. Проверьте и нажмите «Отправить» ещё раз' },
    synced: (t) => `Обновлено ${t}`,
    chk: ['VPN', 'Напрямую', 'Заблокирован', 'Правило: режим «Всё»', 'Правило: «%s» включено', 'Правило: нет в вашем выборе', 'Правило: «%s» идёт напрямую', 'Правило: не исключение'],
    lists: { region: (cc) => `Адреса ${cc}`, entries: (n) => `записей: ${n}`, updated: (t) => `обновлён ${t}`, failed: 'Не удалось обновить', checking: 'Проверяем ссылку…' },
    wd: {
      ended: 'Подписка закончилась', endedAt: 'Подписка закончилась {t}', endedS: 'Попросите владельца VPN продлить её, ссылка останется той же', traffic: 'Трафик подписки закончился',
      trafficS: 'Дождитесь сброса или попросите владельца VPN добавить', page: 'Открыть страницу подписки', removed: 'Этот компьютер убрали из подписки', removedS: 'Добавьте ссылку ещё раз', add: 'Добавить подписку',
      portal: 'Сеть просит войти', portalS: 'Откройте её страницу и войдите', signIn: 'Открыть страницу входа', ks: 'Интернет закрыт, пока VPN выключен', ksS: 'Так работает «Блокировать интернет без VPN»', connect: 'Подключить VPN',
      offline: 'На компьютере нет интернета', offlineS: 'Проверьте Wi-Fi или кабель и повторите', again: 'Проверить ещё раз', behind: 'Часы компьютера отстают на {t}', ahead: 'Часы компьютера спешат на {t}',
      clockS: 'Из-за этого серверы могут не принять подключение', time: 'Открыть настройки времени', other: 'Работает ещё один VPN: {n}', otherAny: 'Работает ещё один VPN',
      otherS: 'Вдвоём они мешают друг другу. Закройте его и проверьте ещё раз', key: 'Сервер не принял ключ', keyS: 'Подписка могла измениться. Обновите её', refresh: 'Обновить подписку', server: '{n} не отвечает',
      serverS: '{n} отвечает, можно перейти на него', to: 'Перейти на {n}', start: 'VPN не запустился на этом компьютере', startS: 'Мог помешать другой VPN или антивирус', retry: 'Повторить', noflow: 'Через VPN ничего не открывается',
      noflowS: 'Сервер отвечает, но сайты через него не загружаются', cert: 'Сертификат сервера не подошёл', certS: 'Подключаться к нему небезопасно', ipv6: 'В этой сети нет IPv6', ipv6S: 'Он нужен серверу {n}',
      pick: 'Выбрать другой сервер', silent: 'Ни один сервер не отвечает', silentS: 'Интернет есть, а серверы молчат. Их может не пропускать эта сеть, или они сами не работают. Отсюда это не различить',
      tip: 'Раздайте интернет с телефона и проверьте снова. Если там заработает, дело в первой сети', nothing: 'Проверка ничего не нашла',
      nothingS: 'Серверы отвечают, сеть их пропускает. Если не открывается один сайт, посмотрите его в «Маршрутах»', routes: 'Открыть «Маршруты»', ok: 'Всё работает', okS: 'Серверы отвечают, сеть их пропускает',
      old: 'Проверка сделана {t}', oldS: 'Проверьте ещё раз', checking: 'Проверяем, помогло ли…', cancel: 'Отменить', helped: 'Помогло', helpedS: '{n} отвечает, VPN подключён', subOk: 'Подписка снова действует', done: 'Готово',
      also: 'Не помогло: {n} тоже не отвечает', no: 'Не помогло', nomore: 'Не помогло. Другой причины не видно', renewed: 'Продлили? Проверим подписку', renewedB: 'Проверить подписку', signed: 'Вошли? Проверим сеть',
      fixed: 'Исправили время? Проверим подключение', check: 'Проверить', fail: 'Не удалось проверить', more: 'Ещё нашли: {n}', recheck: 'Проверить сеть ещё раз', notRun: 'Не проверяли', noNet: 'Нет подключения', cant: 'Не проверить',
      cantS: 'Серверы не отвечают', waits: 'ждёт входа', accepted: '{n} приняли', pc: 'Часы компьютера', pcOk: 'Идут верно', pcBehind: 'Отстают на {t}', pcAhead: 'Спешат на {t}', badCert: 'Не подошёл', badCertS: 'Отвечает, но сертификат не подошёл',
      needV6: 'Нужен IPv6, а в этой сети его нет',
      refused: 'Отказал', refusedS: 'Отвечает, но не принимает подключение', silentOne: 'Не отвечает', silentOneS: 'Ни один путь не получил ответа', rows: { portal: ['Вход в сеть', 'Ждёт входа', 'Без входа эта сеть не пускает в интернет'], ks: ['Защита', 'Интернет закрыт', '«Блокировать интернет без VPN»: «Всегда»'], offline: ['Интернет', 'Нет', 'Не отвечает ни один адрес'] },
    },
  },
  tr: {
    conns: byWay(['VPN ile', 'doğrudan', 'atlatma ile'], (n, w) => `${n} bağlantı ${w}`, (n, w) => `${n} ${w}`),
    locale: 'tr-TR', server: 'Sunucu', bypass: 'Atlatma', ethernet: 'Ethernet', quicOff: 'kapalı', stalls: ["indirme kesiliyor", "açılıyor, ama indirme kesiliyor", "İnternet sağlayıcısı indirmeyi ilk kilobaytlardan sonra kesiyor. Atlatma işe yaramadı, VPN deneyin"], wl: ["Beyaz listeler için","yanıt veriyor","yanıt yok"], trayMenu: ["Mistgate’i aç", "Çıkış"], noCert: 'doğrulamasız', noCertFull: 'sertifika doğrulanmıyor', days: (n) => `${n} gün`, left: (d) => `${d} kaldı`, until: (d) => `bitiş: ${d}`,
    lifetime: 'Süresiz', noEnd: 'süresiz', noEndCap: 'Süresiz', expired: 'Süresi doldu', expiredOn: (d) => d,
    expiredMeta: (d) => `${d} tarihinde bitti`, servers: (n) => `${n} sunucu`, gb: 'GB',
    leftOf: (t) => `kalan / ${t}`, used: 'kullanıldı · sınırsız', renew: 'kullanmak için yenileyin', link: 'Bağlantı', file: 'Dosya',
    stale: (t, why = 'Güncellenemedi') => `${why} · ${t} kopyası kullanılıyor`, validUntil: 'bitiş tarihi', add: (s) => `${s} ekle`,
    dnsReplaced: "Bu ağda bazı site adresleri değiştiriliyor", dnsReplacedLine: (n, m) => `${m} test sitesinden ${n} tanesinin adresi değiştirilmiş`, foreignCut: "Bu ağda bazı yabancı siteler kesiliyor",
    subErr: {"device_removed":"Bu cihaz abonelikten kaldırıldı · bağlantıyı yeniden ekleyin","device_blocked":"Bu cihaz VPN sahibi tarafından engellendi","link_changed":"Bağlantı değiştirildi · yenisini yapıştırın","device_limit":"Cihaz sınırına ulaşıldı · abonelik sayfasında bir cihazı kaldırın","device_exists":"Bu cihaz zaten kayıtlı · abonelik sayfasında kaldırın","app_disabled":"Uygulama bu hesap için kapatıldı · VPN sahibine başvurun","disabled":"Abonelik VPN sahibi tarafından kapatıldı","expired":"Aboneliğin süresi doldu","limited":"Trafik tükendi","client_api_off":"VPN sahibi bu abonelikte uygulamaya izin vermiyor · VPN sahibine başvurun","user_inactive":"Abonelik etkin değil · VPN sahibine başvurun","too_many_requests":"Çok fazla istek · birkaç dakika bekleyip tekrar deneyin"},
    keep: {"offline":"İnternet yok","fetch_failed":"Abonelik sunucusu yanıt vermedi","server_error":"Abonelik sunucusu hata döndürdü","unsupported_format":"Bu aboneliği okumak için uygulamayı güncelleyin"},
    addTitle: { offline: 'İnternet yok', server_error: 'Abonelik sunucusu hata döndürdü', service_down: 'Mistgate hizmeti yanıt vermiyor' },
    addErr: {"offline":"Bir ağa bağlanıp tekrar deneyin","server_error":"Bir dakika sonra tekrar deneyin. Düzelmezse VPN sahibine yazın","service_down":"Biraz bekleyip tekrar deneyin","timeout":"Zamanında yanıt gelmedi. Bir dakika sonra tekrar deneyin","insecure_link":"Şifrelenmemiş (http) bağlantı kabul edilmez. https ile başlayan bir bağlantı isteyin","no_servers":"Bu abonelikte uygulamanın kullanabileceği sunucu yok","unsupported_format":"Uygulama bu tür aboneliği okuyamıyor. Uygulamayı güncelleyin ya da VPN sahibinden başka bir bağlantı isteyin","service_error":"Uygulama bunu ekleyemedi. Tekrar deneyin; sürerse Mistgate’i yeniden başlatın"},
    onlyKinds: (k) => `Abonelikte yalnızca uygulamanın desteklemediği protokoller var: ${k}`,
    neighbours: ["Diğer VPN programları","Bulundu","Bağlantıyı bozabilirler: Mistgate açıkken onları kapatın"],
    throttled: "VPN üzerinden hız ilk saniyelerden sonra düşüyor",
    pathMtu: { name: "Yol MTU’su", ok: (n) => `${n} bayt — paketler bütün geçiyor`, warn: (n) => `${n} bayt — tünelin ihtiyacından az; siteler takılabilir`, unknown: "Sunucu ping’e yanıt vermiyor — ölçülemiyor" },
    bypassOff: { t: "Atlatma başlamadı", offline: "İnternet yok", start: "Başka bir VPN veya antivirüs engellemiş olabilir", again: "Tekrar dene" },
    silent: ["Hizmet yanıt vermiyor", "Mistgate’in bağlanmak için arka plan hizmetine ihtiyacı var"],
    home: 'Ana sayfayı aç',
    diagFail: { no_subscription: ["Henüz kontrol edilecek bir şey yok", "Önce bir abonelik ekleyin: kontrol onun sunucularını test eder"], offline: ["İnternet yok", "Bir ağa bağlanın ve kontrolü yeniden başlatın"] },
    fromOwner: 'VPN sahibinden',
    newsMore: ['Tamamını göster', 'Daralt'],
    otherVpn: { title: 'Başka bir VPN çalışıyor', hard: (n) => `${n} tüm trafiği alıyor — kapatın, yoksa Mistgate çalışmayabilir`, soft: (n) => `${n} açık — siteler açılmazsa kapatın`, unknown: 'başka bir VPN' },
    off: 'kapalı',
    modes: ['Yalnızca seçilenler', 'Her şey', 'Akıllı'],
    allVpn: 'Tüm trafik VPN üzerinden',
    notify: { hotkey: { on: 'VPN açıldı', off: 'VPN kapatıldı', closed: 'VPN kapatıldı, internet engelli' }, pause: { title: 'Duraklatma bitti ama VPN bağlanamadı', open: 'İnternet şu anda VPN’siz. Nedenini görmek için Mistgate’i açın', closed: 'İnternet engelli. Nedenini görmek için Mistgate’i açın', maybe: 'Nedenini görmek için Mistgate’i açın' }, lost: ['Bağlantı koptu', '30 saniyedir yanıt yok. Mistgate denemeyi sürdürüyor.'], backup: ['Yedek yola geçildi', (way, note) => `Mistgate sizi ${way} yoluna geçirdi. ${note}.`], moved: ['Başka bir yola geçildi', (way) => `Mistgate sizi ${way} yoluna geçirdi.`], ends: [(_days, n) => `Abonelik ${n} gün sonra bitiyor`, (name, date) => `“${name}” ${date} tarihinde bitiyor. VPN’in çalışması için yenileyin.`], removed: ['Bu bilgisayar kaldırıldı', (name) => `Artık “${name}” içinde değil, bu yüzden VPN bağlanamıyor.`], portal: ['Ağ oturum açmanızı istiyor', 'Oturum açma sayfasına gitmek için Mistgate’i açın'] },
    renewed: ["Abonelik yeniden etkin, VPN açık", "VPN yeniden açık", "Abonelik yeniden etkin, Mistgate kendiliğinden bağlandı."],
    mv: {
      pathNote: (name, why) => `Yol değişti: ${name}.${why && ` ${why}.`}`,
      to: '{n} sunucusuna geçildi', back: '{n} sunucusuna dönüldü', proto: 'Protokol değişti: {n}', path: 'Yol değişti: {n}', pick: 'Seçiminiz: {n}',
      why: {
        no_server_answers: ['{n} yanıt vermedi', '{n} yanıt vermedi'], verify_failed: ['{n} trafik geçirmedi', '{n} trafik geçirmedi'], server_not_found: ['{n} sunucusunun adresi bulunamadı', '{n} için sunucu adresi bulunamadı'],
        tunnel_failed: ['{n} sunucusuna bağlanılamadı', '{n} ile bağlanılamadı'], session_lost: ['{n} bağlantısı koptu', '{n} bağlantısı koptu'], degraded: ['{n} kötü çalıştı', '{n} kötü çalıştı'], other: ['{n} çalışmadı', '{n} çalışmadı'],
      },
      upgrade: 'Bu yol daha hızlı', return: 'Bu ağda yeniden kullanılabiliyor', today: 'Bugün', yesterday: 'Dün',
      many: (n, a, b, server) => `${a === b ? `Saat ${a}:` : `${a} ile ${b} arasında`} ${server ? 'sunucu' : 'yol'} ${n} kez değişti`,
      since: (d) => `Sunucu ${d} tarihinden beri değişmedi`, sinceTime: '{t} saatinden beri sunucu değişmedi', week: '7 gündür sunucu değişmedi',
      home: { to: '{n} sunucusuna geçildi ({w}): {y}', proto: 'Protokol değişti ({w}): {y}', path: 'Yol değişti ({w}): {y}' }, when: ['{t}', 'dün {t}', '{d} {t}'],
    },
    found: (n) => `${n} sorun`,
    crash: { today: 'bugün {t}', line: (n, w) => `7 günde ${n} kez, ${n === 1 ? '' : 'sonuncusu '}${w}` },
    tgAdd: (p) => (p ? `${p} proxy’sini Telegram’a ekle` : 'Proxy’yi Telegram’a ekle'),
    ask: { title: 'VPN sahibi tanılama istiyor', why: 'Bağlantınızı düzeltmeye yardımcı olur', view: 'İncele', later: 'Şimdi değil', you: 'Siz', go: 'Yalnızca VPN sahibine gider', no: 'Asla eklenmez', parts: [['Sistem', 'Uygulama, hizmet ve Windows sürümleri, ayarlar, hizmet çökmeleri'], ['Denetimler', 'Son tanılama sonuçları'], ['Hizmet günlüğü', 'Son 24 saat, gizli bilgiler çıkarıldı']], never: ['Bilgisayar adı', 'Açtığınız siteler', 'Anahtarlar', 'IP’niz'], inside: 'İçeriği göster', size: (n) => `Yaklaşık ${n} KB`, ph: 'Ne oldu? İsteğe bağlı', send: 'Gönder', sending: 'Gönderiliyor…', okT: 'VPN sahibine gönderildi', nil: 'Bir şey yapmanız gerekmiyor', code: 'VPN sahibi kod sorarsa bunu söyleyin', copy: 'Kopyala', done: 'Bitti', noT: 'Gönderilemedi', soon: 'Daha sonra deneyin', unrun: 'Yakın zamanda denetim yapılmadı. Sistem veya Hizmet günlüğü kutusunu işaretleyin', again: 'Tekrar dene', close: 'Kapat' },
    lost: { settings: ['Bazı ayarlar sıfırlandı', 'Ayarlar dosyası bozulmuştu. Kill switch ve “Başlangıçta bağlan” ayarlarını denetleyin', 'Ayarları aç'], part: ['Bazı rota kuralları kayboldu', 'Kurallar dosyası bozulmuştu. Hangi sitelerin ve uygulamaların VPN’den geçtiğini denetleyin', 'Rotaları aç'], all: ['Rota kuralları sıfırlandı', 'Kurallar dosyası bozulmuştu. Hangi sitelerin ve uygulamaların VPN’den geçtiğini denetleyin', 'Rotaları aç'], subs: ['Abonelikler artık bu bilgisayarda yok', 'Dosyaları okunamadı. Aboneliği aynı bağlantıyla yeniden ekleyin', 'Abonelik ekle'] },
    dbg: { wait: (min) => `${min} dk sonra yeniden gönderebilirsiniz`, offline: 'VPN sahibinin sunucusuna bağlanılamadı. Daha sonra deneyin', gone: 'VPN sahibi artık bu tanılama verisini beklemiyor', full: 'VPN sahibinin tanılama deposu dolu. Ona doğrudan bildirin', fail: 'Gönderilemedi. Daha sonra deneyin', look: 'Gönderilecek olan bu. Kontrol edip yeniden Gönder’e basın' },
    synced: (t) => `Güncellendi: ${t}`,
    chk: ['VPN', 'Doğrudan', 'Engelli', 'Kural: “Her şey” modu', 'Kural: “%s” açık', 'Kural: seçiminizde yok', 'Kural: “%s” doğrudan gider', 'Kural: istisna değil'],
    lists: { region: (cc) => `${cc} adresleri`, entries: (n) => `${n} kayıt`, updated: (t) => `güncellendi: ${t}`, failed: 'Güncellenemedi', checking: 'Bağlantı kontrol ediliyor…' },
    wd: {
      ended: 'Abonelik sona erdi', endedAt: 'Abonelik {t} sona erdi', endedS: 'VPN sahibinden uzatmasını isteyin, bağlantı aynı kalır', traffic: 'Abonelikte trafik kalmadı',
      trafficS: 'Sıfırlanmasını bekleyin veya VPN sahibinden eklemesini isteyin', page: 'Abonelik sayfasını aç', removed: 'Bu bilgisayar abonelikten kaldırıldı', removedS: 'Bağlantıyı yeniden ekleyin', add: 'Abonelik ekle',
      portal: 'Ağ oturum açmanızı istiyor', portalS: 'Sayfasını açın ve oturum açın', signIn: 'Oturum açma sayfasını aç', ks: 'VPN kapalıyken internet kapalı', ksS: '“VPN yokken interneti engelle” böyle çalışır', connect: 'VPN’e bağlan',
      offline: 'Bu bilgisayarda internet yok', offlineS: 'Wi-Fi’yi veya kabloyu kontrol edip yeniden deneyin', again: 'Yeniden denetle', behind: 'Bilgisayarın saati {t} geri', ahead: 'Bilgisayarın saati {t} ileri',
      clockS: 'Sunucular bu yüzden bağlantıyı kabul etmeyebilir', time: 'Saat ayarlarını aç', other: 'Başka bir VPN çalışıyor: {n}', otherAny: 'Başka bir VPN çalışıyor',
      otherS: 'İkisi birlikte birbirini engeller. Onu kapatıp yeniden denetleyin', key: 'Sunucu anahtarı kabul etmedi', keyS: 'Abonelik değişmiş olabilir. Güncelleyin', refresh: 'Aboneliği güncelle', server: '{n} yanıt vermiyor',
      serverS: '{n} yanıt veriyor, ona geçebilirsiniz', to: '{n} sunucusuna geç', start: 'VPN bu bilgisayarda başlamadı', startS: 'Başka bir VPN veya antivirüs engellemiş olabilir', retry: 'Tekrar dene',
      noflow: 'VPN üzerinden hiçbir şey açılmıyor', noflowS: 'Sunucu yanıt veriyor ama siteler onun üzerinden yüklenmiyor', cert: 'Sunucunun sertifikası uymadı', certS: 'Ona bağlanmak güvenli değil', ipv6: 'Bu ağda IPv6 yok',
      ipv6S: '{n} için IPv6 gerekiyor', pick: 'Başka sunucu seç', silent: 'Hiçbir sunucu yanıt vermiyor',
      silentS: 'İnternet var ama sunucular sessiz. Bu ağ onları geçirmiyor olabilir ya da kendileri çalışmıyordur. Buradan ayırt edilemez', tip: 'Telefonunuzdan internet paylaşıp yeniden denetleyin. Orada çalışırsa sorun ilk ağdadır',
      nothing: 'Denetim bir şey bulmadı', nothingS: 'Sunucular yanıt veriyor, ağ onları geçiriyor. Tek bir site açılmıyorsa ona “Rotalar”da bakın', routes: '“Rotalar”ı aç', ok: 'Her şey çalışıyor',
      okS: 'Sunucular yanıt veriyor, ağ onları geçiriyor', old: 'Denetim {t} yapıldı', oldS: 'Yeniden denetleyin', checking: 'İşe yarayıp yaramadığı denetleniyor…', cancel: 'İptal', helped: 'İşe yaradı',
      helpedS: '{n} yanıt veriyor, VPN bağlı', subOk: 'Abonelik yeniden geçerli', done: 'Bitti', also: 'İşe yaramadı: {n} de yanıt vermiyor', no: 'İşe yaramadı', nomore: 'İşe yaramadı. Başka bir neden görünmüyor',
      renewed: 'Uzattınız mı? Aboneliği denetleyelim', renewedB: 'Aboneliği denetle', signed: 'Oturum açtınız mı? Ağı denetleyelim', fixed: 'Saati düzelttiniz mi? Bağlantıyı denetleyelim', check: 'Denetle', fail: 'Denetlenemedi',
      more: 'Ayrıca bulundu: {n}', recheck: 'Ağı yeniden denetle', notRun: 'Denetlenmedi', noNet: 'Bağlantı yok', cant: 'Denetlenemiyor', cantS: 'Sunucular yanıt vermiyor', waits: 'oturum bekliyor', accepted: '{n} kabul etti',
      pc: 'Bilgisayarın saati', pcOk: 'Doğru', pcBehind: '{t} geri', pcAhead: '{t} ileri', badCert: 'Uymadı', badCertS: 'Yanıt veriyor ama sertifikası uymadı', needV6: 'IPv6 gerekiyor, bu ağda yok',
      refused: 'Reddetti', refusedS: 'Yanıt veriyor ama bağlantıyı kabul etmiyor', silentOne: 'Yanıt yok', silentOneS: 'Hiçbir yoldan yanıt gelmedi', rows: { portal: ['Ağda oturum', 'Bekleniyor', 'Oturum açılmadan bu ağ internet vermez'], ks: ['Koruma', 'İnternet kapalı', '“VPN yokken interneti engelle”: “Her zaman”'], offline: ['İnternet', 'Yok', 'Hiçbir adres yanıt vermiyor'] },
    },
  },
  zh: {
    conns: byWay(['经过 VPN', '直连', '走绕过'], (n, w) => `${n} 个连接${w}`, (n, w) => `${n} 个${w}`, '，'),
    locale: 'zh-CN', server: '服务器', bypass: '绕过', ethernet: '以太网', quicOff: '已禁用', stalls: ["下载中断", "能打开，但下载中断", "运营商在传输最初几 KB 后中断下载。绕过没有帮助，请尝试 VPN"], wl: ["白名单专用","有响应","无响应"], trayMenu: ["打开 Mistgate", "退出"], noCert: '未验证', noCertFull: '不验证证书', days: (n) => `${n} 天`, left: (d) => `剩余 ${d}`, until: (d) => `至 ${d}`,
    lifetime: '永久', noEnd: '无到期日', noEndCap: '无到期日', expired: '已到期', expiredOn: (d) => d,
    expiredMeta: (d) => `已于 ${d}到期`, servers: (n) => `${n} 个服务器`, gb: 'GB',
    leftOf: (t) => `剩余 / 共 ${t}`, used: '已用 · 无上限', renew: '续订后可用', link: '链接', file: '文件',
    stale: (t, why = '更新失败') => `${why} · 正在使用 ${t} 的副本`, validUntil: '有效期至', add: (s) => `添加 ${s}`,
    dnsReplaced: "此网络会替换部分网站的地址", dnsReplacedLine: (n, m) => `${m} 个测试网站中有 ${n} 个的地址被替换`, foreignCut: "此网络屏蔽了部分境外网站",
    subErr: {"device_removed":"此设备已从订阅中移除 · 请重新添加链接","device_blocked":"此设备已被 VPN 所有者封禁","link_changed":"链接已更换 · 请粘贴新链接","device_limit":"设备数已达上限 · 请在订阅页面移除一台设备","device_exists":"此设备已注册 · 请在订阅页面将其移除","app_disabled":"此账户已停用本应用 · 请联系 VPN 所有者","disabled":"订阅已被 VPN 所有者停用","expired":"订阅已到期","limited":"流量已用完","client_api_off":"VPN 所有者不允许此订阅使用本应用 · 请联系 VPN 所有者","user_inactive":"订阅未生效 · 请联系 VPN 所有者","too_many_requests":"请求过于频繁 · 请等几分钟再试"},
    keep: {"offline":"无网络","fetch_failed":"订阅服务器没有响应","server_error":"订阅服务器返回错误","unsupported_format":"请更新应用以读取此订阅"},
    addTitle: { offline: '无网络', server_error: '订阅服务器返回错误', service_down: 'Mistgate 服务没有响应' },
    addErr: {"offline":"请连接网络后重试","server_error":"请一分钟后重试。如果仍然不行，请联系 VPN 所有者","service_down":"请稍等后重试","timeout":"等待响应超时。请一分钟后重试","insecure_link":"不接受未加密（http）的链接。请索取以 https 开头的链接","no_servers":"此订阅中没有应用可用的服务器","unsupported_format":"应用无法读取这种订阅。请更新应用，或向 VPN 所有者索取其他链接","service_error":"应用无法添加此订阅。请重试；若仍失败，请重启 Mistgate"},
    onlyKinds: (k) => `订阅中只有应用不支持的协议：${k}`,
    neighbours: ["其他 VPN 程序","已发现","它们可能干扰连接：使用 Mistgate 时请关闭它们"],
    throttled: "通过 VPN 的速度在最初几秒后下降",
    pathMtu: { name: "路径 MTU", ok: (n) => `${n} 字节 — 数据包可完整通过`, warn: (n) => `${n} 字节 — 小于隧道所需；网站可能卡住`, unknown: "服务器不响应 ping — 无法测量" },
    bypassOff: { t: "绕过未能启动", offline: "无网络", start: "可能受到其他 VPN 或杀毒软件的影响", again: "重试" },
    silent: ["服务无响应", "Mistgate 需要后台服务才能连接"],
    home: '打开主页',
    diagFail: { no_subscription: ["暂无可检查的内容", "请先添加订阅：检查会测试其中的服务器"], offline: ["无网络连接", "请连接网络后重新检查"] },
    fromOwner: '来自 VPN 所有者',
    newsMore: ['展开全文', '收起'],
    otherVpn: { title: '另一个 VPN 正在运行', hard: (n) => `${n} 正在接管全部流量——请将其关闭，否则 Mistgate 可能无法工作`, soft: (n) => `${n} 已开启——如果网站打不开，请将其关闭`, unknown: '另一个 VPN' },
    off: '已关闭',
    modes: ['仅所选', '全部', '智能'],
    allVpn: '所有流量走 VPN',
    notify: { hotkey: { on: 'VPN 已开启', off: 'VPN 已关闭', closed: 'VPN 已关闭，网络已阻断' }, pause: { title: '暂停已结束，但 VPN 未能连接', open: '当前互联网未经过 VPN。打开 Mistgate 查看原因', closed: '网络已阻断。打开 Mistgate 查看原因', maybe: '打开 Mistgate 查看原因' }, lost: ['连接已断开', '30 秒无响应。Mistgate 正在重试。'], backup: ['已切换到备用线路', (way, note) => `Mistgate 已将您切换到 ${way}。${note}。`], moved: ['已切换到其他线路', (way) => `Mistgate 已将您切换到 ${way}。`], ends: [(_days, n) => `订阅将在 ${n} 天后到期`, (name, date) => `“${name}”将于 ${date} 到期。续订后 VPN 才能继续使用。`], removed: ['这台电脑已被移除', (name) => `这台电脑已不在“${name}”中，VPN 无法连接。`], portal: ['网络需要登录', '打开 Mistgate 进入登录页面'] },
    renewed: ["订阅已恢复有效，VPN 已开启", "VPN 已重新开启", "订阅已恢复有效，Mistgate 已自动连接。"],
    mv: {
      pathNote: (name, why) => `已更换到 ${name} 的线路。${why && `${why}。`}`,
      to: '已切换到 {n}', back: '已切回 {n}', proto: '协议已改为 {n}', path: '已更换到 {n} 的线路', pick: '您选择了 {n}',
      why: {
        no_server_answers: ['{n} 无响应', '{n} 无响应'], verify_failed: ['{n} 不通流量', '{n} 不通流量'], server_not_found: ['找不到 {n} 的地址', '找不到 {n} 的服务器地址'],
        tunnel_failed: ['无法连接到 {n}', '无法通过 {n} 连接'], session_lost: ['与 {n} 的连接中断', '{n} 连接中断'], degraded: ['{n} 质量差', '{n} 质量差'], other: ['{n} 无法使用', '{n} 无法使用'],
      },
      upgrade: '此线路更快', return: '在此网络中已恢复可用', today: '今天', yesterday: '昨天',
      many: (n, a, b, server) => `${a === b ? a : `${a} 至 ${b}`} ${server ? '服务器' : '线路'}切换了 ${n} 次`,
      since: (d) => `自 ${d}以来服务器未切换过`, sinceTime: '自 {t} 以来服务器未切换过', week: '7 天内服务器未切换过',
      home: { to: '{w} 已切换到 {n}：{y}', proto: '{w} 已更换协议：{y}', path: '{w} 已更换线路：{y}' }, when: ['{t}', '昨天 {t}', '{d} {t}'],
    },
    found: (n) => `${n} 个问题`,
    crash: { today: '今天 {t}', line: (n, w) => `7 天内 ${n} 次，${n === 1 ? '' : '最近一次'}${w}` },
    tgAdd: (p) => (p ? `将代理 ${p} 添加到 Telegram` : '将代理添加到 Telegram'),
    ask: { title: 'VPN 所有者请求诊断信息', why: '这有助于修复您的连接', view: '查看', later: '暂不', you: '您', go: '只发送给 VPN 所有者', no: '绝不包含', parts: [['系统', '应用、服务和 Windows 版本，设置，服务崩溃'], ['检查', '最新诊断结果'], ['服务日志', '最近 24 小时，敏感信息已移除']], never: ['电脑名称', '访问的网站', '密钥', '您的 IP'], inside: '查看内容', size: (n) => `约 ${n} KB`, ph: '发生了什么？（选填）', send: '发送', sending: '正在发送…', okT: '已发送给 VPN 所有者', nil: '无需任何操作', code: '如果 VPN 所有者询问代码，请提供此代码', copy: '复制', done: '完成', noT: '发送失败', soon: '请稍后再试', unrun: '近期没有检查结果。请勾选“系统”或“服务日志”', again: '重试', close: '关闭' },
    lost: { settings: ['部分设置已重置', '设置文件曾损坏。请检查 Kill Switch 和“启动时连接”', '打开设置'], part: ['部分路由规则丢失', '规则文件曾损坏。请检查哪些网站和应用走 VPN', '打开路由'], all: ['路由规则已重置', '规则文件曾损坏。请检查哪些网站和应用走 VPN', '打开路由'], subs: ['这台电脑上的订阅不见了', '订阅文件无法读取。请用原来的链接重新添加订阅', '添加订阅'] },
    dbg: { wait: (min) => `${min} 分钟后可再次发送`, offline: '无法连接 VPN 所有者的服务器，请稍后再试', gone: 'VPN 所有者已不再等待这份诊断', full: 'VPN 所有者的诊断存储已满，请直接告知对方', fail: '发送失败，请稍后再试', look: '以下是将要发送的内容，请检查后再次点击发送' },
    synced: (t) => `更新于 ${t}`,
    chk: ['VPN', '直连', '已拦截', '规则：“全部”模式', '规则：“%s”已开启', '规则：不在您的选择中', '规则：“%s”直连', '规则：不在例外中'],
    lists: { region: (cc) => `${cc} 地址`, entries: (n) => `${n} 条`, updated: (t) => `更新于 ${t}`, failed: '更新失败', checking: '正在检查链接…' },
    wd: {
      ended: '订阅已到期', endedAt: '订阅已于{t}到期', endedS: '请让 VPN 所有者续期，链接保持不变', traffic: '订阅流量已用完', trafficS: '请等待重置，或让 VPN 所有者增加流量', page: '打开订阅页面', removed: '这台电脑已从订阅中移除', removedS: '请重新添加链接', add: '添加订阅', portal: '网络需要登录',
      portalS: '打开它的页面并登录', signIn: '打开登录页面', ks: 'VPN 关闭期间互联网已关闭', ksS: '这是“无 VPN 时阻断网络”的作用', connect: '连接 VPN', offline: '这台电脑没有互联网', offlineS: '请检查 Wi-Fi 或网线，然后重试', again: '再次检查', behind: '电脑时钟慢了{t}', ahead: '电脑时钟快了{t}',
      clockS: '服务器可能因此拒绝连接', time: '打开时间设置', other: '另一个 VPN 正在运行：{n}', otherAny: '另一个 VPN 正在运行', otherS: '两个 VPN 会互相干扰。请关闭它，然后再次检查', key: '服务器未接受密钥', keyS: '订阅可能已变更，请更新订阅', refresh: '更新订阅', server: '{n} 没有响应', serverS: '{n} 有响应，可以切换过去',
      to: '切换到 {n}', start: 'VPN 未能在这台电脑上启动', startS: '可能受到其他 VPN 或杀毒软件的影响', retry: '重试', noflow: '通过 VPN 无法打开任何内容', noflowS: '服务器有响应，但网站无法通过它加载', cert: '服务器证书不匹配', certS: '连接到它不安全', ipv6: '此网络没有 IPv6', ipv6S: '{n} 需要 IPv6',
      pick: '选择其他服务器', silent: '没有服务器响应', silentS: '互联网正常，但服务器没有回应。可能是此网络不放行，也可能是服务器本身没有运行。从这里无法区分', tip: '用手机共享网络，然后再次检查。如果在那里可以使用，问题就在原来的网络', nothing: '检查没有发现问题', nothingS: '服务器有响应，网络也放行。如果只有某个网站打不开，请在“路由”中查看它', routes: '打开“路由”',
      ok: '一切正常', okS: '服务器有响应，网络也放行', old: '检查于{t}完成', oldS: '请再次检查', checking: '正在检查是否有效…', cancel: '取消', helped: '有效', helpedS: '{n} 有响应，VPN 已连接', subOk: '订阅已恢复有效', done: '完成', also: '没有用：{n} 也没有响应', no: '没有用', nomore: '没有用。看不到其他原因',
      renewed: '续期了吗？来检查订阅', renewedB: '检查订阅', signed: '登录了吗？来检查网络', fixed: '时间改好了吗？来检查连接', check: '检查', fail: '无法检查', more: '还发现：{n}', recheck: '再次检查网络', notRun: '未检查', noNet: '无连接', cant: '无法检查', cantS: '服务器没有响应', waits: '等待登录',
      accepted: '{n} 已接受', pc: '电脑时钟', pcOk: '准确', pcBehind: '慢了{t}', pcAhead: '快了{t}', badCert: '不匹配', badCertS: '有响应，但证书不匹配', needV6: '需要 IPv6，而此网络没有',
      refused: '已拒绝', refusedS: '有响应，但不接受连接', silentOne: '无响应', silentOneS: '所有线路都没有得到响应', rows: { portal: ['网络登录', '等待登录', '不登录，此网络就不提供互联网'], ks: ['保护', '互联网已关闭', '“无 VPN 时阻断网络”：“始终”'], offline: ['互联网', '无', '没有任何地址响应'] },
    },
  },
  fa: {
    conns: byWay(['از VPN\u200f', 'مستقیم', 'از مسیر دور زدن'], (n, w) => `${n} اتصال ${w}`, (n, w) => `${n} اتصال ${w}`, '، '),
    locale: 'fa-IR-u-ca-gregory-nu-latn', server: 'سرور', bypass: 'دور زدن', ethernet: 'اترنت', quicOff: 'غیرفعال', stalls: ["دانلود قطع می‌شود", "باز می‌شود، اما دانلود قطع می‌شود", "اپراتور دانلود را پس از چند کیلوبایت اول قطع می‌کند. دور زدن کمکی نکرد، VPN را امتحان کنید"], wl: ["برای لیست‌های سفید","پاسخ می‌دهد","پاسخ نمی‌دهد"], trayMenu: ["بازکردن Mistgate", "خروج"], noCert: 'بدون بررسی', noCertFull: 'بدون بررسی گواهی', days: (n) => `${n} روز`, left: (d) => `${d} مانده`, until: (d) => `تا ${d}`,
    lifetime: 'مادام‌العمر', noEnd: 'بدون تاریخ پایان', noEndCap: 'بدون تاریخ پایان', expired: 'منقضی‌شده', expiredOn: (d) => d,
    expiredMeta: (d) => `انقضا در ${d}`, servers: (n) => `${n} سرور`, gb: 'گیگابایت',
    leftOf: (t) => `مانده از ${t}`, used: 'مصرف‌شده · بدون سقف', renew: 'برای استفاده تمدید کنید', link: 'لینک', file: 'فایل',
    stale: (t, why = 'به‌روزرسانی نشد') => `${why} · نسخهٔ ${t} استفاده می‌شود`, validUntil: 'معتبر تا', add: (s) => `افزودن ${s}`,
    dnsReplaced: "در این شبکه نشانی برخی سایت‌ها جایگزین می‌شود", dnsReplacedLine: (n, m) => `نشانی ${n} سایت از ${m} سایت آزمایشی جایگزین شده است`, foreignCut: "برخی سایت‌های خارجی در این شبکه قطع هستند",
    subErr: {"device_removed":"این دستگاه از اشتراک حذف شده است · لینک را دوباره اضافه کنید","device_blocked":"این دستگاه توسط صاحب VPN مسدود شده است","link_changed":"لینک عوض شده است · لینک جدید را وارد کنید","device_limit":"به سقف دستگاه‌ها رسیده‌اید · یک دستگاه را در صفحهٔ اشتراک حذف کنید","device_exists":"این دستگاه قبلاً ثبت شده است · آن را در صفحهٔ اشتراک حذف کنید","app_disabled":"برنامه برای این حساب خاموش شده است · با صاحب VPN تماس بگیرید","disabled":"اشتراک توسط صاحب VPN غیرفعال شده است","expired":"مهلت اشتراک تمام شده است","limited":"ترافیک تمام شده است","client_api_off":"صاحب VPN استفاده از برنامه را برای این اشتراک مجاز نکرده است · با صاحب VPN تماس بگیرید","user_inactive":"اشتراک فعال نیست · با صاحب VPN تماس بگیرید","too_many_requests":"درخواست‌ها بیش از حد است · چند دقیقه صبر کنید و دوباره امتحان کنید"},
    keep: {"offline":"اینترنت قطع است","fetch_failed":"سرور اشتراک پاسخ نداد","server_error":"سرور اشتراک خطا برگرداند","unsupported_format":"برای خواندن این اشتراک برنامه را به‌روز کنید"},
    addTitle: { offline: 'اینترنت قطع است', server_error: 'سرور اشتراک خطا برگرداند', service_down: 'سرویس Mistgate پاسخ نمی‌دهد' },
    addErr: {"offline":"به شبکه وصل شوید و دوباره امتحان کنید","server_error":"یک دقیقه دیگر دوباره تلاش کنید. اگر درست نشد، به صاحب VPN پیام دهید","service_down":"کمی صبر کنید و دوباره امتحان کنید","timeout":"پاسخ به‌موقع نرسید. یک دقیقه بعد دوباره امتحان کنید","insecure_link":"لینک بدون رمزگذاری (http) پذیرفته نمی‌شود. لینکی بخواهید که با https شروع شود","no_servers":"در این اشتراک سروری که برنامه بتواند استفاده کند نیست","unsupported_format":"برنامه این نوع اشتراک را نمی‌خواند. برنامه را به‌روز کنید یا از صاحب VPN لینک دیگری بخواهید","service_error":"برنامه نتوانست این را اضافه کند. دوباره امتحان کنید؛ اگر تکرار شد، Mistgate را دوباره راه‌اندازی کنید"},
    onlyKinds: (k) => `در اشتراک فقط پروتکل‌هایی است که برنامه پشتیبانی نمی‌کند: ${k}`,
    neighbours: ["برنامه‌های VPN دیگر","پیدا شد","ممکن است اتصال را مختل کنند: هنگام روشن بودن Mistgate آن‌ها را ببندید"],
    throttled: "سرعت از طریق VPN پس از چند ثانیهٔ اول افت می‌کند",
    pathMtu: { name: "MTU مسیر", ok: (n) => `${n} بایت — بسته‌ها کامل عبور می‌کنند`, warn: (n) => `${n} بایت — کمتر از نیاز تونل؛ ممکن است سایت‌ها گیر کنند`, unknown: "سرور به ping پاسخ نمی‌دهد — قابل اندازه‌گیری نیست" },
    bypassOff: { t: "دور زدن راه نیفتاد", offline: "اینترنت نیست", start: "شاید VPN دیگر یا آنتی‌ویروس مانع شده باشد", again: "تلاش دوباره" },
    silent: ["سرویس پاسخ نمی‌دهد", "‏Mistgate برای اتصال به سرویس پس‌زمینه‌اش نیاز دارد"],
    home: 'باز کردن خانه',
    diagFail: { no_subscription: ["هنوز چیزی برای بررسی نیست", "ابتدا یک اشتراک اضافه کنید: بررسی، سرورهای آن را می‌آزماید"], offline: ["اینترنت در دسترس نیست", "به یک شبکه وصل شوید و بررسی را دوباره اجرا کنید"] },
    fromOwner: 'از صاحب VPN',
    newsMore: ['نمایش کامل', 'جمع کردن'],
    otherVpn: { title: 'یک VPN دیگر فعال است', hard: (n) => `${n} تمام ترافیک را می‌گیرد — آن را خاموش کنید، وگرنه ممکن است Mistgate کار نکند`, soft: (n) => `${n} روشن است — اگر سایت‌ها باز نمی‌شوند، آن را خاموش کنید`, unknown: 'VPN دیگر' },
    off: 'خاموش',
    modes: ['فقط انتخابی‌ها', 'همه‌چیز', 'هوشمند'],
    allVpn: 'همه ترافیک از VPN',
    notify: { hotkey: { on: '‏VPN روشن شد', off: '‏VPN خاموش شد', closed: '‏VPN خاموش شد، اینترنت مسدود است' }, pause: { title: 'مکث تمام شد، اما VPN وصل نشد', open: 'اینترنت اکنون بدون VPN است. برای دیدن دلیل، Mistgate را باز کنید', closed: 'اینترنت مسدود است. برای دیدن دلیل، Mistgate را باز کنید', maybe: 'برای دیدن دلیل، Mistgate را باز کنید' }, lost: ['اتصال قطع شد', '30 ثانیه پاسخی نیامد. Mistgate دوباره تلاش می‌کند.'], backup: ['به مسیر پشتیبان جابه‌جا شد', (way, note) => `Mistgate شما را به ${way} منتقل کرد. ${note}.`], moved: ['به مسیر دیگری جابه‌جا شد', (way) => `Mistgate شما را به ${way} منتقل کرد.`], ends: [(_days, n) => `اشتراک ${n} روز دیگر تمام می‌شود`, (name, date) => `«${name}» ${date} تمام می‌شود. برای ادامه کار VPN آن را تمدید کنید.`], removed: ['این رایانه حذف شده', (name) => `این رایانه دیگر در «${name}» نیست و VPN وصل نمی‌شود.`], portal: ['شبکه ورود می‌خواهد', 'برای رفتن به صفحهٔ ورود، Mistgate را باز کنید'] },
    renewed: ["اشتراک دوباره فعال است، VPN روشن است", "VPN دوباره روشن است", "اشتراک دوباره فعال است و Mistgate خودش وصل شد."],
    mv: {
      pathNote: (name, why) => `مسیر ${name} عوض شد.${why && ` ${why}.`}`,
      to: 'به {n} جابه‌جا شد', back: 'به {n} برگشت', proto: 'پروتکل به {n} تغییر کرد', path: 'مسیر {n} عوض شد', pick: 'شما {n} را انتخاب کردید',
      why: {
        no_server_answers: ['{n} پاسخ نداد', '{n} پاسخ نداد'], verify_failed: ['{n} ترافیک عبور نمی‌داد', '{n} ترافیک عبور نمی‌داد'], server_not_found: ['نشانی {n} پیدا نشد', 'نشانی سرور برای {n} پیدا نشد'],
        tunnel_failed: ['اتصال به {n} برقرار نشد', 'اتصال با {n} برقرار نشد'], session_lost: ['ارتباط با {n} قطع شد', 'ارتباط {n} قطع شد'], degraded: ['{n} بد کار می‌کرد', '{n} بد کار می‌کرد'], other: ['{n} کار نکرد', '{n} کار نکرد'],
      },
      upgrade: 'این مسیر سریع‌تر است', return: 'دوباره در این شبکه در دسترس است', today: 'امروز', yesterday: 'دیروز',
      many: (n, a, b, server) => `${a === b ? `ساعت ${a}` : `از ${a} تا ${b}`} ${server ? 'سرور' : 'مسیر'} ${n} بار عوض شد`,
      since: (d) => `سرور از ${d} عوض نشده است`, sinceTime: 'سرور از ساعت {t} عوض نشده است', week: 'سرور در 7 روز گذشته عوض نشده است',
      home: { to: '{w} به {n} جابه‌جا شد: {y}', proto: '{w} پروتکل عوض شد: {y}', path: '{w} مسیر عوض شد: {y}' }, when: ['ساعت {t}', 'دیروز ساعت {t}', '{d} ساعت {t}'],
    },
    found: (n) => `${n} مشکل`,
    crash: { today: 'امروز {t}', line: (n, w) => `${n} بار در 7 روز، ${n === 1 ? '' : 'آخرین بار '}${w}` },
    tgAdd: (p) => `افزودن پروکسی ${p && p + ' '}به Telegram`,
    ask: { title: 'صاحب VPN درخواست عیب‌یابی کرده است', why: 'به رفع مشکل اتصال شما کمک می‌کند', view: 'مشاهده', later: 'الان نه', you: 'شما', go: 'فقط برای صاحب VPN ارسال می‌شود', no: 'هرگز شامل نمی‌شود', parts: [['سیستم', 'نسخه‌های برنامه، سرویس و ویندوز، تنظیمات، خرابی‌های سرویس'], ['بررسی‌ها', 'آخرین نتایج عیب‌یابی'], ['گزارش سرویس', '۲۴ ساعت اخیر، اطلاعات محرمانه حذف شده']], never: ['نام رایانه', 'سایت‌هایی که باز می‌کنید', 'کلیدها', 'IP شما'], inside: 'نمایش محتوا', size: (n) => `حدود ${n} KB`, ph: 'چه اتفاقی افتاد؟ اختیاری', send: 'ارسال', sending: 'در حال ارسال…', okT: 'برای صاحب VPN ارسال شد', nil: 'نیازی به کاری نیست', code: 'اگر صاحب VPN کد خواست، این را بگویید', copy: 'کپی', done: 'تمام', noT: 'ارسال نشد', soon: 'بعداً دوباره تلاش کنید', unrun: 'بررسی تازه‌ای وجود ندارد. «سیستم» یا «گزارش سرویس» را علامت بزنید', again: 'تلاش دوباره', close: 'بستن' },
    lost: { settings: ['بخشی از تنظیمات بازنشانی شد', 'فایل تنظیمات خراب شده بود. «کلید قطع اضطراری» و «اتصال هنگام شروع» را بررسی کنید', 'باز کردن تنظیمات'], part: ['بخشی از قوانین مسیر از بین رفت', 'فایل قوانین خراب شده بود. بررسی کنید کدام سایت‌ها و برنامه‌ها از VPN می‌گذرند', 'باز کردن مسیرها'], all: ['قوانین مسیر بازنشانی شد', 'فایل قوانین خراب شده بود. بررسی کنید کدام سایت‌ها و برنامه‌ها از VPN می‌گذرند', 'باز کردن مسیرها'], subs: ['اشتراک‌ها دیگر در این رایانه نیستند', 'فایل آن‌ها خوانده نشد. اشتراک را با همان لینک دوباره اضافه کنید', 'افزودن اشتراک'] },
    dbg: { wait: (min) => `${min} دقیقهٔ دیگر می‌توانید دوباره بفرستید`, offline: 'اتصال به سرور صاحب VPN برقرار نشد. بعداً دوباره تلاش کنید', gone: 'صاحب VPN دیگر منتظر این عیب‌یابی نیست', full: 'فضای عیب‌یابی صاحب VPN پر شده است. مستقیم به او بگویید', fail: 'ارسال نشد. بعداً دوباره تلاش کنید', look: 'این چیزی است که فرستاده می‌شود. بررسی کنید و دوباره ارسال را بزنید' },
    synced: (t) => `به‌روزرسانی ${t}`,
    chk: ['VPN', 'مستقیم', 'مسدود', 'قاعده: حالت «همه‌چیز»', 'قاعده: «%s» روشن است', 'قاعده: در انتخاب شما نیست', 'قاعده: «%s» مستقیم می‌رود', 'قاعده: استثنا نیست'],
    lists: { region: (cc) => `نشانی‌های ${cc}`, entries: (n) => `${n} مورد`, updated: (t) => `به‌روزرسانی ${t}`, failed: 'به‌روزرسانی نشد', checking: 'در حال بررسی لینک…' },
    wd: {
      ended: 'اشتراک تمام شده است', endedAt: 'اشتراک {t} تمام شد', endedS: 'از صاحب VPN بخواهید آن را تمدید کند، لینک همان می‌ماند', traffic: 'ترافیک اشتراک تمام شده است', trafficS: 'تا بازنشانی صبر کنید یا از صاحب VPN بخواهید اضافه کند',
      page: 'باز کردن صفحهٔ اشتراک', removed: 'این رایانه از اشتراک حذف شده است', removedS: 'لینک را دوباره اضافه کنید', add: 'افزودن اشتراک', portal: 'شبکه ورود می‌خواهد', portalS: 'صفحهٔ آن را باز کنید و وارد شوید',
      signIn: 'باز کردن صفحهٔ ورود', ks: 'تا وقتی VPN خاموش است، اینترنت بسته است', ksS: '«قطع اینترنت بدون VPN» همین‌طور کار می‌کند', connect: 'اتصال VPN', offline: 'این رایانه اینترنت ندارد',
      offlineS: 'Wi-Fi یا کابل را بررسی کنید و دوباره تلاش کنید', again: 'بررسی دوباره', behind: 'ساعت رایانه {t} عقب است', ahead: 'ساعت رایانه {t} جلو است', clockS: 'ممکن است سرورها به همین دلیل اتصال را نپذیرند',
      time: 'باز کردن تنظیمات زمان', other: 'یک VPN دیگر روشن است: {n}', otherAny: 'یک VPN دیگر روشن است', otherS: 'دو VPN با هم مزاحم یکدیگرند. آن را ببندید و دوباره بررسی کنید', key: 'سرور کلید را نپذیرفت',
      keyS: 'شاید اشتراک تغییر کرده باشد. آن را به‌روزرسانی کنید', refresh: 'به‌روزرسانی اشتراک', server: '{n} پاسخ نمی‌دهد', serverS: '{n} پاسخ می‌دهد، می‌توانید به آن بروید', to: 'رفتن به {n}', start: '‏VPN روی این رایانه اجرا نشد',
      startS: 'شاید VPN دیگر یا آنتی‌ویروس مانع شده باشد', retry: 'تلاش دوباره', noflow: 'از طریق VPN چیزی باز نمی‌شود', noflowS: 'سرور پاسخ می‌دهد، اما سایت‌ها از طریق آن باز نمی‌شوند', cert: 'گواهی سرور مطابقت نداشت',
      certS: 'اتصال به آن امن نیست', ipv6: 'این شبکه IPv6 ندارد', ipv6S: '{n} به آن نیاز دارد', pick: 'انتخاب سرور دیگر', silent: 'هیچ سروری پاسخ نمی‌دهد',
      silentS: 'اینترنت وصل است، اما سرورها ساکت‌اند. شاید این شبکه جلوی آن‌ها را می‌گیرد یا خودشان کار نمی‌کنند. از اینجا نمی‌توان تشخیص داد',
      tip: 'از تلفن خود اینترنت به اشتراک بگذارید و دوباره بررسی کنید. اگر آنجا کار کرد، مشکل از شبکهٔ اول است', nothing: 'بررسی چیزی پیدا نکرد',
      nothingS: 'سرورها پاسخ می‌دهند و شبکه آن‌ها را عبور می‌دهد. اگر فقط یک سایت باز نمی‌شود، آن را در «مسیرها» ببینید', routes: 'باز کردن «مسیرها»', ok: 'همه‌چیز کار می‌کند', okS: 'سرورها پاسخ می‌دهند و شبکه آن‌ها را عبور می‌دهد',
      old: 'بررسی {t} انجام شد', oldS: 'دوباره بررسی کنید', checking: 'در حال بررسی اینکه کمک کرد یا نه…', cancel: 'لغو', helped: 'کمک کرد', helpedS: '{n} پاسخ می‌دهد، VPN وصل است', subOk: 'اشتراک دوباره فعال است', done: 'تمام',
      also: 'کمک نکرد: {n} هم پاسخ نمی‌دهد', no: 'کمک نکرد', nomore: 'کمک نکرد. دلیل دیگری دیده نمی‌شود', renewed: 'تمدید کردید؟ اشتراک را بررسی کنیم', renewedB: 'بررسی اشتراک', signed: 'وارد شدید؟ شبکه را بررسی کنیم',
      fixed: 'زمان را درست کردید؟ اتصال را بررسی کنیم', check: 'بررسی', fail: 'بررسی نشد', more: 'موارد دیگر: {n}', recheck: 'بررسی دوبارهٔ شبکه', notRun: 'بررسی نشده', noNet: 'اتصال ندارد', cant: 'قابل بررسی نیست',
      cantS: 'سرورها پاسخ نمی‌دهند', waits: 'در انتظار ورود', accepted: '{n} پذیرفتند', pc: 'ساعت رایانه', pcOk: 'درست است', pcBehind: '{t} عقب است', pcAhead: '{t} جلو است', badCert: 'مطابقت نداشت', badCertS: 'پاسخ می‌دهد، اما گواهی آن مطابقت نداشت',
      needV6: 'به IPv6 نیاز دارد، ولی این شبکه آن را ندارد',
      refused: 'نپذیرفت', refusedS: 'پاسخ می‌دهد، اما اتصال را نمی‌پذیرد', silentOne: 'بدون پاسخ', silentOneS: 'از هیچ راهی پاسخی نیامد', rows: { portal: ['ورود به شبکه', 'در انتظار ورود', 'این شبکه بدون ورود اینترنت نمی‌دهد'], ks: ['محافظت', 'اینترنت بسته است', '«قطع اینترنت بدون VPN»: «همیشه»'], offline: ['اینترنت', 'ندارد', 'هیچ نشانی‌ای پاسخ نمی‌دهد'] },
    },
  },
};

// what a person calls the VPNs the service can name (not translated); tap, wintun and other have no name of their own
const VPN_NAMES: Record<string, string> = { amnezia: 'AmneziaVPN', wireguard: 'WireGuard', mihomo: 'Clash/mihomo', happ: 'Happ', openvpn: 'OpenVPN', outline: 'Outline', v2ray: 'v2ray', singbox: 'sing-box', hiddify: 'Hiddify' };

// built once per language: the formatters are costly and a screen asks for the words many times a render (the
// language only changes with a reload of the page)
let built: { lang: string; value: ReturnType<typeof build> } | null = null;
export function words() {
  const lang = document.documentElement.lang;
  if (built?.lang !== lang) built = { lang, value: build() };
  return built.value;
}
// a length of time in the one unit a person would say it in: 36 hours, then days
function span(sec: number): [n: number, unit: 'minute' | 'hour' | 'day'] {
  const minutes = Math.max(1, Math.round(sec / 60)), hours = Math.round(sec / 3600);
  return minutes < 60 ? [minutes, 'minute'] : hours < 48 && hours !== 24 ? [hours, 'hour'] : [Math.round(hours / 24), 'day'];
}
function build() {
  const w = WORDS[document.documentElement.lang] ?? WORDS.en;
  const number = new Intl.NumberFormat(w.locale, { maximumFractionDigits: 1 });
  const day = new Intl.DateTimeFormat(w.locale, { day: 'numeric', month: w === WORDS.en ? 'short' : 'long' });
  const clock = new Intl.DateTimeFormat(w.locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  const back = new Intl.RelativeTimeFormat(w.locale, { numeric: 'always' });
  const glue = (text: string) => text.replace(/^(\d+) /, '$1\u00a0'); // the number stays with its word
  return {
    ...w,
    // looked up by the service's code, which is any string
    keep: w.keep as Record<string, string>,
    addErr: w.addErr as Record<string, string>,
    // the banner's two texts for what the service found ({engine, state}); a line begins with a capital where the language has them
    // cover: what is done with the VPN's own name
    otherVpn: (found: { engine: string; state: string }, cover = (name: string) => name) => {
      const o = w.otherVpn, known = VPN_NAMES[found.engine], name = known ? cover(known) : o.unknown;
      const text = (found.state === 'default_route' ? o.hard : o.soft)(name);
      return { title: o.title, text: text.charAt(0).toLocaleUpperCase(w.locale) + text.slice(1) };
    },
    date: (unix: number) => day.format(unix * 1000),
    time: (unix: number) => clock.format(unix * 1000),
    // "at 14:20", "yesterday at 14:20", "on Dec 24 at 14:20"; today: how a line says the first of them where it needs the word
    when: (unix: number, today = w.mv.when[0]) => [today, w.mv.when[1], w.mv.when[2]][dayOf(unix, Date.now() / 1000)].replace('{t}', clock.format(unix * 1000)).replace('{d}', day.format(unix * 1000).replace(/ /g, '\u00a0')),
    size: (bytes: number) => `${number.format(bytes / 2 ** 30)} ${w.gb}`,
    // "3 days ago", "2 hours ago", "5 minutes ago"; a length: "2 days", "3 hours"
    ago: (sec: number) => { const [n, unit] = span(sec); return glue(back.format(-n, unit)); },
    long: (sec: number) => { const [n, unit] = span(sec); return glue(new Intl.NumberFormat(w.locale, { style: 'unit', unit, unitDisplay: 'long' }).format(n)); },
  };
}
