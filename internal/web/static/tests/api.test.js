import { test, equal, truthy } from './harness.js';
import { createApi, paneEventsUrl, answerLimit, failureText } from '../api.js';
import { secretKey, secretHeader } from '../secret.js';

function world(status = 200, body = {}) {
  const seen = { requests: [], forgot: 0, unpaired: 0 };
  seen.api = createApi({
    secret: () => 'abc',
    forget: () => { seen.forgot += 1; },
    onUnpaired: () => { seen.unpaired += 1; },
    fetchFn: async (url, options) => {
      seen.requests.push({ url, method: options.method, headers: options.headers, body: options.body });
      return { ok: status < 300, status, json: async () => body };
    },
  });
  return seen;
}

test('api: each call carries the device secret in the header', async () => {
  const seen = world();
  await seen.api.version();
  await seen.api.send('claude:a/1', 'hi');
  equal(seen.requests.map((request) => request.headers['X-Hive-Device']), ['abc', 'abc']);
  equal(seen.requests[1].headers['Content-Type'], 'application/json');
  equal(seen.requests.some((request) => request.url.includes('abc')), false);
  equal([secretKey, secretHeader], ['hive_device_secret', 'X-Hive-Device']);
});

test('api: IDs are encoded in a query and stay raw in a body', async () => {
  const seen = world();
  await seen.api.pane('claude:a/1');
  await seen.api.keys('claude:a/1', ['Enter'], 'h', false);
  equal(seen.requests[0].url, '/api/pane?id=claude%3Aa%2F1');
  equal(JSON.parse(seen.requests[1].body), { id: 'claude:a/1', keys: ['Enter'], hash: 'h', force: false });
  equal(paneEventsUrl('claude:a/1'), '/api/pane/events?id=claude%3Aa%2F1');
});

test('api: status 401 removes the secret and asks for the pair page', async () => {
  const seen = world(401, { error: 'this device is not paired', code: 'unpaired' });
  const failure = await seen.api.state().catch((error) => error);
  equal([failure.code, failure.message, seen.forgot, seen.unpaired], ['unpaired', 'this device is not paired', 1, 1]);
});

test('api: other errors keep the secret and give the sentence of the server', async () => {
  const seen = world(409, { error: 'the screen changed', code: 'screen_changed', pane: { hash: 'h2' } });
  const failure = await seen.api.keys('a', ['1'], 'h1').catch((error) => error);
  equal([failure.status, failure.code, failure.data.pane.hash, seen.forgot], [409, 'screen_changed', 'h2', 0]);
});

test('api: unpair removes the secret', async () => {
  const seen = world();
  await seen.api.unpair();
  equal(seen.forgot, 1);
});

function after(delay, value) {
  return new Promise((done) => setTimeout(() => done(value), delay));
}

function slowWorld(answer, limit = 20) {
  const seen = { requests: [], signals: [], forgot: 0, unpaired: 0 };
  seen.api = createApi({
    secret: () => 'abc',
    forget: () => { seen.forgot += 1; },
    onUnpaired: () => { seen.unpaired += 1; },
    limit,
    fetchFn: (url, options) => {
      seen.requests.push(url);
      seen.signals.push(options.signal);
      return answer();
    },
  });
  return seen;
}

const never = () => new Promise(() => {});

test('api: the limit for an answer is 30 s', () => {
  equal(answerLimit, 30000);
});

test('api: a call with no answer ends at the limit, stops its request, and does not go out again', async () => {
  const seen = slowWorld(never);
  const began = performance.now();
  const failure = await seen.api.tail('a', 5).catch((error) => error);
  truthy(performance.now() - began < 1000, 'the call did not end at the limit');
  equal([failure.code, failure.message, failure.mayHaveArrived], ['no_answer', 'hive did not answer.', false]);
  equal(seen.signals[0].aborted, true);
  await after(60);
  equal(seen.requests.length, 1);
});

test('api: an answer whose body never ends is no success', async () => {
  const seen = slowWorld(async () => ({ ok: true, status: 200, json: never }));
  const failure = await seen.api.send('a', 'hi').catch((error) => error);
  equal([failure.code, failure.mayHaveArrived], ['no_answer', true]);
});

test('api: an answer whose body breaks off is no success', async () => {
  const seen = slowWorld(async () => ({ ok: true, status: 200, json: async () => { throw new TypeError('network error'); } }));
  const failure = await seen.api.send('a', 'hi').catch((error) => error);
  equal([failure.code, failure.mayHaveArrived], ['offline', true]);
});

test('api: an answer after the limit changes nothing, also if it says unpaired', async () => {
  const seen = slowWorld(() => after(60, { ok: false, status: 401, json: async () => ({ code: 'unpaired' }) }));
  const failure = await seen.api.state().catch((error) => error);
  equal(failure.code, 'no_answer');
  await after(100);
  equal([seen.forgot, seen.unpaired, seen.requests.length], [0, 0, 1]);
});

test('api: an answer before the limit stays whole, and its request is not stopped later', async () => {
  const seen = slowWorld(() => after(10, { ok: true, status: 200, json: async () => ({ at: 7 }) }), 60);
  equal(await seen.api.state(), { at: 7 });
  await after(90);
  equal(seen.signals[0].aborted, false);
});

test('api: only a call that changes something warns that it can have arrived', async () => {
  const seen = slowWorld(never);
  const texts = {};
  for (const [action, run] of Object.entries({
    send: () => seen.api.send('a', 'hi'),
    keys: () => seen.api.keys('a', ['1'], 'h'),
    stop: () => seen.api.stop('a'),
    reopen: () => seen.api.reopen('a'),
    say: () => seen.api.say('t', '', 'hi'),
  })) {
    texts[action] = failureText(await run().catch((error) => error), action);
  }
  Object.values(texts).forEach((text) => {
    truthy(/^hive did not answer\. The .* can (have|be) .*\. Look at /.test(text), text);
    truthy(!/fail/i.test(text), text);
  });
  equal(failureText(await seen.api.feed('t').catch((error) => error), 'say'), 'hive did not answer.');
  const refused = world(409, { error: 'it is not running', code: 'refused' });
  equal(failureText(await refused.api.stop('a').catch((error) => error), 'stop'), 'it is not running');
});
