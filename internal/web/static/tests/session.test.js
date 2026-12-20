import { test, equal } from './harness.js';
import {
  keyBar, labelOf, tabsOf, defaultTab, composeState, keysState, canSubmit, fitFontSize, metaLine,
  screenModes, defaultScreenMode, screenModeHint, fitsWhenReadable, smallestReadableFontSize, isRule, withoutBoxEnd, transcriptItems, statusWord,
} from '../sessionlogic.js';

const allowedByTheServer = ['Enter', 'Escape', 'Up', 'Down', 'Left', 'Right', 'Tab', 'BTab', 'Space', 'BSpace', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 'y', 'n', 'C-c'];

function session(more = {}) {
  const ok = { ok: true, reason: '' };
  return { id: 'claude:a', tool: 'claude', kind: 'interactive', status: 'idle', has_pane: true, live: true, actions: { send: { ...ok, reopens: false }, keys: ok, stop: ok, reopen: { ok: false, reason: 'it is still running' } }, ...more };
}

test('session: each key of the bar is in the list of the server', () => {
  equal(keyBar.filter((item) => !allowedByTheServer.includes(item.key)), []);
  equal(new Set(keyBar.map((item) => item.key)).size, keyBar.length);
});

test('session: only Ctrl+C asks for a confirm', () => {
  equal(keyBar.filter((item) => item.confirm).map((item) => item.key), ['C-c']);
  equal([labelOf('Escape'), labelOf('BTab'), labelOf('7')], ['Esc', '⇧Tab', '7']);
});

test('session: the page opens on Screen only when the session needs the user', () => {
  equal(defaultTab(session({ status: 'attention' })), 'screen');
  equal(defaultTab(session({ status: 'working' })), 'transcript');
  equal(defaultTab(session({ status: 'attention', has_pane: false })), 'transcript');
});

test('session: no pane, or a subagent, shows only the transcript', () => {
  equal(tabsOf(session()), ['screen', 'transcript']);
  equal(tabsOf(session({ has_pane: false })), ['transcript']);
  equal(tabsOf(session({ kind: 'internal' })), ['transcript']);
  equal(tabsOf(undefined), ['transcript']);
});

test('session: the message box follows the allowed action and the connection', () => {
  const refused = session({ actions: { ...session().actions, send: { ok: false, reason: 'a headless run takes no input', reopens: false } } });
  equal(composeState(refused, true, false), { enabled: false, hint: 'a headless run takes no input' });
  equal(composeState(session(), false, false), { enabled: false, hint: 'No connection.' });
  equal(composeState(session(), true, true), { enabled: false, hint: 'Sending…' });
  equal(composeState(session(), true, false), { enabled: true, hint: '' });
  const ended = session({ actions: { ...session().actions, send: { ok: true, reason: '', reopens: true } } });
  equal(composeState(ended, true, false), { enabled: true, hint: 'Reopens with your message.' });
});

test('session: an empty message cannot go out', () => {
  const enabled = { enabled: true, hint: '' };
  equal([canSubmit('  \n', enabled), canSubmit('go', enabled), canSubmit('go', { enabled: false, hint: '' })], [false, true, false]);
});

test('session: the key bar is off with no connection and when the server refuses keys', () => {
  equal(keysState(session(), false, false, true).enabled, false);
  equal(keysState(session(), true, true, true).enabled, false);
  equal(keysState(session(), true, false, true).enabled, true);
  equal(keysState(session(), true, false, null).enabled, false);
  const refused = session({ actions: { ...session().actions, keys: { ok: false, reason: 'takes no keys' } } });
  equal(keysState(refused, true, false), { enabled: false, hint: 'takes no keys' });
});

test('session: fit width makes the text smaller for a wide pane, within limits', () => {
  equal(fitFontSize(390, 203), smallestReadableFontSize);
  equal(fitFontSize(374, 349), 7);
  equal(fitFontSize(390, 60), 10.7);
  equal(fitFontSize(1000, 40), 14);
  equal(fitFontSize(0, 0), 12);
});

test('session: the meta line leaves out what hive does not know', () => {
  equal(metaLine({ tool: 'claude', folder: 'x' }), 'claude · x');
  equal(metaLine({ tool: 'claude', model: 'opus', cwd: '/a/b' }), 'claude · opus · /a/b');
});

test('session: three width modes, in this order', () => {
  equal(screenModes.map((item) => item.mode), ['scroll', 'fit', 'wrap']);
});

test('session: the first mode follows the width of the pane and of the screen', () => {
  equal(defaultScreenMode(374, 40), 'scroll');
  equal(defaultScreenMode(374, 51), 'scroll');
  equal(defaultScreenMode(374, 80), 'fit');
  equal(defaultScreenMode(374, 88), 'fit');
  equal(defaultScreenMode(374, 100), 'wrap');
  equal(defaultScreenMode(374, 349), 'wrap');
  equal(defaultScreenMode(1000, 120), 'scroll');
  equal([defaultScreenMode(760, 120), defaultScreenMode(760, 158)], ['fit', 'wrap']);
  equal(defaultScreenMode(0, 349), 'scroll');
});

test('session: Fit never goes below the smallest size that a person can read, and says so', () => {
  equal(fitsWhenReadable(374, 349), false);
  equal(fitsWhenReadable(374, 80), true);
  equal(screenModeHint('fit', 374, 349).startsWith('Too wide'), true);
  equal([screenModeHint('fit', 374, 80), screenModeHint('wrap', 374, 349), screenModeHint('scroll', 374, 349)], ['', '', '']);
});

const line = (...texts) => texts.map((text) => ({ text, className: '', color: '', background: '' }));
const textOf = (parts) => parts.map((part) => part.text).join('');

test('session: in Wrap, a line drawn across the pane is a rule, and text is not', () => {
  equal([isRule(line('─'.repeat(158))), isRule(line('╭', '─'.repeat(40), '╮')), isRule(line('----------------'))], [true, true, true]);
  equal([isRule(line('── Bash command ──────')), isRule(line('   ')), isRule(line('---')), isRule([])], [false, false, false, false]);
});

test('session: in Wrap, the right side of a box and the spaces before it go away', () => {
  equal(textOf(withoutBoxEnd(line('│ run the tests', ' '.repeat(80), '│'))), '│ run the tests');
  equal(textOf(withoutBoxEnd(line('a | b |'))), 'a | b |');
  equal(textOf(withoutBoxEnd(line('plain   '))), 'plain');
  equal(withoutBoxEnd(line('    ')), []);
});

test('session: tool calls in a row become one item, and each item keeps its key when older lines leave', () => {
  const lines = [
    { role: 'user', text: 'go' }, { role: 'tool', text: 'Read: a' }, { role: 'tool', text: 'Bash: b' },
    { role: 'assistant', text: 'ok' }, { role: 'tool', text: 'Read: a' }, { role: 'assistant', text: 'ok' },
  ];
  const items = transcriptItems(lines);
  equal(items.map((item) => item.steps || item.text), ['go', ['Read: a', 'Bash: b'], 'ok', ['Read: a'], 'ok']);
  equal(new Set(items.map((item) => item.key)).size, items.length);
  equal(transcriptItems(lines.slice(1)).slice(0, 2).map((item) => item.key), items.slice(1, 3).map((item) => item.key));
});

test('session: the status is said in the words of hive ls', () => {
  equal([statusWord('attention'), statusWord('idle')], ['needs you', 'idle']);
});
