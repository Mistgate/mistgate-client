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
      // The generated radio group is identical in all five translations.
      const tt = '<button role="radio" class="{{pr.tt}}" aria-checked="{{prA.tt}}" onClick="{{prSet.tt}}">TrustTunnel</button>';
      const mist = '<button role="radio" class="{{pr.mist}}" aria-checked="{{prA.mist}}" onClick="{{prSet.mist}}">Mist</button>';
      markup = markup.replace(tt, tt + '<sc-if value="{{mistAvailable}}" hint-placeholder-val="{{false}}">' + mist + '</sc-if>');
    }
    return [name, register(name, await logic[`./${lang}/${name}.logic.js`](), markup)] as const;
  })]);
  return Object.fromEntries(loaded);
}
