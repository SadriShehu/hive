import { readSecret, secretHeaders } from './secret.js';

const firstDelay = 1000;
const longestDelay = 30000;
const silenceLimit = 45000;
const unpairedStatus = 401;

export function reconnectDelay(attempt) {
  const doubled = firstDelay * 2 ** Math.max(0, attempt);
  return Math.min(longestDelay, doubled);
}

function parse(text) {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

export function createEventParser(onEvent) {
  let rest = '';
  let name = '';
  let data = [];
  const takeLine = (line) => {
    if (line === '') {
      if (data.length) onEvent(name || 'message', data.join('\n'));
      name = '';
      data = [];
      return;
    }
    if (line.startsWith(':')) return;
    const colon = line.indexOf(':');
    const field = colon < 0 ? line : line.slice(0, colon);
    const value = colon < 0 ? '' : line.slice(colon + 1).replace(/^ /, '');
    if (field === 'event') name = value;
    if (field === 'data') data.push(value);
  };
  return (chunk) => {
    const lines = (rest + chunk).split(/\r\n|\n|\r/);
    rest = lines.pop();
    lines.forEach(takeLine);
  };
}

export function connectWithFetch(url, { onOpen, onEvent, onClose }, { secret = readSecret, fetchFn = (...args) => fetch(...args) } = {}) {
  const abort = new AbortController();
  let closed = false;
  let silence = null;
  const finish = (status) => {
    if (closed) return;
    closed = true;
    clearTimeout(silence);
    abort.abort();
    onClose({ status });
  };
  const heard = () => {
    clearTimeout(silence);
    silence = setTimeout(() => finish(0), silenceLimit);
  };
  const read = async () => {
    const response = await fetchFn(url, {
      headers: { Accept: 'text/event-stream', ...secretHeaders(secret()) },
      credentials: 'same-origin',
      cache: 'no-store',
      signal: abort.signal,
    });
    if (!response.ok || !response.body) {
      finish(response.status);
      return;
    }
    if (closed) return;
    onOpen();
    heard();
    const feed = createEventParser(onEvent);
    const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    for (;;) {
      const { value, done } = await reader.read();
      if (done || closed) break;
      heard();
      feed(value);
    }
    finish(0);
  };
  read().catch(() => finish(0));
  return {
    close() {
      closed = true;
      clearTimeout(silence);
      abort.abort();
    },
  };
}

export function createStream({
  url,
  handlers,
  onStatus = () => {},
  onUnpaired = () => {},
  connect = connectWithFetch,
  setTimer = (run, delay) => setTimeout(run, delay),
  clearTimer = (timer) => clearTimeout(timer),
}) {
  let source = null;
  let timer = null;
  let attempt = 0;
  let wanted = false;

  function close() {
    if (source) source.close();
    source = null;
  }

  function cancelTimer() {
    if (timer !== null) clearTimer(timer);
    timer = null;
  }

  function stop() {
    wanted = false;
    cancelTimer();
    close();
  }

  function open() {
    cancelTimer();
    if (!wanted || source) return;
    onStatus('connecting');
    const mine = connect(url, {
      onOpen: () => {
        if (source !== mine) return;
        attempt = 0;
        onStatus('live');
      },
      onEvent: (name, text) => {
        if (source !== mine || !handlers[name]) return;
        const data = parse(text);
        if (data !== undefined) handlers[name](data);
      },
      onClose: ({ status }) => {
        if (source !== mine) return;
        source = null;
        if (status === unpairedStatus) {
          stop();
          onUnpaired();
          return;
        }
        onStatus('down');
        timer = setTimer(open, reconnectDelay(attempt));
        attempt += 1;
      },
    });
    source = mine;
  }

  function start() {
    stop();
    wanted = true;
    attempt = 0;
    open();
  }

  return { start, stop };
}
