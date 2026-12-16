import { test, equal } from './harness.js';
import { reconnectDelay, createStream, createEventParser, connectWithFetch } from '../stream.js';

function fakeWorld() {
  const world = { sources: [], timers: [], statuses: [], unpaired: 0, events: [] };
  world.stream = createStream({
    url: '/api/events',
    handlers: { state: (data) => world.events.push(data) },
    onStatus: (status) => world.statuses.push(status),
    onUnpaired: () => { world.unpaired += 1; },
    connect: (url, callbacks) => {
      const source = { url, closed: false, ...callbacks, close() { this.closed = true; } };
      world.sources.push(source);
      return source;
    },
    setTimer: (run, delay) => {
      world.timers.push({ run, delay, cleared: false });
      return world.timers.length - 1;
    },
    clearTimer: (index) => { world.timers[index].cleared = true; },
  });
  world.last = () => world.sources[world.sources.length - 1];
  world.fire = () => world.timers[world.timers.length - 1].run();
  world.drop = () => world.last().onClose({ status: 0 });
  return world;
}

test('stream: the delay starts at 1 s, doubles, and stops at 30 s', () => {
  equal([0, 1, 2, 3, 4, 5, 6, 20].map(reconnectDelay), [1000, 2000, 4000, 8000, 16000, 30000, 30000, 30000]);
});

test('stream: each failure in a row waits longer', () => {
  const world = fakeWorld();
  world.stream.start();
  world.drop();
  world.fire();
  world.drop();
  world.fire();
  world.last().onClose({ status: 409 });
  equal(world.timers.map((timer) => timer.delay), [1000, 2000, 4000]);
  equal(world.unpaired, 0);
});

test('stream: an open connection resets the delay', () => {
  const world = fakeWorld();
  world.stream.start();
  world.drop();
  world.fire();
  world.drop();
  world.fire();
  world.last().onOpen();
  world.drop();
  equal(world.timers[world.timers.length - 1].delay, 1000);
  equal(world.statuses.slice(-3), ['connecting', 'live', 'down']);
});

test('stream: status 401 stops the stream and asks for the pair page, with no new attempt', () => {
  const world = fakeWorld();
  world.stream.start();
  world.last().onClose({ status: 401 });
  equal([world.unpaired, world.timers.length, world.sources.length], [1, 0, 1]);
});

test('stream: stop cancels the wait and opens no new source', () => {
  const world = fakeWorld();
  world.stream.start();
  world.drop();
  world.stream.stop();
  equal(world.timers[0].cleared, true);
  world.fire();
  equal(world.sources.length, 1);
});

test('stream: start again closes the old source and ignores what it still reports', () => {
  const world = fakeWorld();
  world.stream.start();
  const old = world.last();
  world.stream.start();
  equal([world.sources.length, old.closed], [2, true]);
  old.onEvent('state', '{"at":1}');
  old.onClose({ status: 0 });
  equal([world.events.length, world.timers.length], [0, 0]);
});

test('stream: events arrive as parsed JSON; broken JSON and unknown events are ignored', () => {
  const world = fakeWorld();
  world.stream.start();
  world.last().onEvent('state', '{"at":5}');
  world.last().onEvent('state', '{broken');
  world.last().onEvent('other', '{"at":6}');
  equal(world.events, [{ at: 5 }]);
});

function parsed(chunks) {
  const events = [];
  const feed = createEventParser((name, data) => events.push([name, data]));
  chunks.forEach(feed);
  return events;
}

test('events: one event, a comment line and a second event', () => {
  equal(parsed(['event: state\ndata: {"a":1}\n\n: ping\n\nevent: feed\ndata: {"b":2}\n\n']), [['state', '{"a":1}'], ['feed', '{"b":2}']]);
});

test('events: an event cut at any place between chunks is put together', () => {
  const text = 'event: pane\ndata: {"text":"a\\nb"}\n\n';
  for (let cut = 1; cut < text.length; cut += 1) {
    equal(parsed([text.slice(0, cut), text.slice(cut)]), [['pane', '{"text":"a\\nb"}']]);
  }
});

test('events: more than one data line, CRLF line ends, and no event name', () => {
  equal(parsed(['data: one\r\ndata: two\r\n\r\n']), [['message', 'one\ntwo']]);
  equal(parsed(['event: x\n\n']), []);
});

function fakeResponse(status, chunks) {
  const body = new ReadableStream({
    start(controller) {
      chunks.forEach((chunk) => controller.enqueue(new TextEncoder().encode(chunk)));
      controller.close();
    },
  });
  return { ok: status >= 200 && status < 300, status, body };
}

function connected(status, chunks, secret = 'abc') {
  return new Promise((done) => {
    const seen = { opened: 0, events: [], request: null };
    connectWithFetch('/api/events', {
      onOpen: () => { seen.opened += 1; },
      onEvent: (name, data) => seen.events.push([name, data]),
      onClose: ({ status: closedWith }) => done({ ...seen, closedWith }),
    }, {
      secret: () => secret,
      fetchFn: async (url, options) => {
        seen.request = { url, header: options.headers['X-Hive-Device'], credentials: options.credentials };
        return fakeResponse(status, chunks);
      },
    });
  });
}

test('events: the stream request carries the device secret in a header, not in the URL', async () => {
  const seen = await connected(200, ['event: state\ndata: {"at":1}\n\n']);
  equal(seen.request, { url: '/api/events', header: 'abc', credentials: 'same-origin' });
  equal([seen.opened, seen.events, seen.closedWith], [1, [['state', '{"at":1}']], 0]);
});

test('events: a refused stream reports its status and never opens', async () => {
  const seen = await connected(401, []);
  equal([seen.opened, seen.closedWith], [0, 401]);
});
