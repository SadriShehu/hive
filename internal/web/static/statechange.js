function applyList(known, changed, removed, order) {
  const byId = new Map(known.map((item) => [item.id, item]));
  (changed || []).forEach((item) => byId.set(item.id, item));
  (removed || []).forEach((id) => byId.delete(id));
  if (!order) return { list: [...byId.values()], fits: true };
  const fits = order.every((id) => byId.has(id));
  return { list: order.filter((id) => byId.has(id)).map((id) => byId.get(id)), fits };
}

export function applyChange(state, change) {
  if (!state.at) return { state, fits: false };
  const sessions = applyList(state.sessions, change.sessions, change.removed_sessions, change.session_ids);
  const teams = applyList(state.teams, change.teams, change.removed_teams, change.team_ids);
  const next = {
    at: change.at || state.at,
    counts: change.counts || state.counts,
    sessions: sessions.list,
    teams: teams.list,
  };
  return { state: next, fits: sessions.fits && teams.fits };
}

export function createStateFollower({ store, askForTheFullState }) {
  return {
    state(full) {
      store.set({ at: full.at, counts: full.counts, sessions: full.sessions, teams: full.teams });
    },
    change(change) {
      const { state, fits } = applyChange(store.get(), change);
      if (!fits) {
        askForTheFullState();
        return;
      }
      store.set(state);
    },
  };
}
