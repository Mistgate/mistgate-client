// The words about the background service of a Mac: installing, repairing, updating and removing it (src/live-mac-service.ts).
// DRAFT: the owner has not approved them with the screens yet. Where each comes from: the plan's 0b, the design's boards.
import type { Lang } from '../src/screens';

const ru = {
  mac: 'Этот Mac', server: 'Сервер', sites: 'Сайты', apps: 'Программы',
  ask: 'Подтвердите в окне macOS', note: 'macOS запросит права администратора',
  again: 'Попробовать ещё раз', get: 'Скачать Mistgate', settings: 'Открыть настройки macOS', quit: 'Закрыть Mistgate', cancel: 'Отмена',
  retry: 'Попробуйте ещё раз. Если не поможет, перезагрузите Mac',
  // not installed
  absent: ['Mistgate нужна фоновая служба', 'Она подключает VPN и работает, даже когда окно закрыто', 'Установить службу'],
  absentDeny: ['Служба не установлена', 'Без прав администратора её не поставить'],
  absentFail: 'Служба не установилась',
  old: ['Служба не установилась', 'Сначала удалите старую службу, потом установите снова. Подписки и настройки останутся', 'Удалить службу'],
  macos: ['Эта macOS новее, чем Mistgate', 'Обновите Mistgate, чтобы установить службу'],
  // the app is not where the service lets it in
  place: ['Перенесите Mistgate в «Программы»', 'Служба отвечает только приложению из этой папки. Закройте Mistgate, перетащите его в «Программы» и\u00a0откройте снова'],
  home: 'Нужна общая папка «Программы», не личная',
  // installed, and does not work
  down: ['Служба не отвечает', 'Для подключения Mistgate нужна фоновая служба', 'Исправить'],
  downDeny: 'Без прав администратора службу не запустить',
  downFail: 'Служба не запустилась',
  macosDown: 'Эта macOS новее, чем Mistgate. Обновите Mistgate', // under the title of "down"
  off: ['Служба выключена в настройках macOS', 'Включите Mistgate в «Объектах входа», и VPN снова заработает'],
  offSelf: 'Откройте их сами и найдите «Объекты входа»', // its button did not open them. The way there is named differently in macOS 13 to 26
  account: ['Служба не пускает эту учётную запись', 'Так бывает, когда Mistgate ставили из другой учётной записи этого Mac. Подписки и настройки у вас будут общими', 'Разрешить'],
  accountDrop: 'VPN ненадолго прервётся', // after the note, as its second sentence
  accountDeny: 'Без прав администратора её не пустить',
  accountFail: 'Доступ не открылся',
  list: ['Список учётных записей повреждён', 'Поможет удаление службы со стиранием данных. Подписку придётся добавить снова', 'Удалить службу'],
  // works
  outdated: ['Обновите службу Mistgate', 'Приложение новее службы. На время обновления VPN отключится, интернет пойдёт без него', 'Обновить службу'],
  outdatedDeny: ['Служба не обновлена', 'Без прав администратора её не обновить'],
  outdatedFail: 'Служба не обновилась',
  macosOn: ['Эта macOS новее, чем Mistgate', 'Служба работает. Чтобы обновить или удалить её, сначала обновите Mistgate'],
  // removing it
  row: ['Удалить службу', 'Сделайте это до того, как удалите приложение', 'Удалить…'],
  question: ['Удалить службу Mistgate?', 'VPN отключится. Подписки и настройки останутся на\u00a0этом Mac', 'Удалить службу'],
  questionErase: ['VPN отключится. Подписки и настройки сотрутся', 'Удалить и стереть'],
  erase: ['Стереть подписки и настройки', 'У всех, кто пользуется Mistgate на этом Mac. Вернуть их нельзя, место устройства в подписке останется занятым'],
  eraseHint: 'Чтобы это помогло, отметьте стирание', // only when the damaged list led to the question
  removeDeny: ['Служба не удалена', 'Без прав администратора её не удалить'],
  removed: ['Служба удалена', 'Теперь перетащите Mistgate из «Программ» в Корзину'],
  removedList: 'Установите её снова и добавьте подписку', // erased because of the damaged list: under the same title, with the button of "absent"
  kept: ['Служба не удалена', 'Попробуйте ещё раз. Если не поможет, перезагрузите Mac и повторите'],
  part: ['Служба удалена не полностью', 'Попробуйте ещё раз. Если не поможет, перезагрузите Mac и повторите'],
  data: ['Служба удалена, но данные остались', 'Подписки и настройки стереть не удалось'],
};
export type ServiceWords = typeof ru;

const en: ServiceWords = {
  mac: 'This Mac', server: 'Server', sites: 'Sites', apps: 'Applications',
  ask: 'Confirm in the macOS prompt', note: 'macOS will ask for administrator rights',
  again: 'Try again', get: 'Download Mistgate', settings: 'Open macOS settings', quit: 'Quit Mistgate', cancel: 'Cancel',
  retry: 'Try again. If it doesn’t help, restart your Mac',
  absent: ['Mistgate needs its background service', 'It connects the VPN and keeps working when the window is closed', 'Install the service'],
  absentDeny: ['The service isn’t installed', 'It can’t be installed without administrator rights'],
  absentFail: 'The service wasn’t installed',
  old: ['The service wasn’t installed', 'Remove the old service first, then install it again. Your subscriptions and settings will stay', 'Remove the service'],
  macos: ['This macOS is newer than Mistgate', 'Update Mistgate to install its service'],
  place: ['Move Mistgate to Applications', 'The service only answers the app in that folder. Quit Mistgate, drag it to Applications and open it again'],
  home: 'Use the shared Applications folder, not the one in your home folder',
  down: ['Service isn’t responding', 'Mistgate needs its background service to connect', 'Fix it'],
  downDeny: 'The service can’t start without administrator rights',
  downFail: 'Service didn’t start',
  macosDown: 'This macOS is newer than Mistgate. Update Mistgate',
  off: ['The service is turned off in macOS settings', 'Turn Mistgate on in Login Items, and VPN will work again'],
  offSelf: 'Open them yourself and find Login Items',
  account: ['The service doesn’t let this account in', 'This happens when Mistgate was installed from another account on this Mac. You will share subscriptions and settings', 'Allow'],
  accountDrop: 'VPN will drop for a moment',
  accountDeny: 'It can’t be let in without administrator rights',
  accountFail: 'Access wasn’t given',
  list: ['The list of accounts is damaged', 'Removing the service and erasing its data will help. You will need to add the subscription again', 'Remove the service'],
  outdated: ['Update the Mistgate service', 'The app is newer than the service. VPN turns off while it updates, and the internet goes without it', 'Update the service'],
  outdatedDeny: ['The service wasn’t updated', 'It can’t be updated without administrator rights'],
  outdatedFail: 'The service didn’t update',
  macosOn: ['This macOS is newer than Mistgate', 'The service is working. To update or remove it, update Mistgate first'],
  row: ['Remove the service', 'Do this before you delete the app', 'Remove…'],
  question: ['Remove the Mistgate service?', 'VPN will turn off. Subscriptions and settings stay on this Mac', 'Remove the service'],
  questionErase: ['VPN will turn off. Subscriptions and settings will be erased', 'Remove and erase'],
  erase: ['Erase subscriptions and settings', 'For everyone who uses Mistgate on this Mac. This can’t be undone, and the device still counts in the subscription'],
  eraseHint: 'For this to help, tick the erase option',
  removeDeny: ['The service wasn’t removed', 'It can’t be removed without administrator rights'],
  removed: ['The service is removed', 'Now drag Mistgate from Applications to the Trash'],
  removedList: 'Install it again and add your subscription',
  kept: ['The service wasn’t removed', 'Try again. If it doesn’t help, restart your Mac and repeat'],
  part: ['The service wasn’t fully removed', 'Try again. If it doesn’t help, restart your Mac and repeat'],
  data: ['The service is removed, but the data is still there', 'Subscriptions and settings couldn’t be erased'],
};

// NOT TRANSLATED: zh, fa and tr show the English words until the owner has approved ru and en.
// A language leaves this list together with its words being put in below: tools/check-mac-service.mjs fails on one without the other.
export const ENGLISH_FOR_NOW: Lang[] = ['zh', 'fa', 'tr'];

export const SERVICE_WORDS: Partial<Record<Lang, ServiceWords>> = { ru, en };
