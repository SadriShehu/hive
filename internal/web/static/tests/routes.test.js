import { test, equal } from './harness.js';
import { parseRoute, formatRoute, isDetail, listAfter } from '../routes.js';

test('routes: an empty hash is the tree', () => {
  equal(parseRoute(''), { view: 'tree', id: '' });
  equal(parseRoute('#/'), { view: 'tree', id: '' });
});

test('routes: list views', () => {
  equal(parseRoute('#/needs').view, 'needs');
  equal(parseRoute('#/teams').view, 'teams');
  equal(parseRoute('#/unknown').view, 'tree');
});

test('routes: a session ID in the encoded form', () => {
  equal(parseRoute('#/s/claude%3Aabc%2Fagent-1'), { view: 'session', id: 'claude:abc/agent-1' });
});

test('routes: a session ID in the raw form, as an alert link has it', () => {
  equal(parseRoute('#/s/claude:abc/agent-1'), { view: 'session', id: 'claude:abc/agent-1' });
});

test('routes: an ID with a broken escape stays as it is', () => {
  equal(parseRoute('#/s/claude:100%'), { view: 'session', id: 'claude:100%' });
});

test('routes: a detail prefix with no ID is the tree', () => {
  equal(parseRoute('#/s/'), { view: 'tree', id: '' });
});

test('routes: format and parse agree', () => {
  for (const route of [{ view: 'session', id: 'opencode:ses_1/x y' }, { view: 'team', id: 't_9f2c' }]) {
    equal(parseRoute(formatRoute(route)), route);
  }
  equal(formatRoute({ view: 'tree' }), '#/');
  equal(formatRoute({ view: 'needs' }), '#/needs');
});

test('routes: only session and team are detail views', () => {
  equal([isDetail({ view: 'session' }), isDetail({ view: 'team' }), isDetail({ view: 'tree' })], [true, true, false]);
});

test('routes: an open session or team keeps the list it was opened from', () => {
  equal(listAfter({ view: 'session', id: 'a' }, 'teams'), 'teams');
  equal(listAfter({ view: 'needs', id: '' }, 'teams'), 'needs');
});
