import { test, equal } from './harness.js';
import { applyChange, createStateFollower } from '../statechange.js';
import { createStore } from '../store.js';
import { buildTree, flatten } from '../treelogic.js';

function base() {
  return {
    at: 10,
    counts: { attention: 0, working: 1, idle: 2 },
    sessions: [{ id: 'a', status: 'idle', title: 'A' }, { id: 'b', status: 'working', title: 'B' }, { id: 'c', status: 'idle', title: 'C' }],
    teams: [{ id: 't1', name: 'one', members: [], tasks: [] }],
  };
}

const ids = (list) => list.map((item) => item.id);

test('change: an event updates 1 session and keeps the others as they are', () => {
  const before = base();
  const { state, fits } = applyChange(before, { at: 11, counts: { attention: 1, working: 0, idle: 2 }, sessions: [{ id: 'b', status: 'attention', title: 'B' }] });
  equal(fits, true);
  equal(state.sessions.map((item) => item.id + ':' + item.status), ['a:idle', 'b:attention', 'c:idle']);
  equal([state.sessions[0] === before.sessions[0], state.sessions[2] === before.sessions[2]], [true, true]);
  equal([state.at, state.counts.attention, ids(state.teams)], [11, 1, ['t1']]);
  equal(before.sessions[1].status, 'working');
});

test('change: a removed ID leaves the tree', () => {
  const { state } = applyChange(base(), { at: 11, removed_sessions: ['b'], session_ids: ['a', 'c'], removed_teams: ['t1'], team_ids: [] });
  equal(ids(state.sessions), ['a', 'c']);
  equal(state.teams, []);
  equal(flatten(buildTree(state.sessions, state.teams), {}).map((row) => row.node.key), ['s:a', 's:c']);
});

test('change: a new session takes its place from the order of the server', () => {
  const { state, fits } = applyChange(base(), { at: 11, sessions: [{ id: 'n', status: 'working' }], session_ids: ['n', 'a', 'b', 'c'] });
  equal([fits, ids(state.sessions)], [true, ['n', 'a', 'b', 'c']]);
  const moved = applyChange(base(), { at: 12, session_ids: ['c', 'a', 'b'] });
  equal(ids(moved.state.sessions), ['c', 'a', 'b']);
});

test('change: an absent field changes nothing, and counts stay', () => {
  const { state, fits } = applyChange(base(), { at: 12 });
  equal([fits, ids(state.sessions), ids(state.teams), state.counts.working], [true, ['a', 'b', 'c'], ['t1'], 1]);
});

test('change: an order with an ID that the page does not hold does not fit', () => {
  equal(applyChange(base(), { at: 11, session_ids: ['a', 'b', 'c', 'unknown'] }).fits, false);
  equal(applyChange(base(), { at: 11, team_ids: ['t1', 't9'] }).fits, false);
});

test('change: an event before the first state does not fit', () => {
  const empty = { at: 0, counts: {}, sessions: [], teams: [] };
  equal(applyChange(empty, { at: 5, sessions: [{ id: 'a' }] }).fits, false);
});

test('change: a gap makes the store ask for the full state and keeps what it has', () => {
  const store = createStore({ ...base(), route: { view: 'tree' } });
  let asked = 0;
  const follower = createStateFollower({ store, askForTheFullState: () => { asked += 1; } });
  follower.change({ at: 11, sessions: [{ id: 'b', status: 'attention' }] });
  equal([asked, store.get().sessions[1].status, store.get().route.view], [0, 'attention', 'tree']);
  follower.change({ at: 12, session_ids: ['a', 'zzz'] });
  equal([asked, ids(store.get().sessions), store.get().at], [1, ['a', 'b', 'c'], 11]);
  follower.state({ at: 20, counts: { attention: 0, working: 0, idle: 1 }, sessions: [{ id: 'z' }], teams: [] });
  equal([ids(store.get().sessions), store.get().at], [['z'], 20]);
});
