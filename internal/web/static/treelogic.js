const urgency = { attention: 3, working: 2, idle: 1 };
const glyphs = { working: '●', attention: '◆', idle: '◉', exited: '○', unknown: '◌' };
const minute = 60000;
const hour = 60 * minute;
const day = 24 * hour;

export const teamGlyph = '⬡';

export function glyph(status) {
  return glyphs[status] || glyphs.unknown;
}

export function sessionKey(id) {
  return 's:' + id;
}

export function teamKey(id) {
  return 't:' + id;
}

export function needsYou(sessions) {
  return sessions
    .filter((session) => session.live && session.status === 'attention')
    .slice()
    .sort((first, second) => first.status_at - second.status_at);
}

export function mergeHistory(recent, all) {
  const fresh = new Map(recent.map((session) => [session.id, session]));
  const known = new Set(all.map((session) => session.id));
  const merged = all.map((session) => fresh.get(session.id) || session);
  return merged.concat(recent.filter((session) => !known.has(session.id)));
}

function heldTask(team, role) {
  return team.tasks.find((task) => task.owner === role && task.status === 'claimed');
}

export function sessionTitle(session, team) {
  const own = session.title || session.last_prompt || session.short_id || session.id;
  if (!team || !session.role) return own;
  const task = heldTask(team, session.role);
  return session.role + ' · ' + (task ? '#' + task.n + ' ' + task.title : own);
}

export function teamStatus(team, sessions) {
  const members = new Set(team.members.map((member) => member.session_id));
  let best = '';
  for (const session of sessions) {
    if (!members.has(session.id) || !session.live) continue;
    if ((urgency[session.status] || 0) > (urgency[best] || 0)) best = session.status;
  }
  return best || 'exited';
}

export function teamProgress(team) {
  const done = team.tasks.filter((task) => task.status === 'done').length;
  if (team.status === 'done') return '✓ done';
  if (!team.tasks.length) return 'no tasks';
  return done + '/' + team.tasks.length + ' tasks';
}

export function buildTree(sessions, teams, { hideSubagents = false } = {}) {
  const shown = hideSubagents ? sessions.filter((session) => session.kind !== 'internal') : sessions;
  const teamsById = new Map(teams.map((team) => [team.id, team]));
  const nodes = new Map();
  for (const team of teams) {
    nodes.set(teamKey(team.id), { key: teamKey(team.id), type: 'team', team, children: [] });
  }
  for (const session of shown) {
    const team = teamsById.get(session.team_id);
    nodes.set(sessionKey(session.id), { key: sessionKey(session.id), type: 'session', session, team, children: [] });
  }
  const roots = [];
  const place = (node, parentKey) => {
    const parent = parentKey && parentKey !== node.key ? nodes.get(parentKey) : undefined;
    (parent ? parent.children : roots).push(node);
  };
  for (const team of teams) {
    const memberIds = new Set(team.members.map((member) => member.session_id));
    const parentKey = team.parent_id && !memberIds.has(team.parent_id) ? sessionKey(team.parent_id) : '';
    place(nodes.get(teamKey(team.id)), parentKey);
  }
  for (const session of shown) {
    const node = nodes.get(sessionKey(session.id));
    if (node.team) place(node, teamKey(session.team_id));
    else place(node, session.parent_id ? sessionKey(session.parent_id) : '');
  }
  return roots;
}

function contains(text, query) {
  return String(text || '').toLowerCase().includes(query);
}

export function matchOf(node, query) {
  if (node.type === 'team') {
    if (contains(node.team.name, query)) return 'name';
    return contains(node.team.goal, query) ? 'goal' : '';
  }
  const session = node.session;
  if (contains(sessionTitle(session, node.team), query)) return 'title';
  if (contains(session.cwd, query)) return 'folder';
  return contains(session.id, query) ? 'id' : '';
}

export function filterTree(roots, text) {
  const query = String(text || '').trim().toLowerCase();
  if (!query) return roots;
  const keep = (node) => {
    const match = matchOf(node, query);
    if (node.type === 'team' && match) return { ...node, match };
    const children = node.children.map(keep).filter(Boolean);
    if (!match && !children.length) return null;
    return { ...node, match, children };
  };
  return roots.map(keep).filter(Boolean);
}

export function teamNodes(roots) {
  const found = [];
  const walk = (node) => {
    if (node.type === 'team') found.push(node);
    else node.children.forEach(walk);
  };
  roots.forEach(walk);
  return found;
}

export function isCollapsed(node, choices) {
  if (node.key in choices) return choices[node.key];
  return node.type === 'team' && node.team.status === 'done';
}

export function toggled(node, choices) {
  return { ...choices, [node.key]: !isCollapsed(node, choices) };
}

export function flatten(roots, choices, { expandAll = false } = {}) {
  const rows = [];
  const walk = (node, depth) => {
    const collapsed = !expandAll && isCollapsed(node, choices);
    rows.push({ node, depth, collapsed, hasChildren: node.children.length > 0 });
    if (!collapsed) node.children.forEach((child) => walk(child, depth + 1));
  };
  roots.forEach((root) => walk(root, 0));
  return rows;
}

export function age(at, now) {
  if (!at) return '';
  const passed = Math.max(0, now - at);
  if (passed < minute) return 'now';
  if (passed < hour) return Math.floor(passed / minute) + 'm';
  if (passed < day) return Math.floor(passed / hour) + 'h';
  return Math.floor(passed / day) + 'd';
}

export function pageTitle(attention) {
  return attention > 0 ? '(' + attention + ') hive' : 'hive';
}

export function alertText(session) {
  return session.tool + ' ‹' + (session.title || 'untitled') + '› needs you';
}
