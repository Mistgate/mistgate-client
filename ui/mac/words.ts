// What the window says and shows on a Mac in place of the Windows text: by the file under src/, each line is
// [the text there, the Mac's text, how many times it is there (1 when not said)]. They are made in this order.
// "This PC" is "this Mac". Where a language says "this computer" it is true on a Mac too, and stays; English has "PC" everywhere.
// tools/check-mac-words.mjs looks for what is left.
export type Swap = [find: string, put: string, times?: number];

// A subscription without servers has a state of its own on a Mac, "nomac": its words, and a list of what a Mac works with
// (without.ts). A device that was removed or blocked has no servers either, but for another reason: its words are the old ones.
const NO_SERVERS: Swap[] = [
  ["(NODES.length === 0 ? 'nosrv' : '')", "(NODES.length === 0 ? (((u) => u?.removed || ['device_removed', 'device_blocked'].includes(u?.error))(this.sub?.()) ? 'nosrv' : 'nomac') : '')"],
  ["isNoSrv: ['nosrv', ", "isNoSrv: ['nosrv', 'nomac', "],
  ["blkCls: stg ? 's-blk' : ''", "blkCls: stg ? (blk === 'nomac' ? 's-blk m-nos' : 's-blk') : ''"],
  ['noSrvList: NODES.length === 0', "noSrvMac: blk === 'nomac', noSrvElse: blk !== 'nomac', noSrvList: NODES.length === 0"],
];

export const SWAPS: Record<string, Swap[]> = {
  // the screens of the bypass are not in the Mac's build at all
  'screens/index.ts': [
    ["glob('./*/*.html'", "glob(['./*/*.html', '!./*/*Bypass.html']"],
    ["glob('./*/*.logic.js'", "glob(['./*/*.logic.js', '!./*/*Bypass.logic.js']"],
  ],

  'live-i18n.ts': [
    // en
    ['trayMenu: ["Open Mistgate", "Quit"]', 'trayMenu: ["Open Mistgate", "Quit Mistgate"]'],
    ['This PC', 'This Mac', 3],
    ['this PC\'', 'this Mac\'', 2],
    ['\'The PC clock is', '\'The Mac’s clock is', 2],
    ['\'PC clock\'', '\'Mac clock\''],
    ['service and Windows versions', 'service and macOS versions'],
    ['Check the kill switch and auto-connect', 'Check auto-connect'],
    ['Check which sites and apps use the VPN', 'Check which sites use the VPN', 2],
    // ru
    ['"Выход"]', '"Завершить Mistgate"]'],
    ['Этот ПК удалён', 'Этот Mac удалён'],
    ['службы и Windows, настройки', 'службы и macOS, настройки'],
    ['Проверьте Kill switch и автоподключение', 'Проверьте автоподключение'],
    ['Проверьте, какие сайты и программы идут через VPN', 'Проверьте, какие сайты идут через VPN', 2],
    // tr
    ['"Çıkış"]', '"Mistgate’ten çık"]'],
    ['Bu bilgisayar kaldırıldı', 'Bu Mac kaldırıldı'],
    ['hizmet ve Windows sürümleri', 'hizmet ve macOS sürümleri'],
    ['Kill switch ve “Başlangıçta bağlan” ayarlarını denetleyin', '“Başlangıçta bağlan” ayarını denetleyin'],
    ['Hangi sitelerin ve uygulamaların VPN’den', 'Hangi sitelerin VPN’den', 2],
    // zh
    ['"退出"]', '"退出 Mistgate"]'],
    ['这台电脑已被移除', '这台 Mac 已被移除'],
    ['这台电脑已不在', '这台 Mac 已不在'],
    ['服务和 Windows 版本', '服务和 macOS 版本'],
    ['请检查 Kill Switch 和“启动时连接”', '请检查“启动时连接”'],
    ['请检查哪些网站和应用走 VPN', '请检查哪些网站走 VPN', 2],
    // fa
    ['"خروج"]', '"خروج از Mistgate"]'],
    ['این رایانه حذف شده\'', 'این Mac حذف شده\''],
    ['این رایانه دیگر در «', 'این Mac دیگر در «'],
    ['سرویس و ویندوز، تنظیمات', 'سرویس و macOS، تنظیمات'],
    ['«کلید قطع اضطراری» و «اتصال هنگام شروع» را بررسی کنید', '«اتصال هنگام شروع» را بررسی کنید'],
    ['کدام سایت‌ها و برنامه‌ها از VPN', 'کدام سایت‌ها از VPN', 2],
  ],

  'screens/en/Main.html': [
    ['This PC', 'This Mac', 2],
    ['Add this PC again', 'Add this Mac again'],
    ['<kbd>Ctrl K</kbd>', '<kbd>⌘K</kbd>'],
  ],
  'screens/en/Main.logic.js': [
    ["nosrv: ['No servers yet', 'Your subscription has no servers right now'", "nomac: ['No servers for Mac in this subscription', 'Mistgate on Mac works with Hysteria2, AmneziaWG, VLESS and TrustTunnel. Ask the VPN owner whether the subscription has them', ''], nosrv: ['No servers yet', 'Your subscription has no servers right now'"], ...NO_SERVERS,
    ['This PC', 'This Mac', 2],
    ['this PC', 'this Mac', 7],
    ['Your PC’s clock', 'Your Mac’s clock', 2],
    ['Reinstall Mistgate, your subscription and settings will be kept', 'Try again. If it doesn’t help, restart your Mac'],
    ['Confirm in the Windows prompt', 'Confirm in the macOS prompt'],
    ['Windows will ask for administrator rights', 'macOS will ask for administrator rights'],
  ],
  'screens/en/Settings.html': [
    ['Other PCs at home', 'Other computers at home'],
    ['This PC', 'This Mac', 5],
    ['this PC', 'this Mac', 7],
    ['The × button hides Mistgate to the tray. VPN stays on', 'When you close the window, Mistgate stays in the menu bar. VPN stays on'],
    ['Ctrl + Shift + H', '⌘⇧H'],
  ],
  'screens/en/Settings.logic.js': [
    ['\'Mode and kill switch\'', '\'Mode\''],
    ['This PC', 'This Mac', 4],
    ['this PC', 'this Mac', 7],
  ],
  'screens/en/Routes.html': [
    ['This PC', 'This Mac'],
  ],
  'screens/en/Diag.html': [
    ['this PC', 'this Mac'],
    ['blocking, speed limits and replaced addresses. About 2½ minutes — you stay connected', 'blocking and speed limits. About 2½ minutes, you stay connected'],
  ],
  'screens/en/Diag.logic.js': [
    ['this PC', 'this Mac'],
    ['App, service and Windows versions, settings', 'App, service and macOS versions, settings, service crashes'],
  ],
  'screens/en/Tray.html': [
    ['This PC', 'This Mac'],
  ],
  'screens/en/Tray.logic.js': [
    ['this PC', 'this Mac', 3],
    ['Check your PC’s clock', 'Check your Mac’s clock'],
  ],

  'screens/ru/Main.html': [
    ['Этот ПК', 'Этот Mac', 2],
    ['Добавить этот ПК снова', 'Добавить этот Mac снова'],
    ['<kbd>Ctrl K</kbd>', '<kbd>⌘K</kbd>'],
  ],
  'screens/ru/Main.logic.js': [
    ["nosrv: ['Серверов пока нет', 'Сейчас в вашей подписке нет серверов'", "nomac: ['В подписке нет серверов для Mac', 'Mistgate на Mac работает с Hysteria2, AmneziaWG, VLESS и TrustTunnel. Спросите владельца VPN, есть ли они в подписке', ''], nosrv: ['Серверов пока нет', 'Сейчас в вашей подписке нет серверов'"], ...NO_SERVERS,
    ['Этот ПК', 'Этот Mac', 2],
    ['Подключить этот ПК', 'Подключить этот Mac'],
    ['на этом ПК', 'на этом Mac', 2],
    ['с этого ПК', 'с этого Mac'],
    ['Переустановите Mistgate, подписка и настройки сохранятся', 'Попробуйте ещё раз. Если не поможет, перезагрузите Mac'],
    ['Подтвердите в окне Windows', 'Подтвердите в окне macOS'],
    ['Windows запросит права администратора', 'macOS запросит права администратора'],
  ],
  'screens/ru/Settings.html': [
    ['Кнопка × сворачивает Mistgate в трей. VPN остаётся включён', 'Когда вы закрываете окно, Mistgate остаётся в строке меню. VPN остаётся включён'],
    ['Ctrl + Shift + H', '⌘⇧H'],
  ],
  'screens/ru/Settings.logic.js': [
    ['\'Режим и kill switch\'', '\'Режим\''],
    ['Этот ПК', 'Этот Mac', 3],
    ['Этого ПК нет в списке', 'Этого Mac нет в списке'],
    ['с этого ПК ничего', 'с этого Mac ничего'],
    ['С этого ПК ничего', 'С этого Mac ничего'],
    ['Выйти на этом ПК', 'Выйти на этом Mac'],
    ['приложениям на этом ПК', 'приложениям на этом Mac'],
    ['на этом ПК ничего', 'на этом Mac ничего'],
    ['только этот ПК', 'только этот Mac'],
  ],
  'screens/ru/Diag.html': [
    ['ищет блокировки, ограничение скорости и подмену адресов. Около 2½ минут — соединение', 'ищет блокировки и ограничение скорости. Около 2½ минут, соединение'],
  ],
  'screens/ru/Diag.logic.js': [
    ['между этим ПК и роутером', 'между этим Mac и роутером'],
    ['Версии приложения, службы и Windows, настройки', 'Версии приложения, службы и macOS, настройки, сбои службы'],
  ],
  'screens/ru/Tray.html': [
    ['Этот ПК', 'Этот Mac'],
  ],
  'screens/ru/Tray.logic.js': [
    ['С этого ПК', 'С этого Mac'],
  ],

  'screens/zh/Main.html': [
    ['<small>这台电脑</small>', '<small>这台 Mac</small>'],
    ['重新添加这台电脑', '重新添加这台 Mac'],
    ['这台电脑将成为', '这台 Mac 将成为'],
    ['<kbd>Ctrl K</kbd>', '<kbd>⌘K</kbd>'],
  ],
  'screens/zh/Main.logic.js': [
    ["nosrv: ['暂无服务器', '您的订阅目前没有服务器'", "nomac: ['此订阅中没有适用于 Mac 的服务器', 'Mac 版 Mistgate 支持 Hysteria2、AmneziaWG、VLESS 和 TrustTunnel。请向 VPN 所有者确认订阅中是否包含它们', ''], nosrv: ['暂无服务器', '您的订阅目前没有服务器'"], ...NO_SERVERS,
    ['在此电脑上退出', '在这台 Mac 上退出'],
    ['因此这台电脑没有', '因此这台 Mac 没有'],
    ['这台电脑已被移除', '这台 Mac 已被移除'],
    ['这台电脑上的文件', '这台 Mac 上的文件'],
    ['连接这台电脑', '连接这台 Mac'],
    ['这台电脑将退出订阅', '这台 Mac 将退出订阅'],
    ['请重新安装 Mistgate，订阅和设置会保留', '请再试一次。如果仍然不行，请重启 Mac'],
    ['请在 Windows 窗口中确认', '请在 macOS 窗口中确认'],
    ['Windows 将请求管理员权限', 'macOS 将请求管理员权限'],
  ],
  'screens/zh/Settings.html': [
    ['× 按钮会将 Mistgate 隐藏到托盘，VPN 保持开启', '关闭窗口时，Mistgate 会留在菜单栏中，VPN 保持开启'],
    ['Ctrl + Shift + H', '⌘⇧H'],
  ],
  'screens/zh/Settings.logic.js': [
    ['\'模式和 Kill Switch\'', '\'模式\''],
    ['恢复之前这台电脑不会', '恢复之前这台 Mac 不会'],
    ['这台电脑不在列表中', '这台 Mac 不在列表中'],
    ['此电脑已被移除', '这台 Mac 已被移除'],
    ['这台电脑已从订阅中移除', '这台 Mac 已从订阅中移除'],
    ['这台电脑已被移除', '这台 Mac 已被移除'],
    ['这台电脑已不在', '这台 Mac 已不在'],
    ['在此电脑上退出', '在这台 Mac 上退出'],
    ['这台电脑尚未发送', '这台 Mac 尚未发送'],
    ['仅这台电脑上的应用', '仅这台 Mac 上的应用'],
    ['这台电脑没有监听', '这台 Mac 没有监听'],
    ['仅这台电脑\'', '仅这台 Mac\''],
  ],
  'screens/zh/Diag.html': [
    ['并查找封锁、限速和地址篡改', '并查找封锁和限速'],
  ],
  'screens/zh/Diag.logic.js': [
    ['丢包发生在这台电脑与', '丢包发生在这台 Mac 与'],
    ['应用、服务和 Windows 版本，设置', '应用、服务和 macOS 版本，设置，服务崩溃'],
  ],
  'screens/zh/Tray.html': [
    ['这台电脑已被移除', '这台 Mac 已被移除'],
    ['这台电脑已不在', '这台 Mac 已不在'],
  ],
  'screens/zh/Tray.logic.js': [
    ['这台电脑没有任何数据外发', '这台 Mac 没有任何数据外发'],
  ],

  'screens/tr/Main.html': [
    ['<small>Bu bilgisayar</small>', '<small>Bu Mac</small>'],
    ['Bu bilgisayarı yeniden ekle', 'Bu Mac’i yeniden ekle'],
    ['Bu bilgisayar 5 cihazdan', 'Bu Mac 5 cihazdan'],
    ['<kbd>Ctrl K</kbd>', '<kbd>⌘K</kbd>'],
  ],
  'screens/tr/Main.logic.js': [
    ["nosrv: ['Henüz sunucu yok', 'Aboneliğinizde şu anda sunucu yok'", "nomac: ['Bu abonelikte Mac için sunucu yok', 'Mac’te Mistgate; Hysteria2, AmneziaWG, VLESS ve TrustTunnel ile çalışır. Abonelikte bunların olup olmadığını VPN sahibine sorun', ''], nosrv: ['Henüz sunucu yok', 'Aboneliğinizde şu anda sunucu yok'"], ...NO_SERVERS,
    ['Bu bilgisayarda çıkış yap', 'Bu Mac’te çıkış yap'],
    ['bu bilgisayardan hiçbir şey', 'bu Mac’ten hiçbir şey'],
    ['Bu bilgisayar kaldırıldı', 'Bu Mac kaldırıldı'],
    ['Bu bilgisayardaki dosya', 'Bu Mac’teki dosya'],
    ['Bu bilgisayarı bağla', 'Bu Mac’i bağla'],
    ['Bu bilgisayar abonelikten çıkar', 'Bu Mac abonelikten çıkar'],
    ['Mistgate’i yeniden yükleyin, aboneliğiniz ve ayarlarınız korunur', 'Yeniden deneyin. İşe yaramazsa Mac’i yeniden başlatın'],
    ['Windows penceresinde onaylayın', 'macOS penceresinde onaylayın'],
    ['Windows yönetici izni isteyecek', 'macOS yönetici izni isteyecek'],
  ],
  'screens/tr/Settings.html': [
    ['× düğmesi Mistgate’i tepsiye gizler. VPN açık kalır', 'Pencereyi kapattığınızda Mistgate menü çubuğunda kalır. VPN açık kalır'],
    ['Ctrl + Shift + H', '⌘⇧H'],
  ],
  'screens/tr/Settings.logic.js': [
    ['\'Mod ve kill switch\'', '\'Mod\''],
    ['bu bilgisayardan hiçbir şey', 'bu Mac’ten hiçbir şey'],
    ['Bu bilgisayar listede yok', 'Bu Mac listede yok'],
    ['Bu bilgisayar kaldırıldı', 'Bu Mac kaldırıldı', 2],
    ['Bu bilgisayar abonelikten kaldırıldı', 'Bu Mac abonelikten kaldırıldı'],
    ['Bu bilgisayarda çıkış yap', 'Bu Mac’te çıkış yap'],
    ['Bu bilgisayardan hiçbir şey', 'Bu Mac’ten hiçbir şey'],
    ['yalnızca bu bilgisayardaki uygulamalar', 'yalnızca bu Mac’teki uygulamalar'],
    ['bu bilgisayarda hiçbir şey', 'bu Mac’te hiçbir şey'],
    ['yalnızca bu bilgisayar\'', 'yalnızca bu Mac\''],
  ],
  'screens/tr/Diag.html': [
    ['engelleme, hız sınırı ve değiştirilmiş adres arar. Yaklaşık 2½ dakika — bağlantınız sürer', 'engelleme ve hız sınırı arar. Yaklaşık 2½ dakika, bağlantınız sürer'],
  ],
  'screens/tr/Diag.logic.js': [
    ['bu bilgisayar ile yönlendirici', 'bu Mac ile yönlendirici'],
    ['Uygulama, hizmet ve Windows sürümleri, ayarlar', 'Uygulama, hizmet ve macOS sürümleri, ayarlar, hizmet çökmeleri'],
  ],
  'screens/tr/Tray.html': [
    ['Bu bilgisayar kaldırıldı', 'Bu Mac kaldırıldı'],
  ],
  'screens/tr/Tray.logic.js': [
    ['Bu bilgisayardan hiçbir şey', 'Bu Mac’ten hiçbir şey'],
  ],

  'screens/fa/Main.html': [
    ['<small>این رایانه</small>', '<small>این Mac</small>'],
    ['افزودن دوباره این رایانه', 'افزودن دوباره این Mac'],
    ['این رایانه دستگاه 3', 'این Mac دستگاه 3'],
    // the sign stands before the letter in Farsi too
    ['<kbd>Ctrl K</kbd>', '<kbd dir="ltr">⌘K</kbd>'],
  ],
  'screens/fa/Main.logic.js': [
    ["nosrv: ['هنوز سروری نیست', 'اشتراک شما اکنون سروری ندارد'", "nomac: ['در این اشتراک سروری برای Mac نیست', 'برنامه Mistgate در Mac با Hysteria2، AmneziaWG، VLESS و TrustTunnel کار می‌کند. از صاحب VPN بپرسید آیا در اشتراک هستند', ''], nosrv: ['هنوز سروری نیست', 'اشتراک شما اکنون سروری ندارد'"], ...NO_SERVERS,
    ['خروج از این رایانه', 'خروج از این Mac'],
    ['چیزی از این رایانه خارج', 'چیزی از این Mac خارج'],
    ['این رایانه حذف شده', 'این Mac حذف شده'],
    ['فایل روی این رایانه', 'فایل روی این Mac'],
    ['اتصال این رایانه', 'اتصال این Mac'],
    ['این رایانه از اشتراک خارج می‌شود', 'این Mac از اشتراک خارج می‌شود'],
    ['‏Mistgate را دوباره نصب کنید، اشتراک و تنظیمات حفظ می‌شوند', 'دوباره امتحان کنید. اگر کمک نکرد، Mac را دوباره راه‌اندازی کنید'],
    ['در پنجره ویندوز تأیید کنید', 'در پنجره macOS تأیید کنید'],
    ['\'ویندوز مجوز مدیر می‌خواهد', '\'‏macOS مجوز مدیر می‌خواهد'],
  ],
  'screens/fa/Settings.html': [
    ['دکمه × برنامه را به سینی سیستم می‌برد. VPN روشن می‌ماند', 'وقتی پنجره را می‌بندید، Mistgate در نوار منو می‌ماند. VPN روشن می‌ماند'],
    ['Ctrl + Shift + H', '⌘⇧H'],
  ],
  'screens/fa/Settings.logic.js': [
    ['\'حالت و کلید قطع اضطراری\'', '\'حالت\''],
    ['چیزی از این رایانه خارج', 'چیزی از این Mac خارج'],
    ['این رایانه در فهرست نیست', 'این Mac در فهرست نیست'],
    ['این رایانه حذف شده', 'این Mac حذف شده', 2],
    ['این رایانه از اشتراک حذف شده', 'این Mac از اشتراک حذف شده'],
    ['این رایانه دیگر در', 'این Mac دیگر در'],
    ['خروج از این رایانه', 'خروج از این Mac'],
    ['چیزی از این رایانه ارسال', 'چیزی از این Mac ارسال'],
    ['فقط برنامه‌های این رایانه', 'فقط برنامه‌های این Mac'],
    ['چیزی روی این رایانه گوش', 'چیزی روی این Mac گوش'],
    ['فقط این رایانه\'', 'فقط این Mac\''],
  ],
  'screens/fa/Diag.html': [
    ['دنبال مسدودی، محدودیت سرعت و نشانی‌های جعلی می‌گردد. حدود 2٫5 دقیقه — اتصال', 'دنبال مسدودی و محدودیت سرعت می‌گردد. حدود 2٫5 دقیقه، اتصال'],
  ],
  'screens/fa/Diag.logic.js': [
    ['میان این رایانه و روتر', 'میان این Mac و روتر'],
    ['نسخه‌های برنامه، سرویس و ویندوز، تنظیمات', 'نسخه‌های برنامه، سرویس و macOS، تنظیمات، خرابی‌های سرویس'],
  ],
  'screens/fa/Tray.html': [
    ['این رایانه حذف شده', 'این Mac حذف شده'],
    ['این رایانه دیگر در', 'این Mac دیگر در'],
  ],
  'screens/fa/Tray.logic.js': [
    ['چیزی از این رایانه خارج', 'چیزی از این Mac خارج'],
  ],
};
