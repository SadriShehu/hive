export const keyBar = [
  { label: 'Enter', key: 'Enter' },
  { label: 'Esc', key: 'Escape' },
  { label: '↑', key: 'Up' },
  { label: '↓', key: 'Down' },
  { label: '←', key: 'Left' },
  { label: '→', key: 'Right' },
  { label: '1', key: '1' },
  { label: '2', key: '2' },
  { label: '3', key: '3' },
  { label: '4', key: '4' },
  { label: 'y', key: 'y' },
  { label: 'n', key: 'n' },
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
  return fitsWhenReadable(width, cols) ? 'fit' : 'wrap';
}

export function screenModeHint(mode, width, cols) {
  if (mode === 'fit' && !fitsWhenReadable(width, cols)) {
    return 'Too wide to fit at a size that a person can read. Scroll sideways, or use Wrap.';
  }
  return '';
}

export function metaLine(session) {
  return [session.tool, session.model, session.folder || session.cwd].filter(Boolean).join(' · ');
}

export function clockWithSeconds(at) {
  return at ? new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }) : '';
}
