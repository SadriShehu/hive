export const keyBar = [
  { label: 'Enter', key: 'Enter' },
  { label: 'Esc', key: 'Escape' },
  { label: '↑', key: 'Up' },
  { label: '↓', key: 'Down' },
  { label: '1', key: '1' },
  { label: '2', key: '2' },
  { label: '3', key: '3' },
  { label: '4', key: '4' },
  { label: 'y', key: 'y' },
  { label: 'n', key: 'n' },
  { label: '←', key: 'Left' },
  { label: '→', key: 'Right' },
  { label: 'Tab', key: 'Tab' },
  { label: '⇧Tab', key: 'BTab' },
  { label: '⌫', key: 'BSpace' },
  { label: 'Ctrl+C', key: 'C-c', confirm: 'Send Ctrl+C? It can stop the agent.' },
];

export function labelOf(key) {
  const entry = keyBar.find((item) => item.key === key);
  return entry ? entry.label : key;
}

export function tabsOf(session) {
  return session && session.has_pane && session.kind !== 'internal' ? ['screen', 'transcript'] : ['transcript'];
}

export function defaultTab(session) {
  const tabs = tabsOf(session);
  return tabs.includes('screen') && session.status === 'attention' ? 'screen' : 'transcript';
}

export function composeState(session, online, busy) {
  if (!session) return { enabled: false, hint: '' };
  const send = session.actions.send;
  if (!send.ok) return { enabled: false, hint: send.reason };
  if (!online) return { enabled: false, hint: 'No connection.' };
  if (busy) return { enabled: false, hint: 'Sending…' };
  return { enabled: true, hint: send.reopens ? 'Reopens with your message.' : '' };
}

export function keysState(session, online, busy, hasSnapshot) {
  if (!session) return { enabled: false, hint: '' };
  if (!session.actions.keys.ok) return { enabled: false, hint: session.actions.keys.reason };
  return { enabled: online && !busy && Boolean(hasSnapshot), hint: '' };
}

export function canSubmit(text, compose) {
  return compose.enabled && text.trim() !== '';
}

const charWidthPerFontPixel = 0.602;
const normalFontSize = 12;
const largestFontSize = 14;

export const smallestReadableFontSize = 7;
const smallestComfortableFontSize = 10;
const widerThanAPhone = 600;

export const screenModes = [
  { mode: 'scroll', label: 'Scroll' },
  { mode: 'fit', label: 'Fit' },
  { mode: 'wrap', label: 'Wrap' },
];

function exactFitFontSize(width, cols) {
  return width / (cols * charWidthPerFontPixel);
}

export function fitFontSize(width, cols) {
  if (!width || !cols) return normalFontSize;
  const size = Math.floor(exactFitFontSize(width, cols) * 10) / 10;
  return Math.max(smallestReadableFontSize, Math.min(largestFontSize, size));
}

export function fitsWhenReadable(width, cols) {
  return !width || !cols || exactFitFontSize(width, cols) >= smallestReadableFontSize;
}

export function defaultScreenMode(width, cols) {
  if (!width || !cols || exactFitFontSize(width, cols) >= normalFontSize) return 'scroll';
  const smallest = width < widerThanAPhone ? smallestReadableFontSize : smallestComfortableFontSize;
  return exactFitFontSize(width, cols) >= smallest ? 'fit' : 'wrap';
}

export function screenModeHint(mode, width, cols) {
  if (mode === 'fit' && !fitsWhenReadable(width, cols)) {
    return 'Too wide to fit at a size that a person can read. Scroll sideways, or use Wrap.';
  }
  return '';
}

const ruleLine = /^[\s─━═╌┄┈╭╮╰╯┌┐└┘├┤┬┴┼_=-]{12,}$/;
const boxEnd = /\s*[│┃|]?\s*$/;

export function isRule(line) {
  const text = line.map((part) => part.text).join('');
  return Boolean(text.trim()) && ruleLine.test(text);
}

export function withoutBoxEnd(line) {
  const kept = line.slice();
  const startsInABox = /^\s*[│┃|]/.test(line.map((part) => part.text).join(''));
  while (kept.length) {
    const last = kept[kept.length - 1];
    const text = startsInABox ? last.text.replace(boxEnd, '') : last.text.trimEnd();
    if (text === last.text) break;
    kept.pop();
    if (text) {
      kept.push({ ...last, text });
      break;
    }
  }
  return kept;
}

export function transcriptItems(lines) {
  const items = [];
  const seen = new Map();
  for (const line of lines) {
    const last = items[items.length - 1];
    if (line.role === 'tool' && last && last.role === 'tool') {
      last.steps.push(line.text);
      continue;
    }
    const name = line.role + ':' + line.text.slice(0, 80);
    seen.set(name, (seen.get(name) || 0) + 1);
    const key = name + '#' + seen.get(name);
    items.push(line.role === 'tool' ? { key, role: 'tool', steps: [line.text] } : { key, role: line.role, text: line.text });
  }
  return items;
}

const statusWords = { attention: 'needs you' };

export function statusWord(status) {
  return statusWords[status] || status;
}

export function metaLine(session) {
  return [session.tool, session.model, session.folder || session.cwd].filter(Boolean).join(' · ');
}

export function clockWithSeconds(at) {
  return at ? new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }) : '';
}
