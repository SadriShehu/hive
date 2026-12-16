const escape = '\u001b';
const bell = '\u0007';
const flags = { 1: 'bold', 2: 'dim', 3: 'italic', 4: 'underline', 7: 'inverse', 9: 'strike' };
const flagResets = { 22: ['bold', 'dim'], 23: ['italic'], 24: ['underline'], 27: ['inverse'], 29: ['strike'] };
const cubeLevels = [0, 95, 135, 175, 215, 255];

function plainStyle() {
  return { fg: '', bg: '', bold: false, dim: false, italic: false, underline: false, inverse: false, strike: false };
}

export function paletteColor(index) {
  if (!Number.isInteger(index) || index < 0 || index > 255) return '';
  if (index < 16) return 'c' + index;
  if (index >= 232) {
    const grey = 8 + (index - 232) * 10;
    return 'rgb(' + grey + ',' + grey + ',' + grey + ')';
  }
  const cube = index - 16;
  const red = cubeLevels[Math.floor(cube / 36)];
  const green = cubeLevels[Math.floor(cube / 6) % 6];
  const blue = cubeLevels[cube % 6];
  return 'rgb(' + red + ',' + green + ',' + blue + ')';
}

function byte(value) {
  return Number.isInteger(value) && value >= 0 && value <= 255;
}

function extendedColor(codes, at) {
  if (codes[at + 1] === 5) return { color: paletteColor(codes[at + 2]), used: 2 };
  if (codes[at + 1] === 2) {
    const [red, green, blue] = [codes[at + 2], codes[at + 3], codes[at + 4]];
    const color = byte(red) && byte(green) && byte(blue) ? 'rgb(' + red + ',' + green + ',' + blue + ')' : '';
    return { color, used: 4 };
  }
  return { color: '', used: codes.length };
}

function applyCodes(style, text) {
  const codes = text === '' ? [0] : text.split(/[;:]/).map((part) => (part === '' ? 0 : Number(part)));
  let next = { ...style };
  for (let at = 0; at < codes.length; at += 1) {
    const code = codes[at];
    if (code === 0) next = plainStyle();
    else if (flags[code]) next[flags[code]] = true;
    else if (flagResets[code]) flagResets[code].forEach((flag) => { next[flag] = false; });
    else if (code >= 30 && code <= 37) next.fg = 'c' + (code - 30);
    else if (code >= 90 && code <= 97) next.fg = 'c' + (code - 82);
    else if (code === 39) next.fg = '';
    else if (code >= 40 && code <= 47) next.bg = 'c' + (code - 40);
    else if (code >= 100 && code <= 107) next.bg = 'c' + (code - 92);
    else if (code === 49) next.bg = '';
    else if (code === 38 || code === 48) {
      const { color, used } = extendedColor(codes, at);
      if (code === 38) next.fg = color;
      else next.bg = color;
      at += used;
    }
  }
  return next;
}

function sequenceEnd(text, start) {
  const kind = text[start + 1];
  if (kind === '[') {
    let at = start + 2;
    while (at < text.length && (text.charCodeAt(at) < 0x40 || text.charCodeAt(at) > 0x7e)) at += 1;
    return at + 1;
  }
  if (kind === ']') {
    const byBell = text.indexOf(bell, start);
    const byTerminator = text.indexOf(escape + '\\', start);
    if (byBell < 0 && byTerminator < 0) return text.length;
    if (byBell >= 0 && (byTerminator < 0 || byBell < byTerminator)) return byBell + 1;
    return byTerminator + 2;
  }
  const charsetChoice = '()*+'.includes(kind || ' ');
  return Math.min(text.length, start + (charsetChoice ? 3 : 2));
}

function classNames(style) {
  const names = ['bold', 'dim', 'italic', 'underline', 'inverse', 'strike'].filter((flag) => style[flag]);
  if (style.fg.startsWith('c')) names.push('fg-' + style.fg.slice(1));
  if (style.bg.startsWith('c')) names.push('bg-' + style.bg.slice(1));
  return names.join(' ');
}

function span(text, style) {
  return {
    text,
    className: classNames(style),
    color: style.fg.startsWith('rgb') ? style.fg : '',
    background: style.bg.startsWith('rgb') ? style.bg : '',
  };
}

export function parseAnsi(input) {
  const text = String(input || '').replace(/\r\n?/g, '\n');
  const lines = [[]];
  let style = plainStyle();
  let pending = '';
  const flush = () => {
    if (pending) lines[lines.length - 1].push(span(pending, style));
    pending = '';
  };
  for (let at = 0; at < text.length;) {
    const char = text[at];
    if (char === '\n') {
      flush();
      lines.push([]);
      at += 1;
    } else if (char === escape) {
      flush();
      const end = sequenceEnd(text, at);
      if (text[at + 1] === '[' && text[end - 1] === 'm') style = applyCodes(style, text.slice(at + 2, end - 1));
      at = end;
    } else {
      pending += char;
      at += 1;
    }
  }
  flush();
  return lines;
}

export function plainText(input) {
  return parseAnsi(input).map((line) => line.map((part) => part.text).join('')).join('\n');
}
