// The HTML parser lower-cases attribute names; React wants its own spelling for these. A handler that is missing here would
// be dropped by React without a word: the control is on the screen and does nothing. So the build stops on one (vite.config.ts).
export const NAMES: Record<string, string> = {
  class: 'className', for: 'htmlFor', onclick: 'onClick', onchange: 'onChange', onmouseenter: 'onMouseEnter', onmouseleave: 'onMouseLeave', tabindex: 'tabIndex', maxlength: 'maxLength',
  spellcheck: 'spellCheck', readonly: 'readOnly', autocomplete: 'autoComplete', inputmode: 'inputMode', oninput: 'onInput', onkeydown: 'onKeyDown',
};

// The handlers in the tags of a template (<button onClick="{{...}}">) that NAMES does not have.
export const unknownHandlers = (markup: string) =>
  [...new Set([...markup.matchAll(/(?<=<[a-z][^<>]*\s)on[a-z]+(?=\s*=\s*(?:["']|\{\{))/gi)].map(([name]) => name).filter((name) => !Object.hasOwn(NAMES, name.toLowerCase())))];
