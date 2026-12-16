import { test, equal } from './harness.js';
import {
  needsYou, mergeHistory, buildTree, filterTree, flatten, toggled, isCollapsed, sessionTitle,
  teamStatus, teamProgress, age, pageTitle, alertText, sessionKey, teamKey, teamNodes,
} from '../treelogic.js';

function session(id, more = {}) {
  return { id, short_id: id, tool: 'claude', kind: 'interactive', status: 'idle', status_at: 0, live: true, title: id, cwd: '/work/' + id, ...more };
}

function team(id, more = {}) {
  return { id, name: id, goal: '', status: 'active', members: [], tasks: [], ...more };
}

const keys = (rows) => rows.map((row) => row.depth + ':' + row.node.key);

test('tree: needs you holds live sessions that wait, oldest wait first', () => {
  const sessions = [
    session('new', { status: 'attention', status_at: 300 }),
    session('idle'),
    session('old', { status: 'attention', status_at: 100 }),
    session('ended', { status: 'attention', status_at: 50, live: false }),
    session('sub', { status: 'attention', status_at: 200, kind: 'internal' }),
  ];
  equal(needsYou(sessions).map((item) => item.id), ['old', 'sub', 'new']);
  equal(sessions[0].id, 'new');
});

test('tree: children sit under their parent, and an absent parent gives a root', () => {
  const roots = buildTree([session('a'), session('b', { parent_id: 'a' }), session('c', { parent_id: 'gone' })], []);
  equal(keys(flatten(roots, {})), ['0:s:a', '1:s:b', '0:s:c']);
});

test('tree: a team sits under the session that made it, with its members and their children', () => {
  const sessions = [
    session('maker'),
    session('lead', { team_id: 't1', role: 'lead', parent_id: 'maker' }),
    session('child', { parent_id: 'lead' }),
  ];
  const teams = [team('t1', { parent_id: 'maker', members: [{ role: 'lead', session_id: 'lead' }] })];
  equal(keys(flatten(buildTree(sessions, teams), {})), ['0:s:maker', '1:t:t1', '2:s:lead', '3:s:child']);
});

test('tree: a team made by one of its members sits at the root', () => {
  const sessions = [session('lead', { team_id: 't1', role: 'lead' })];
  const teams = [team('t1', { parent_id: 'lead', members: [{ role: 'lead', session_id: 'lead' }] })];
  equal(keys(flatten(buildTree(sessions, teams), {})), ['0:t:t1', '1:s:lead']);
});

test('tree: hide subagents removes them and what is under them', () => {
  const sessions = [session('a'), session('sub', { parent_id: 'a', kind: 'internal' })];
  equal(keys(flatten(buildTree(sessions, [], { hideSubagents: true }), {})), ['0:s:a']);
});

test('tree: the filter matches title, folder and ID, and keeps the parents of a match', () => {
  const sessions = [
    session('a', { title: 'port the tests' }),
    session('b', { parent_id: 'a', title: 'other', cwd: '/work/payments' }),
    session('c', { title: 'nothing' }),
  ];
  const roots = buildTree(sessions, []);
  equal(keys(flatten(filterTree(roots, 'PAYMENTS'), {})), ['0:s:a', '1:s:b']);
  equal(filterTree(roots, 'payments')[0].children[0].match, 'folder');
  equal(keys(flatten(filterTree(roots, 'port'), {})), ['0:s:a']);
  equal(filterTree(roots, 'port')[0].match, 'title');
  equal(filterTree(roots, 'zzz'), []);
  equal(filterTree(roots, '  ').length, 2);
});

test('tree: a matched team keeps its whole subtree', () => {
  const sessions = [session('m1', { team_id: 't1', role: 'server', title: 'x' })];
  const teams = [team('t1', { name: 'hive-web', members: [{ role: 'server', session_id: 'm1' }] })];
  equal(keys(flatten(filterTree(buildTree(sessions, teams), 'hive-w'), {})), ['0:t:t1', '1:s:m1']);
});

test('tree: collapse hides the children, and a second toggle shows them again', () => {
  const roots = buildTree([session('a'), session('b', { parent_id: 'a' })], []);
  const closed = toggled(roots[0], {});
  equal(keys(flatten(roots, closed)), ['0:s:a']);
  equal(flatten(roots, closed)[0].collapsed, true);
  equal(keys(flatten(roots, toggled(roots[0], closed))), ['0:s:a', '1:s:b']);
  equal(keys(flatten(roots, closed, { expandAll: true })), ['0:s:a', '1:s:b']);
});

test('tree: a done team starts folded and stays open after the user opens it', () => {
  const sessions = [session('m1', { team_id: 't1', role: 'server' })];
  const roots = buildTree(sessions, [team('t1', { status: 'done', members: [{ role: 'server', session_id: 'm1' }] })]);
  equal(isCollapsed(roots[0], {}), true);
  equal(keys(flatten(roots, toggled(roots[0], {}))), ['0:t:t1', '1:s:m1']);
});

test('tree: all history keeps its order and takes the newer copy of a session', () => {
  const recent = [session('b', { status: 'working' }), session('new')];
  const all = [session('a'), session('b'), session('c')];
  const merged = mergeHistory(recent, all);
  equal(merged.map((item) => item.id), ['a', 'b', 'c', 'new']);
  equal(merged[1].status, 'working');
});

test('tree: a member row is titled by the task it holds', () => {
  const tasks = [{ n: 4, title: 'handlers', owner: 'server', status: 'claimed' }, { n: 5, title: 'later', owner: 'server', status: 'open' }];
  equal(sessionTitle(session('m', { role: 'server', title: 'does things' }), team('t', { tasks })), 'server · #4 handlers');
  equal(sessionTitle(session('m', { role: 'lead', title: 'does things' }), team('t', { tasks })), 'lead · does things');
  equal(sessionTitle(session('m', { title: '', last_prompt: 'fix it' })), 'fix it');
});

test('tree: a team takes the most urgent status of its live members', () => {
  const members = [{ session_id: 'a' }, { session_id: 'b' }, { session_id: 'c' }];
  const sessions = [session('a'), session('b', { status: 'working' }), session('c', { status: 'attention', live: false }), session('x', { status: 'attention' })];
  equal(teamStatus(team('t', { members }), sessions), 'working');
  equal(teamStatus(team('t', { members: [] }), sessions), 'exited');
});

test('tree: team progress, age and page title', () => {
  equal(teamProgress(team('t', { tasks: [{ status: 'done' }, { status: 'open' }] })), '1/2 tasks');
  equal(teamProgress(team('t', { status: 'done' })), '✓ done');
  equal([age(0, 5), age(1000, 31000), age(1000, 601000), age(1000, 7300000), age(1000, 200000000)], ['', 'now', '10m', '2h', '2d']);
  equal([pageTitle(0), pageTitle(3)], ['hive', '(3) hive']);
  equal(alertText({ tool: 'claude', title: 'Admin' }), 'claude ‹Admin› needs you');
  equal([sessionKey('a'), teamKey('a')], ['s:a', 't:a']);
});

test('tree: the team list holds teams at each depth in tree order, but not a team inside a team member', () => {
  const sessions = [session('maker'), session('m1', { team_id: 't1', role: 'lead' })];
  const teams = [team('t1', { parent_id: 'maker', members: [{ session_id: 'm1' }] }), team('t2'), team('t3', { parent_id: 'm1' })];
  equal(teamNodes(buildTree(sessions, teams)).map((node) => node.key), ['t:t2', 't:t1']);
});
