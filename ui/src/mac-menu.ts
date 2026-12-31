// The menu at the top of a Mac's screen, in the window's language: the words macOS itself uses for these items. Farsi is
// not a language of macOS: its words are ours. The order is WORDS of src-tauri/src/mac.rs.
import { invoke } from './live-hide';

const WORDS: Record<string, string[]> = {
  en: ['Settings…', 'Hide Mistgate', 'Hide Others', 'Show All', 'Quit Mistgate', 'Edit', 'Undo', 'Redo', 'Cut', 'Copy', 'Paste', 'Select All', 'Window', 'Minimize', 'Close'],
  ru: ['Настройки…', 'Скрыть Mistgate', 'Скрыть остальные', 'Показать все', 'Завершить Mistgate', 'Правка', 'Отменить', 'Повторить', 'Вырезать', 'Скопировать', 'Вставить', 'Выбрать все', 'Окно', 'Убрать в Dock', 'Закрыть'],
  tr: ['Ayarlar…', 'Mistgate’i Gizle', 'Diğerlerini Gizle', 'Tümünü Göster', 'Mistgate’ten Çık', 'Düzen', 'Geri Al', 'Yinele', 'Kes', 'Kopyala', 'Yapıştır', 'Tümünü Seç', 'Pencere', 'Küçült', 'Kapat'],
  zh: ['设置…', '隐藏 Mistgate', '隐藏其他', '全部显示', '退出 Mistgate', '编辑', '撤销', '重做', '剪切', '拷贝', '粘贴', '全选', '窗口', '最小化', '关闭'],
  fa: ['تنظیمات…', 'پنهان کردن Mistgate', 'پنهان کردن بقیه', 'نمایش همه', 'خروج از Mistgate', 'ویرایش', 'واگرد', 'ازنو', 'برش', 'کپی', 'چسباندن', 'انتخاب همه', 'پنجره', 'کوچک کردن', 'بستن'],
};

// The theme is the window's own: macOS is told of it, or it draws its buttons on our dark window as on a light one
export const sayLook = () => void invoke('app_look', { light: localStorage.getItem('theme') === 'light' }).catch(() => {});

export const sayMenu = () => void invoke('app_menu', { words: WORDS[document.documentElement.lang] ?? WORDS.en }).catch(() => {});
