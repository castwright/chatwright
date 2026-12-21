'use strict';
// The theme editor (#172): what it can change, and how it reads and writes a
// theme file. Kept out of the page so Node can test it
// (test/theme-editor-logic.test.js). Not in multichat.
//
// A theme is a plain CSS file. The editor owns one block in it, between two
// marker comments: a :root rule with the variables you've changed here. It
// rewrites that block and nothing else, so rules written by hand stay as they
// are. The block goes at the end of the file, so its values win over the
// same variables set earlier in it.
(function (root, factory) {
  if (typeof module === 'object' && module.exports) module.exports = factory();
  else root.ThemeEditorLogic = factory();
})(typeof self !== 'undefined' ? self : this, function () {
  const START = '/* --- theme editor: start ---';
  const END = '/* --- theme editor: end --- */';
  const NOTE = START + '\n' +
    "   Written by Chatwright's theme editor, which rewrites what's between\n" +
    "   these two lines. The rest of this file is yours and it's left alone. */\n";

  // Fields, per page. type: color (with alpha), bubble (the overlay's --bg and
  // --bg-opacity together), length (a number and a unit), weight, font.
  // reload: the page reads it once when it loads, so the preview reloads.
  const WEIGHTS = ['400', '500', '600', '700', '800', '900'];
  const FIELDS = {
    overlay: [
      { group: 'Text', v: '--font', label: 'Font', type: 'font' },
      { group: 'Text', v: '--size', label: 'Text size', type: 'length', unit: 'px', min: 10, max: 48, step: 1 },
      { group: 'Text', v: '--text', label: 'Text colour', type: 'color' },
      { group: 'Text', v: '--name-weight', label: 'Name weight', type: 'weight' },
      { group: 'Text', v: '--sys-color', label: 'Sub/raid line colour', type: 'color' },
      { group: 'Bubbles', v: '--bg', label: 'Bubble colour', type: 'bubble' },
      { group: 'Bubbles', v: '--radius', label: 'Corner radius', type: 'length', unit: 'px', min: 0, max: 30, step: 1 },
      { group: 'Bubbles', v: '--line-gap', label: 'Space between messages', type: 'length', unit: 'px', min: 0, max: 30, step: 1, reload: true },
      { group: 'Bubbles', v: '--emote-size', label: 'Emote size', type: 'length', unit: 'em', min: 1, max: 3, step: 0.05 },
      { group: 'Motion', v: '--anim', label: 'Enter/leave time', type: 'length', unit: 'ms', min: 0, max: 1500, step: 10, reload: true },
      { group: 'Motion', v: '--dissolve', label: 'Edge fade height', type: 'length', unit: 'px', min: 0, max: 60, step: 1, reload: true },
      { group: 'Viewer bar', v: '--viewers-bg', label: 'Strip colour', type: 'color' },
      { group: 'Viewer bar', v: '--viewers-color', label: 'Number colour', type: 'color' },
      { group: 'Viewer bar', v: '--viewers-radius', label: 'Strip corner radius', type: 'length', unit: 'px', min: 0, max: 30, step: 1 },
      { group: 'Viewer bar', v: '--viewers-twitch', label: 'Twitch shape', type: 'color' },
      { group: 'Viewer bar', v: '--viewers-youtube', label: 'YouTube shape', type: 'color' },
    ],
    dock: [
      { group: 'Text', v: '--font', label: 'Font', type: 'font' },
      { group: 'Text', v: '--size', label: 'Text size', type: 'length', unit: 'px', min: 10, max: 24, step: 1 },
      { group: 'Text', v: '--ink', label: 'Text', type: 'color' },
      { group: 'Text', v: '--mut', label: 'Quiet text (sub/raid lines)', type: 'color' },
      { group: 'Text', v: '--time', label: 'Timestamps', type: 'color' },
      { group: 'Surfaces', v: '--bg', label: 'Background', type: 'color' },
      { group: 'Surfaces', v: '--hover', label: 'Line under the pointer', type: 'color' },
      { group: 'Surfaces', v: '--super', label: 'Super Chat line', type: 'color' },
      { group: 'Surfaces', v: '--card', label: 'Reply box', type: 'color' },
      { group: 'Surfaces', v: '--field', label: 'Text field', type: 'color' },
      { group: 'Surfaces', v: '--line', label: 'Borders', type: 'color' },
      { group: 'Accents', v: '--acc', label: 'Accent', type: 'color' },
      { group: 'Accents', v: '--on-acc', label: 'Text on the accent', type: 'color' },
      { group: 'Accents', v: '--ok', label: 'OK', type: 'color' },
      { group: 'Accents', v: '--err', label: 'Error', type: 'color' },
      { group: 'Platforms', v: '--tw', label: 'Twitch', type: 'color' },
      { group: 'Platforms', v: '--yt', label: 'YouTube', type: 'color' },
      { group: 'Platforms', v: '--tw-edge', label: 'Twitch line edge', type: 'color' },
      { group: 'Platforms', v: '--yt-edge', label: 'YouTube line edge', type: 'color' },
      { group: 'Chips', v: '--chip', label: 'Chip', type: 'color' },
      { group: 'Chips', v: '--chip-glass', label: 'Floating chip', type: 'color' },
      { group: 'Chips', v: '--chip-on', label: 'Chip, picked', type: 'color' },
    ],
  };

  // ---------- the file ----------

  // split cuts a theme file round the editor's block: the text before and
  // after it, and the variables in it, in order. A file without the block
  // is all "before".
  function split(css) {
    css = String(css || '');
    const i = css.indexOf(START);
    const j = i < 0 ? -1 : css.indexOf(END, i);
    if (j < 0) return { before: css, after: '', vars: new Map(), had: false };
    const body = css.slice(i, j).replace(/\/\*[\s\S]*?\*\//g, '');
    const vars = new Map();
    const re = /(--[A-Za-z0-9_-]+)\s*:\s*([^;{}]+?)\s*;/g;
    let m;
    while ((m = re.exec(body))) vars.set(m[1], m[2]);
    return { before: css.slice(0, i), after: css.slice(j + END.length), vars, had: true };
  }

  // block is the editor's block for vars, or '' for none.
  function block(vars) {
    if (!vars.size) return '';
    let out = NOTE + ':root {\n';
    for (const [k, v] of vars) out += '  ' + k + ': ' + v + ';\n';
    return out + '}\n' + END;
  }

  // join puts a file back together with vars as the editor's block: where
  // the block was, or at the end of the file.
  function join(parts, vars) {
    const b = block(vars);
    if (parts.had) {
      if (b) return parts.before + b + parts.after;
      return (parts.before.replace(/\s+$/, '') + '\n' + parts.after.replace(/^\s+/, '')).replace(/^\n/, '');
    }
    if (!b) return parts.before;
    const before = parts.before.replace(/\s+$/, '');
    return (before ? before + '\n\n' : '') + b + '\n';
  }

  // safe reports whether v can go in the block as a value: nothing that
  // ends the declaration or the rule.
  function safe(v) {
    return typeof v === 'string' && v.trim() !== '' && !/[;{}<>]|\/\*|\*\//.test(v);
  }

  // ---------- values ----------

  function hex2(n) { return Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0'); }
  function round2(n) { return Math.round(n * 100) / 100; }

  // parseColor reads a colour the way pages give them back: #rgb, #rgba,
  // #rrggbb, #rrggbbaa, rgb()/rgba() with commas or spaces, transparent.
  // → { hex: '#rrggbb', a: 0–1 }, or null for anything else.
  function parseColor(s) {
    s = String(s || '').trim().toLowerCase();
    if (s === 'transparent') return { hex: '#000000', a: 0 };
    let m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/.exec(s);
    if (m) {
      let h = m[1];
      if (h.length <= 4) h = h.split('').map(c => c + c).join('');
      return { hex: '#' + h.slice(0, 6), a: h.length === 8 ? round2(parseInt(h.slice(6), 16) / 255) : 1 };
    }
    m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)\s*(?:[,/]\s*([\d.]+%?)\s*)?\)$/.exec(s);
    if (m) {
      let a = m[4] === undefined ? 1 : parseFloat(m[4]) / (m[4].endsWith('%') ? 100 : 1);
      a = Math.max(0, Math.min(1, a));
      return { hex: '#' + hex2(+m[1]) + hex2(+m[2]) + hex2(+m[3]), a: round2(a) };
    }
    return null;
  }

  function rgb(hex) {
    return [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16)).join(', ');
  }

  // formatColor writes a picked colour: #rrggbb when solid, rgba() when not.
  function formatColor(hex, a) {
    a = a === undefined ? 1 : round2(a);
    return a >= 1 ? hex.toLowerCase() : 'rgba(' + rgb(hex) + ', ' + a + ')';
  }

  // bubble is the overlay's --bg and --bg-opacity together: the colour keeps
  // its opacity in --bg-opacity, so ?bg= on an overlay address still works.
  function bubble(hex, a) {
    return [['--bg', 'rgba(' + rgb(hex) + ', var(--bg-opacity))'], ['--bg-opacity', String(round2(a))]];
  }

  // parseLength reads "17px" in the unit given; null for anything else.
  function parseLength(s, unit) {
    const m = /^\s*(-?\d*\.?\d+)([a-z%]*)\s*$/i.exec(String(s || ''));
    if (!m || m[2].toLowerCase() !== unit) return null;
    return parseFloat(m[1]);
  }

  function formatLength(n, unit) { return round2(n) + unit; }

  // parseFont is the first family in a font list, without its quotes.
  function parseFont(s) {
    const first = String(s || '').split(',')[0].trim();
    return first.replace(/^(["'])(.*)\1$/, '$2');
  }

  // formatFont is a font list for one family, with the defaults behind it for
  // anything it doesn't have. Generic names (system-ui, serif…) stay bare.
  const GENERIC = /^(serif|sans-serif|monospace|cursive|fantasy|system-ui|ui-[a-z-]+)$/;
  function formatFont(name) {
    name = String(name || '').replace(/["'\\;{}<>]/g, '').replace(/\s+/g, ' ').trim();
    if (!name) return null;
    return (GENERIC.test(name) ? name : JSON.stringify(name)) + ', "Segoe UI", system-ui, sans-serif';
  }

  // fieldValue is what a field's control shows, from the page's computed
  // value of its variable (and, for the bubble, of --bg-opacity). null means
  // the page has something the control can't show: the control starts at
  // its middle and the value stays until you change it.
  function fieldValue(f, get) {
    const raw = String(get(f.v) || '').trim();
    switch (f.type) {
      case 'color': return parseColor(raw);
      case 'bubble': return parseColor(raw);   // a page gives --bg back with the opacity filled in
      case 'length': return parseLength(raw, f.unit);
      case 'weight': return WEIGHTS.includes(raw) ? raw : null;
      case 'font': return raw ? parseFont(raw) : null;
    }
    return null;
  }

  // nameFor suggests a name to save a theme you started from under: your own
  // theme keeps its name; a preset or the default gets "my-<name>", and a
  // number after it if that's taken.
  function nameFor(start, custom, taken) {
    if (custom) return start;
    const base = 'my-' + (start === 'default' ? 'theme' : start);
    const has = n => taken.some(t => t.toLowerCase() === n.toLowerCase());
    if (!has(base)) return base;
    for (let i = 2; ; i++) if (!has(base + '-' + i)) return base + '-' + i;
  }

  // NAME matches internal/themes: what a theme may be called.
  const NAME = /^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$/;
  // nameProblem is why name won't save, or '' when it will.
  function nameProblem(name, presets) {
    if (!NAME.test(name) || name.includes('..')) return 'Use letters, digits, spaces, - _ and . (up to 64), starting with a letter or digit.';
    if (name.toLowerCase() === 'default') return '"default" is the built-in look: pick another name.';
    if (presets.includes(name)) return 'That\'s a built-in preset\'s name: pick one of your own.';
    return '';
  }

  return {
    START, END, FIELDS, WEIGHTS,
    split, join, block, safe,
    parseColor, formatColor, bubble, parseLength, formatLength, parseFont, formatFont,
    fieldValue, nameFor, nameProblem,
  };
});
