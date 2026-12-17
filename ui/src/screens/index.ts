import { register } from '../dc';

export const LANGS = ['en', 'ru', 'fa', 'zh', 'tr'] as const;
export type Lang = (typeof LANGS)[number];

const html = import.meta.glob('./*/*.html', { query: '?raw', import: 'default' }) as Record<string, () => Promise<string>>;
const logic = import.meta.glob('./*/*.logic.js', { import: 'default' }) as Record<string, () => Promise<any>>;

// The screens of one language, with its stylesheet and fonts (Farsi is mirrored, Chinese has its own font stack).
export async function loadScreens(lang: Lang) {
  const css = lang === 'fa'
    ? Promise.all([import('../design/app.fa.css'), import('@fontsource-variable/vazirmatn')])
    : lang === 'zh'
      ? Promise.all([import('../design/app.zh.css'), import('@fontsource-variable/noto-sans-sc')])
      : import('../design/app.css');
  const files = Object.keys(html).filter((f) => f.startsWith(`./${lang}/`));
  const [, ...loaded] = await Promise.all([css, ...files.map(async (file) => {
    const name = file.slice(lang.length + 3, -5);
    let markup = await html[file]();
    if (name === 'Settings') {
      // The protocol radio group becomes a list: six ways do not fit one row, and the design's sliding plate counts
      // at most five buttons. The words are the translation's own; Mist stays hidden until a subscription has it.
      markup = markup.replace(/<div class="pick" role="radiogroup" aria-label="([^"]*)">((?:(?!<\/div>).)*prSet\.auto(?:(?!<\/div>).)*)<\/div>/, (_, label: string, buttons: string) => {
        const options = [...buttons.matchAll(/onClick="\{\{prSet\.(\w+)\}\}">([^<]*)<\/button>/g)].map(([, key, word]) => `<option value="${key}">${word}</option>`);
        return `<select class="pr-sel" aria-label="${label}" value="{{prVal}}" onChange="{{prPick}}">${options.join('')}<option value="mist" hidden="{{mistHide}}">Mist</option></select>`;
      });
    }
    return [name, register(name, await logic[`./${lang}/${name}.logic.js`](), markup)] as const;
  })]);
  return Object.fromEntries(loaded);
}
