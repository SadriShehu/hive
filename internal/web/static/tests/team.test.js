import { test, equal } from './harness.js';
import {
  parseSay, addressed, reachableRoles, mergeMessages, lastId, visibleMessages, boardRows, boardCount, memberRows, addressOf, sayState, firstLine, readTarget,
} from '../teamlogic.js';

const roles = ['lead', 'server', 'frontend'];

test('team: text goes to everyone, and @role at the start goes to one member', () => {
  equal(parseSay('  hello all ', roles), { to: 'all', text: 'hello all' });
  equal(parseSay('@server check the keys\nplease', roles), { to: 'server', text: 'check the keys\nplease' });
});

test('team: an unknown role, or @role with no text, stays a message to everyone', () => {
  equal(parseSay('@nobody hello', roles), { to: 'all', text: '@nobody hello' });
  equal(parseSay('@server', roles), { to: 'all', text: '@server' });
  equal(parseSay('thanks @server', roles).to, 'all');
});

test('team: the member picked beside the box gets the message, and @role in the text wins', () => {
  equal(addressed('check the keys', roles, 'server'), { to: 'server', text: 'check the keys' });
  equal(addressed('check the keys', roles, 'all'), { to: 'all', text: 'check the keys' });
  equal(addressed('@lead check the keys', roles, 'server'), { to: 'lead', text: 'check the keys' });
  equal(addressed('hello', roles, 'gone'), { to: 'all', text: 'hello' });
  equal(reachableRoles({ members: [{ role: 'lead' }, { role: 'server', left: true }] }), ['lead']);
});

test('team: new messages are added one time, in the order of their IDs', () => {
  const merged = mergeMessages([{ id: 1, body: 'a' }, { id: 3, body: 'c' }], [{ id: 3, body: 'c2' }, { id: 2, body: 'b' }]);
  equal(merged.map((message) => message.id + message.body), ['1a', '2b', '3c2']);
  equal([lastId(merged), lastId([])], [3, 0]);
});

test('team: the posts of hive can be hidden', () => {
  const messages = [{ id: 1, from: 'hive' }, { id: 2, from: 'lead' }];
  equal(visibleMessages(messages, true).map((message) => message.id), [2]);
  equal(visibleMessages(messages, false).length, 2);
});

test('team: the board lists claimed, blocked and open tasks before done ones', () => {
  const tasks = [{ n: 1, status: 'done' }, { n: 2, status: 'open' }, { n: 3, status: 'blocked' }, { n: 4, status: 'claimed' }, { n: 5, status: 'open' }];
  equal(boardRows(tasks).map((task) => task.n), [4, 3, 2, 5, 1]);
  equal(tasks[0].n, 1);
  equal(boardCount(tasks), '1 of 5 done');
});

test('team: a member shows the state of its session and the task it holds', () => {
  const team = {
    members: [{ role: 'server', tool: 'claude', session_id: 's1' }, { role: 'lead', tool: 'claude', session_id: 'gone', left: true }],
    tasks: [{ n: 4, title: 'handlers', owner: 'server', status: 'claimed' }],
  };
  const rows = memberRows(team, [{ id: 's1', live: true, status: 'working' }]);
  equal(rows.map((row) => [row.role, row.status, row.held, row.sessionId, row.left]), [['server', 'working', '#4 handlers', 's1', false], ['lead', 'exited', '', '', true]]);
});

test('team: the address line and the first line of the goal', () => {
  equal(addressOf({ from: 'lead', to: '' }), 'lead');
  equal(addressOf({ from: 'you', to: 'server' }), 'you → server');
  equal(firstLine('one\ntwo'), 'one');
  equal(firstLine(undefined), '');
});

test('team: no message to a done team or with no connection', () => {
  equal(sayState({ status: 'done' }, true, false), { enabled: false, hint: 'This team is done.' });
  equal(sayState({ status: 'active' }, false, false).enabled, false);
  equal(sayState({ status: 'active' }, true, true).enabled, false);
  equal(sayState({ status: 'active' }, true, false).enabled, true);
});

test('team: the channel is marked read only while it is open, visible and connected', () => {
  const reading = { messages: [{ id: 4 }, { id: 9 }], channelOpen: true, visible: true, online: true, markedUpTo: 4 };
  equal(readTarget(reading), 9);
  equal(readTarget({ ...reading, markedUpTo: 9 }), 0);
  equal(readTarget({ ...reading, channelOpen: false }), 0);
  equal(readTarget({ ...reading, visible: false }), 0);
  equal(readTarget({ ...reading, online: false }), 0);
  equal(readTarget({ ...reading, messages: null }), 0);
});
