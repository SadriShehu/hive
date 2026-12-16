import { test, equal } from './harness.js';
import { parseAnsi, plainText, paletteColor } from '../ansi.js';

const esc = '\u001b';
const shape = (lines) => lines.map((line) => line.map((part) => [part.text, part.className, part.color, part.background].filter(Boolean)));

test('ansi: plain text splits into lines', () => {
  equal(shape(parseAnsi('one\ntwo\r\n\nfour')), [[['one']], [['two']], [], [['four']]]);
});

test('ansi: basic and bright colours become classes', () => {
  equal(shape(parseAnsi(esc + '[31mred' + esc + '[92;44mmix' + esc + '[0mplain')), [[['red', 'fg-1'], ['mix', 'fg-10 bg-4'], ['plain']]]);
});

test('ansi: bold, inverse and their resets', () => {
  equal(shape(parseAnsi(esc + '[1;7mA' + esc + '[22mB' + esc + '[27mC' + esc + '[mD')), [[['A', 'bold inverse'], ['B', 'inverse'], ['C'], ['D']]]);
});

test('ansi: 256 colours and true colours become colour values', () => {
  const lines = parseAnsi(esc + '[38;5;208mA' + esc + '[48;2;1;2;3mB' + esc + '[38;5;4mC' + esc + '[39;49mD');
  equal(shape(lines), [[['A', 'rgb(255,135,0)'], ['B', 'rgb(255,135,0)', 'rgb(1,2,3)'], ['C', 'fg-4', 'rgb(1,2,3)'], ['D']]]);
  equal([paletteColor(232), paletteColor(255), paletteColor(16), paletteColor(300)], ['rgb(8,8,8)', 'rgb(238,238,238)', 'rgb(0,0,0)', '']);
});

test('ansi: a style continues on the next line', () => {
  equal(shape(parseAnsi(esc + '[32mgreen\nstill')), [[['green', 'fg-2']], [['still', 'fg-2']]]);
});

test('ansi: other escape sequences are removed', () => {
  const input = esc + '[2K' + esc + '[1;5Hmoved' + esc + ']0;title\u0007 ok' + esc + ']8;;http://x' + esc + '\\link' + esc + '(B';
  equal(plainText(input), 'moved oklink');
});

test('ansi: a colour value never carries text from the input', () => {
  const lines = parseAnsi(esc + '[38;2;999;0;0mA' + esc + '[38;5;xmB' + esc + '[38;2mC');
  equal(lines[0].map((part) => part.color), ['', '', '']);
});

test('ansi: markup stays text', () => {
  equal(parseAnsi('<img src=x onerror=alert(1)>')[0][0].text, '<img src=x onerror=alert(1)>');
});

test('ansi: a broken sequence at the end does not fail', () => {
  equal(plainText('a' + esc), 'a');
  equal(plainText('a' + esc + '[31'), 'a');
  equal(plainText('a' + esc + ']0;no end'), 'a');
});
