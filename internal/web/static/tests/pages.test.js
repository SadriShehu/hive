import { test, equal, truthy } from './harness.js';
import { html, render } from '../lib.js';
import { ApiError, createApi } from '../api.js';
import { createBus } from '../store.js';
import { SessionView } from '../session.js';
import { TeamView } from '../team.js';
import { ListView } from '../tree.js';

const allowed = { ok: true, reason: '' };

function liveSession(more = {}) {
  return {
    id: 'claude:a/1', short_id: 'a1', tool: 'claude', kind: 'interactive', status: 'attention', status_at: 1, live: true, has_pane: true,
    title: 'Fix it', cwd: '/w/x', folder: 'x',
    actions: { send: { ...allowed, reopens: false }, keys: allowed, stop: allowed, reopen: { ok: false, reason: 'it is still running' } },
    ...more,
  };
}

function pane(hash, text = 'Do you want to run it?\n 1. Yes') {
  return { id: 'claude:a/1', text, hash, cols: 40, rows: 2, at: 1 };
}

function settle() {
  return new Promise((done) => setTimeout(done, 30));
}

function fakeApi(answers = {}) {
  const calls = [];
  const api = { calls };
  for (const name of ['state', 'session', 'task', 'tail', 'feed', 'send', 'keys', 'stop', 'reopen', 'say', 'read']) {
    api[name] = async (...args) => {
      calls.push([name, ...args]);
      const answer = answers[name];
      return typeof answer === 'function' ? answer(...args) : answer || {};
    };
  }
  api.named = (name) => calls.filter((call) => call[0] === name).map((call) => call.slice(1));
  return api;
}

function mount(view, { sessions = [], teams = [], route, list, api = fakeApi(), online = true, phone = false, drafts = new Map() }) {
  const box = document.createElement('div');
  box.className = phone ? 'test-mount test-phone' : 'test-mount';
  document.body.append(box);
  const streams = [];
  const context = {
    api,
    bus: createBus(),
    online,
    drafts,
    createStream: (options) => {
      const stream = { options, started: 0, stopped: 0, start() { this.started += 1; }, stop() { this.stopped += 1; } };
      streams.push(stream);
      return stream;
    },
  };
  const state = { route, list, sessions, teams, counts: { attention: 0, working: 0, idle: 0 }, connection: online ? 'live' : 'down' };
  render(html`<${view} context=${context} state=${state} />`, box);
  const button = (label) => [...box.querySelectorAll('button')].find((item) => item.textContent.trim() === label);
  const click = async (label) => {
    truthy(button(label), 'no button ' + label);
    button(label).click();
    await settle();
  };
  const type = async (text) => {
    const field = box.querySelector('textarea');
    field.value = text;
    field.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
  };
  const close = () => {
    render(null, box);
    box.remove();
  };
  return { box, api, streams, context, button, click, type, close };
}

async function openSession(options = {}) {
  const page = mount(SessionView, { sessions: [liveSession(options.session)], route: { view: 'session', id: 'claude:a/1' }, ...options });
  await settle();
  return page;
}

test('page: the key bar is off until a snapshot is on the screen, then a key carries its hash', async () => {
  const page = await openSession();
  equal(page.button('1').disabled, true);
  equal(page.streams[0].options.url, '/api/pane/events?id=claude%3Aa%2F1');
  page.streams[0].options.handlers.pane(pane('h1'));
  await settle();
  await page.click('1');
  equal(page.api.named('keys'), [['claude:a/1', ['1'], 'h1', false]]);
  page.close();
  equal(page.streams[0].stopped > 0, true);
});

test('page: a changed screen sends nothing more until the user taps "anyway", which sets force', async () => {
  let calls = 0;
  const api = fakeApi({
    keys: () => {
      calls += 1;
      if (calls === 1) throw new ApiError(409, 'screen_changed', 'the screen changed', { pane: pane('h2', 'New question?') });
      return { pane: pane('h3') };
    },
  });
  const page = await openSession({ api });
  page.streams[0].options.handlers.pane(pane('h1'));
  await settle();
  await page.click('2');
  equal(api.named('keys').length, 1);
  truthy(page.box.textContent.includes('New question?'), 'the new snapshot is not on the screen');
  await page.click('Send 2 anyway');
  equal(api.named('keys')[1], ['claude:a/1', ['2'], 'h2', true]);
  page.close();
});

test('page: Ctrl+C and Stop go out only after the confirm', async () => {
  const page = await openSession();
  page.streams[0].options.handlers.pane(pane('h1'));
  await settle();
  await page.click('Ctrl+C');
  equal(page.api.named('keys'), []);
  await page.click('Cancel');
  equal(page.api.named('keys'), []);
  await page.click('Ctrl+C');
  await page.click('Send Ctrl+C');
  equal(page.api.named('keys'), [['claude:a/1', ['C-c'], 'h1', false]]);
  await page.click('Stop');
  equal(page.api.named('stop'), []);
  const confirm = [...page.box.querySelectorAll('.confirm button')].find((item) => item.textContent.trim() === 'Stop');
  confirm.click();
  await settle();
  equal(page.api.named('stop'), [['claude:a/1']]);
  page.close();
});

test('page: a message goes out one time, and a failed message is not sent again', async () => {
  let fail = true;
  const api = fakeApi({
    send: () => {
      if (fail) throw new ApiError(409, 'refused', 'its pane is gone');
      return { result: 'sent', id: 'claude:a/1' };
    },
  });
  const page = await openSession({ api });
  equal(page.button('Send').disabled, true);
  await page.type('run the tests\nagain');
  await page.click('Send');
  await settle();
  equal(api.named('send'), [['claude:a/1', 'run the tests\nagain']]);
  equal(page.box.querySelector('textarea').value, 'run the tests\nagain');
  equal(page.box.querySelector('.notice').textContent, 'its pane is gone');
  fail = false;
  await page.click('Send');
  equal(api.named('send').length, 2);
  equal(page.box.querySelector('textarea').value, '');
  page.close();
});

test('page: with no connection, Send, the key bar and Stop are off', async () => {
  const page = await openSession({ online: false });
  page.streams[0].options.handlers.pane(pane('h1'));
  await settle();
  await page.type('hello');
  equal([page.button('Send').disabled, page.button('Enter').disabled, page.button('Stop').disabled], [true, true, true]);
  page.close();
});

test('page: the server refusal is shown and the control is off', async () => {
  const refused = { ok: false, reason: 'a headless run takes no input' };
  const page = await openSession({ session: { has_pane: false, kind: 'headless', actions: { send: { ...refused, reopens: false }, keys: refused, stop: allowed, reopen: refused } } });
  equal(page.box.querySelector('textarea').disabled, true);
  truthy(page.box.textContent.includes('a headless run takes no input'), 'no reason text');
  equal(page.streams.length, 0);
  equal(page.api.named('tail'), [['claude:a/1', 200]]);
  page.close();
});

test('page: text of an agent never becomes markup', async () => {
  const hostile = '<img src=x onerror=alert(1)><script>alert(2)</script>';
  const api = fakeApi({ tail: { lines: [{ role: 'assistant', text: hostile }] } });
  const page = await openSession({ api, session: { title: hostile, status: 'idle' } });
  equal(page.box.querySelectorAll('img, script').length, 0);
  await page.click('Screen');
  page.streams[0].options.handlers.pane(pane('h1', '\u001b[31m' + hostile));
  await settle();
  equal(page.box.querySelectorAll('img, script').length, 0);
  truthy(page.box.querySelector('.screen').textContent.includes(hostile), 'the text is not on the screen');
  page.close();
});

function someTeam(more = {}) {
  return {
    id: 't_1', name: 'web', goal: 'Goal line', status: 'active', paused: false, unread: 1,
    members: [{ role: 'server', tool: 'claude', session_id: 'claude:s' }, { role: 'lead', tool: 'claude', session_id: 'claude:l' }],
    tasks: [], ...more,
  };
}

async function openTeam(options = {}) {
  const feed = { messages: [{ id: 7, from: 'lead', to: '', body: '<b>ready</b>', kind: 'post', at: 1 }], waiting: { 7: ['server'] } };
  const api = fakeApi({ feed, say: { result: 'server: sent' }, ...options.answers });
  const page = mount(TeamView, { teams: [someTeam(options.team)], route: { view: 'team', id: 't_1' }, api, ...options });
  await settle();
  return page;
}

test('page: the open channel is marked read up to its last message', async () => {
  const page = await openTeam();
  equal(page.api.named('feed')[0], ['t_1', { n: 100 }]);
  equal(page.api.named('read'), [['t_1', 7]]);
  equal(page.box.querySelectorAll('b').length, 0);
  truthy(page.box.textContent.includes('waits for server'), 'no waiting line');
  page.context.bus.emit('feed', { team: 't_1', messages: [{ id: 9, from: 'server', to: '', body: 'done', kind: 'post', at: 2 }] });
  await settle();
  equal(page.api.named('read'), [['t_1', 7], ['t_1', 9]]);
  page.context.bus.emit('feed', { team: 'other', messages: [{ id: 50, from: 'x', to: '', body: 'not here', kind: 'post', at: 3 }] });
  await settle();
  equal(page.box.textContent.includes('not here'), false);
  page.close();
});

test('page: a message to the team goes to everyone, and @role goes to one member', async () => {
  const page = await openTeam();
  await page.type('hello all');
  await page.click('Send');
  await page.type('@server check the keys');
  await page.click('Send');
  equal(page.api.named('say'), [['t_1', 'all', 'hello all'], ['t_1', 'server', 'check the keys']]);
  page.close();
});

test('page: a done team and a lost connection take no message', async () => {
  const done = await openTeam({ team: { status: 'done' } });
  equal(done.box.querySelector('textarea').disabled, true);
  done.close();
  const offline = await openTeam({ online: false });
  await offline.type('hello');
  equal(offline.button('Send').disabled, true);
  equal(offline.api.named('read'), []);
  offline.close();
});

test('page: the Teams tab also lists a team that sits under a session', async () => {
  const sessions = [liveSession({ id: 'maker', status: 'idle' })];
  const page = mount(ListView, { sessions, teams: [someTeam({ parent_id: 'maker' })], route: { view: 'teams', id: '' } });
  await settle();
  equal([...page.box.querySelectorAll('.row-team .row-title')].map((item) => item.textContent), ['web']);
  page.close();
});

test('page: a pane of 349 columns on a screen of 390 px opens in Wrap, at the bottom left, with no sideways scroll', async () => {
  const wide = Array.from({ length: 60 }, (unused, row) => 'row ' + row + ' ' + 'x'.repeat(340)).join('\n') + '\n> Do you want to proceed?';
  const page = await openSession({ phone: true });
  page.streams[0].options.handlers.pane({ ...pane('h1', wide), cols: 349, rows: 61 });
  await settle();
  const box = page.box.querySelector('.screen-box');
  const current = () => page.box.querySelector('.screen-modes .is-current').textContent.trim();
  equal(page.box.getBoundingClientRect().width, 390);
  equal(current(), 'Wrap');
  equal(box.scrollWidth <= box.clientWidth, true);
  equal(box.scrollHeight > box.clientHeight, true);
  equal([Math.abs(box.scrollTop + box.clientHeight - box.scrollHeight) < 2, box.scrollLeft], [true, 0]);
  await page.click('Scroll');
  equal(current(), 'Scroll');
  equal(box.scrollWidth > 2000, true);
  equal([Math.abs(box.scrollTop + box.clientHeight - box.scrollHeight) < 2, box.scrollLeft], [true, 0]);
  await page.click('Fit');
  equal(page.box.querySelector('.screen').style.fontSize, '7px');
  truthy(page.box.textContent.includes('Too wide to fit'), 'no hint for Fit');
  equal(page.box.querySelectorAll('.screen img, .screen script').length, 0);
  page.close();
});

test('page: a session outside the recent view is loaded by its ID, not with the whole history', async () => {
  const api = fakeApi({ session: liveSession({ status: 'exited', live: false, has_pane: false, title: 'Old one' }) });
  const page = mount(SessionView, { sessions: [], route: { view: 'session', id: 'claude:a/1' }, api });
  await settle();
  equal([api.named('session'), api.named('state')], [[['claude:a/1']], []]);
  truthy(page.box.textContent.includes('Old one'), 'the session is not on the page');
  page.close();
});

test('page: the board loads the full text of a task only when the user opens it', async () => {
  const tasks = [
    { n: 1, title: 'Short', body: 'one line', status: 'open', owner: 'lead', after: [], note: '' },
    { n: 2, title: 'Long', body: 'first line', body_more: true, status: 'open', owner: 'lead', after: [], note: '' },
  ];
  const page = await openTeam({ team: { tasks }, answers: { task: { n: 2, body: 'first line\nsecond <b>line</b>' } } });
  await page.click('Board');
  equal(page.api.named('task'), []);
  const more = () => [...page.box.querySelectorAll('.task-more')];
  equal(more().length, 2);
  more()[0].click();
  await settle();
  equal(page.api.named('task'), []);
  more()[1].click();
  await settle();
  equal(page.api.named('task'), [['t_1', 2]]);
  truthy(page.box.textContent.includes('second <b>line</b>'), 'the full text is not on the page');
  equal(page.box.querySelectorAll('.task-body b').length, 0);
  page.close();
});

function silentApi({ lateAfter = 0, late = {} } = {}) {
  const requests = [];
  const api = createApi({
    secret: () => 'abc',
    limit: 40,
    fetchFn: (url, options) => {
      requests.push(options.method + ' ' + url);
      if (options.method === 'GET') return Promise.resolve({ ok: true, status: 200, json: async () => ({ lines: [], messages: [], waiting: {} }) });
      if (!lateAfter) return new Promise(() => {});
      return new Promise((done) => setTimeout(() => done({ ok: true, status: 200, json: async () => late }), lateAfter));
    },
  });
  api.changes = () => requests.filter((request) => request.startsWith('POST') && !request.endsWith('/api/team/read'));
  api.reads = () => requests.filter((request) => request.endsWith('/api/team/read'));
  return api;
}

const pastTheLimit = () => new Promise((done) => setTimeout(done, 150));

test('page: a message with no answer stays in the box, goes out 1 time, and the page says that it can have arrived', async () => {
  const api = silentApi({ lateAfter: 90, late: { result: 'sent', id: 'claude:other' } });
  const before = location.hash;
  const page = await openSession({ api });
  await page.type('run the tests');
  await page.click('Send');
  equal(page.button('Send').disabled, true);
  await pastTheLimit();
  equal(page.box.querySelector('textarea').value, 'run the tests');
  equal(page.box.querySelector('.notice').textContent,
    'hive did not answer. The message can have arrived. Look at the screen or the transcript before you send it again.');
  equal([page.box.querySelectorAll('.said').length, location.hash], [0, before]);
  equal(page.button('Send').disabled, false);
  equal(api.changes(), ['POST /api/send']);
  page.close();
});

test('page: a key with no answer goes out 1 time, and a late answer changes nothing on the screen', async () => {
  const api = silentApi({ lateAfter: 90, late: { pane: pane('h9', 'a late screen') } });
  const page = await openSession({ api });
  page.streams[0].options.handlers.pane(pane('h1'));
  await settle();
  await page.click('1');
  await pastTheLimit();
  equal(api.changes(), ['POST /api/keys']);
  truthy(page.box.textContent.includes('The key can have arrived. Look at the screen'), 'no warning');
  equal([page.box.textContent.includes('a late screen'), page.box.textContent.includes('pressed 1')], [false, false]);
  page.close();
});

test('page: stop and reopen with no answer go out 1 time and say what can have happened', async () => {
  const stopping = silentApi();
  const page = await openSession({ api: stopping });
  await page.click('Stop');
  page.box.querySelector('.confirm .danger').click();
  await pastTheLimit();
  equal(stopping.changes(), ['POST /api/stop']);
  truthy(page.box.textContent.includes('The agent can have stopped.'), 'no warning for stop');
  page.close();
  const opening = silentApi();
  const ended = await openSession({
    api: opening,
    sessions: [liveSession({ status: 'exited', live: false, has_pane: false, actions: { send: { ...allowed, reopens: true }, keys: allowed, stop: { ok: false, reason: '' }, reopen: allowed } })],
  });
  await ended.click('Reopen');
  await pastTheLimit();
  equal(opening.changes(), ['POST /api/reopen']);
  truthy(ended.box.textContent.includes('The session can be open again.'), 'no warning for reopen');
  ended.close();
});

test('page: a team message with no answer stays in the box, and neither it nor the read mark goes out again', async () => {
  const api = silentApi();
  const page = await openTeam({ api });
  page.context.bus.emit('feed', { team: 't_1', messages: [{ id: 8, from: 'lead', to: '', body: 'new', kind: 'post', at: 2 }] });
  await pastTheLimit();
  await page.type('@server look');
  await page.click('Send');
  await pastTheLimit();
  await page.click('Board');
  await page.click('Channel');
  equal(page.box.querySelector('textarea').value, '@server look');
  truthy(page.box.textContent.includes('The message can have arrived. Look at the channel'), 'no warning');
  equal([api.changes(), api.reads()], [['POST /api/team/say'], ['POST /api/team/read']]);
  page.close();
});

const question = 'Do you want to proceed?\n❯ 1. Yes\n  2. Yes, and ask no more\n  3. No (esc)';

test('page: the answers on the screen are buttons, and one tap sends the key with the hash of that screen', async () => {
  const page = await openSession({ phone: true });
  const choices = () => [...page.box.querySelectorAll('.choice')];
  page.streams[0].options.handlers.pane(pane('h1', question));
  await settle();
  equal(choices().map((item) => item.querySelector('.choice-label').textContent), ['Yes', 'Yes, and ask no more', 'No (esc)']);
  equal(choices().every((item) => item.getBoundingClientRect().height >= 44), true);
  choices()[1].click();
  await settle();
  equal(page.api.named('keys'), [['claude:a/1', ['2'], 'h1', false]]);
  page.close();
});

test('page: an answer to a screen that changed is not sent again until the user says so', async () => {
  const api = fakeApi({ keys: () => { throw new ApiError(409, 'screen_changed', 'the screen changed', { pane: pane('h2', question.replace('proceed', 'delete it all')) }); } });
  const page = await openSession({ api });
  page.streams[0].options.handlers.pane(pane('h1', question));
  await settle();
  page.box.querySelector('.choice').click();
  await settle();
  equal([api.named('keys').length, page.box.querySelectorAll('.choice').length], [1, 0]);
  truthy(page.button('Send 1 anyway'), 'no question before the key goes out');
  page.close();
});

test('page: no answer buttons for a session that does not wait', async () => {
  const page = await openSession({ session: { status: 'working' } });
  await page.click('Screen');
  page.streams[0].options.handlers.pane(pane('h1', question));
  await settle();
  equal(page.box.querySelectorAll('.choice').length, 0);
  page.close();
});

test('page: the transcript opens at its end, shows Markdown, and folds tool calls', async () => {
  const lines = Array.from({ length: 40 }, (unused, n) => ({ role: 'assistant', text: 'reply **' + n + '**' }));
  lines.push({ role: 'tool', text: 'Read: a' }, { role: 'tool', text: 'Bash: b' });
  const page = await openSession({ phone: true, api: fakeApi({ tail: { lines } }), session: { status: 'idle' } });
  const box = page.box.querySelector('.follow-box');
  equal(box.scrollHeight > box.clientHeight, true);
  equal(Math.abs(box.scrollTop + box.clientHeight - box.scrollHeight) < 2, true);
  equal(page.box.querySelectorAll('.transcript strong').length, 40);
  equal(page.box.querySelector('.steps summary').textContent, '2 stepsBash: b');
  box.scrollTop = 0;
  await settle();
  await settle();
  equal(page.box.querySelectorAll('.to-end').length, 1);
  page.box.querySelector('.to-end').click();
  await settle();
  equal(Math.abs(box.scrollTop + box.clientHeight - box.scrollHeight) < 2, true);
  page.close();
});

test('page: a session that waits says so on the transcript, and one tap opens the screen', async () => {
  const page = await openSession({ api: fakeApi({ tail: { lines: [] } }) });
  await page.click('Transcript');
  page.box.querySelector('.ask').click();
  await settle();
  equal(page.box.querySelector('.tab.is-current').textContent, 'Screen');
  page.close();
});

test('page: a text that was not sent is there again when the user comes back', async () => {
  const drafts = new Map();
  const first = await openSession({ drafts });
  await first.type('half a thought');
  first.close();
  const second = await openSession({ drafts });
  equal(second.box.querySelector('textarea').value, 'half a thought');
  await second.click('Send');
  second.close();
  equal(drafts.size, 0);
});

test('page: the message box grows with its text, and Ctrl+Enter sends', async () => {
  const page = await openSession({ phone: true });
  const field = page.box.querySelector('textarea');
  const low = field.offsetHeight;
  await page.type('one\ntwo\nthree');
  equal([low, field.offsetHeight > low], [44, true]);
  field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
  await settle();
  equal(page.api.named('send'), []);
  field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, bubbles: true }));
  await settle();
  equal(page.api.named('send'), [['claude:a/1', 'one\ntwo\nthree']]);
  equal(field.offsetHeight, 44);
  page.close();
});

test('page: the member picked beside the box gets the team message', async () => {
  const page = await openTeam();
  const to = page.box.querySelector('select');
  equal([...to.options].map((item) => item.value), ['all', 'server', 'lead']);
  to.value = 'lead';
  to.dispatchEvent(new Event('change', { bubbles: true }));
  await settle();
  await page.type('look at the board');
  await page.click('Send');
  equal(page.api.named('say'), [['t_1', 'lead', 'look at the board']]);
  page.close();
});

test('page: the list stays on Teams while a team is open, and Back goes there', async () => {
  const route = { view: 'team', id: 't_1' };
  const list = mount(ListView, { sessions: [liveSession()], teams: [someTeam()], route, list: 'teams' });
  await settle();
  equal([...list.box.querySelectorAll('.row-title')].map((item) => item.textContent), ['web']);
  list.close();
  const team = await openTeam({ list: 'teams' });
  equal(team.box.querySelector('.back').getAttribute('href'), '#/teams');
  team.close();
});

test('page: the menu opens, and closes on a choice, on Escape and on a tap beside it', async () => {
  const page = await openSession();
  const more = page.box.querySelector('[aria-label="More"]');
  const open = () => page.box.querySelectorAll('.menu-list').length;
  const closers = [
    () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })),
    () => document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })),
    () => page.button('Copy ID').click(),
  ];
  for (const close of closers) {
    more.click();
    await settle();
    equal(open(), 1);
    close();
    await settle();
    equal(open(), 0);
  }
  page.close();
});
