const boardOrder = ['claimed', 'blocked', 'open', 'done'];

export function parseSay(text, roles) {
  const match = /^@(\S+)\s+([\s\S]+)$/.exec(text.trim());
  if (match && roles.includes(match[1])) return { to: match[1], text: match[2].trim() };
  return { to: 'all', text: text.trim() };
}

export function addressed(text, roles, to) {
  const said = parseSay(text, roles);
  return said.to === 'all' && roles.includes(to) ? { to, text: said.text } : said;
}

export function reachableRoles(team) {
  return team.members.filter((member) => !member.left).map((member) => member.role);
}

export function mergeMessages(known, incoming) {
  const byId = new Map(known.map((message) => [message.id, message]));
  incoming.forEach((message) => byId.set(message.id, message));
  return [...byId.values()].sort((first, second) => first.id - second.id);
}

export function lastId(messages) {
  return messages.length ? messages[messages.length - 1].id : 0;
}

export function visibleMessages(messages, hideHive) {
  return hideHive ? messages.filter((message) => message.from !== 'hive') : messages;
}

export function boardRows(tasks) {
  const rank = (task) => {
    const at = boardOrder.indexOf(task.status);
    return at < 0 ? boardOrder.length : at;
  };
  return tasks.slice().sort((first, second) => rank(first) - rank(second) || first.n - second.n);
}

export function boardCount(tasks) {
  const done = tasks.filter((task) => task.status === 'done').length;
  return done + ' of ' + tasks.length + ' done';
}

export function memberRows(team, sessions) {
  const byId = new Map(sessions.map((session) => [session.id, session]));
  return team.members.map((member) => {
    const session = byId.get(member.session_id);
    const held = team.tasks.find((task) => task.owner === member.role && task.status === 'claimed');
    return {
      role: member.role,
      tool: member.tool,
      model: member.model || '',
      prompt: member.prompt || '',
      left: Boolean(member.left),
      sessionId: session ? session.id : '',
      status: session && session.live ? session.status : 'exited',
      held: held ? '#' + held.n + ' ' + held.title : '',
    };
  });
}

export function addressOf(message) {
  if (!message.to) return message.from;
  return message.from + ' → ' + message.to;
}

export function sayState(team, online, busy) {
  if (team.status === 'done') return { enabled: false, hint: 'This team is done.' };
  if (!online) return { enabled: false, hint: 'No connection.' };
  if (busy) return { enabled: false, hint: 'Sending…' };
  return { enabled: true, hint: '' };
}

export function readTarget({ messages, channelOpen, visible, online, markedUpTo }) {
  const upTo = lastId(messages || []);
  return channelOpen && visible && online && upTo > markedUpTo ? upTo : 0;
}

export function firstLine(text) {
  return String(text || '').split('\n')[0];
}

export function taskMeta(task) {
  const after = task.after && task.after.length ? 'after ' + task.after.map((n) => '#' + n).join(' ') : '';
  return [task.status, task.owner, after].filter(Boolean).join(' · ');
}
