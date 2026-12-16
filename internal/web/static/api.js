import { readSecret, forgetSecret, secretHeaders } from './secret.js';

export const apiVersion = 2;
export const answerLimit = 30000;

export class ApiError extends Error {
  constructor(status, code, message, data) {
    super(message);
    this.status = status;
    this.code = code;
    this.data = data || {};
  }
}

function query(params) {
  const present = Object.entries(params).filter(([, value]) => value !== undefined && value !== '');
  return new URLSearchParams(present).toString();
}

export function paneEventsUrl(id) {
  return '/api/pane/events?' + query({ id });
}

export const eventsUrl = '/api/events';

const lookBeforeANewTry = {
  send: 'The message can have arrived. Look at the screen or the transcript before you send it again.',
  keys: 'The key can have arrived. Look at the screen before you press it again.',
  stop: 'The agent can have stopped. Look at its status before you try again.',
  reopen: 'The session can be open again. Look at the tree before you try again.',
  say: 'The message can have arrived. Look at the channel before you send it again.',
};

export function failureText(failure, action) {
  return failure.mayHaveArrived ? failure.message + ' ' + lookBeforeANewTry[action] : failure.message;
}

function lostAnswer(code, message, method) {
  const failure = new ApiError(0, code, message);
  failure.mayHaveArrived = method !== 'GET';
  return failure;
}

async function bodyOf(response) {
  try {
    return await response.json();
  } catch (failure) {
    if (response.ok && !(failure instanceof SyntaxError)) throw failure;
    return {};
  }
}

export function createApi({
  fetchFn = (...args) => fetch(...args),
  onUnpaired = () => {},
  secret = readSecret,
  forget = forgetSecret,
  limit = answerLimit,
} = {}) {
  async function exchange(method, path, body, signal) {
    const hasBody = body !== undefined;
    try {
      const response = await fetchFn(path, {
        method,
        signal,
        credentials: 'same-origin',
        headers: { ...secretHeaders(secret()), ...(hasBody ? { 'Content-Type': 'application/json' } : {}) },
        body: hasBody ? JSON.stringify(body) : undefined,
      });
      return { response, data: await bodyOf(response) };
    } catch {
      throw lostAnswer('offline', 'No connection to hive.', method);
    }
  }

  async function answerWithinTheLimit(method, path, body) {
    const abort = new AbortController();
    let timer = null;
    const tooLate = new Promise((unused, refuse) => {
      timer = setTimeout(() => {
        refuse(lostAnswer('no_answer', 'hive did not answer.', method));
        abort.abort();
      }, limit);
    });
    try {
      return await Promise.race([exchange(method, path, body, abort.signal), tooLate]);
    } finally {
      clearTimeout(timer);
    }
  }

  async function call(method, path, body) {
    const { response, data } = await answerWithinTheLimit(method, path, body);
    if (response.ok) return data;
    if (response.status === 401) {
      forget();
      onUnpaired();
    }
    throw new ApiError(response.status, data.code || 'failed', data.error || 'hive answered ' + response.status, data);
  }

  return {
    version: () => call('GET', '/api/version'),
    state: (all) => call('GET', all ? '/api/state?all=1' : '/api/state'),
    session: (id) => call('GET', '/api/session?' + query({ id })),
    task: (team, n) => call('GET', '/api/team/task?' + query({ team, n })),
    pane: (id) => call('GET', '/api/pane?' + query({ id })),
    tail: (id, n) => call('GET', '/api/tail?' + query({ id, n })),
    feed: (team, { n, after } = {}) => call('GET', '/api/team/feed?' + query({ team, n, after })),
    send: (id, text) => call('POST', '/api/send', { id, text }),
    keys: (id, keys, hash, force = false) => call('POST', '/api/keys', { id, keys, hash, force }),
    stop: (id) => call('POST', '/api/stop', { id }),
    reopen: (id) => call('POST', '/api/reopen', { id }),
    say: (team, to, text) => call('POST', '/api/team/say', { team, to, text }),
    read: (team, upTo) => call('POST', '/api/team/read', { team, up_to: upTo }),
    unpair: async () => {
      const answer = await call('POST', '/api/unpair', {});
      forget();
      return answer;
    },
  };
}
