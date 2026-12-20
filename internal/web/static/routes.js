const listViews = { '': 'tree', needs: 'needs', teams: 'teams' };
const detailPrefixes = { 's/': 'session', 't/': 'team' };

function decodeId(text) {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
}

export function parseRoute(hash) {
  const path = String(hash || '').replace(/^#?\/?/, '');
  for (const [prefix, view] of Object.entries(detailPrefixes)) {
    if (path.startsWith(prefix) && path.length > prefix.length) {
      return { view, id: decodeId(path.slice(prefix.length)) };
    }
  }
  return { view: listViews[path] || 'tree', id: '' };
}

export function formatRoute(route) {
  if (route.view === 'session') return '#/s/' + encodeURIComponent(route.id);
  if (route.view === 'team') return '#/t/' + encodeURIComponent(route.id);
  if (route.view === 'needs') return '#/needs';
  if (route.view === 'teams') return '#/teams';
  return '#/';
}

export function listAfter(route, list) {
  return isDetail(route) ? list : route.view;
}

export function isDetail(route) {
  return route.view === 'session' || route.view === 'team';
}
