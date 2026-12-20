import { html, Component } from './lib.js';
import { formatRoute } from './routes.js';
import {
  needsYou, mergeHistory, buildTree, filterTree, flatten, toggled, sessionTitle, teamStatus, teamNodes,
  teamProgress, age, glyph, teamGlyph,
} from './treelogic.js';
import { Menu } from './parts.js';

const historyReloadEvery = 60000;

function Glyph({ status, team }) {
  return html`<span class=${'glyph is-' + status} aria-label=${status}>${team ? teamGlyph : glyph(status)}</span>`;
}

function folderOf(session) {
  return session.folder || session.cwd || '';
}

function tagsOf(session) {
  const tags = [];
  if (session.kind === 'headless') tags.push('run');
  if (session.kind === 'internal') tags.push('sub');
  return tags;
}

function Indent({ depth }) {
  return html`<span class=${'indent indent-' + Math.min(depth, 6)}></span>`;
}

function Fold({ row, onToggle }) {
  if (!row || !row.hasChildren) return null;
  const label = row.collapsed ? 'Expand' : 'Collapse';
  return html`<button class="fold" type="button" aria-label=${label} aria-expanded=${!row.collapsed} onClick=${() => onToggle(row.node)}>
    ${row.collapsed ? html`<span class="fold-count">${row.node.children.length}</span> ▸` : '▾'}
  </button>`;
}

function SessionRow({ row, session, team, current, now, onToggle }) {
  const meta = [session.tool, folderOf(session), age(session.status_at, now)].filter(Boolean).join(' · ');
  const matchTag = row && (row.node.match === 'folder' || row.node.match === 'id') ? row.node.match : '';
  return html`<li class=${'row' + (current ? ' is-current' : '') + (session.live ? '' : ' is-ended')}>
    ${row ? html`<${Indent} depth=${row.depth} />` : null}
    <a class="row-link" href=${formatRoute({ view: 'session', id: session.id })}>
      <${Glyph} status=${session.status} />
      <span class="row-text">
        <span class="row-title">${sessionTitle(session, team)}</span>
        <span class="row-meta">
          ${meta}${tagsOf(session).map((tag) => html`<span class="tag">${tag}</span>`)}
          ${matchTag ? html`<span class="tag">${matchTag}</span>` : null}
        </span>
      </span>
    </a>
    <${Fold} row=${row} onToggle=${onToggle} />
  </li>`;
}

function TeamRow({ row, team, sessions, current, onToggle }) {
  return html`<li class=${'row row-team' + (current ? ' is-current' : '') + (team.status === 'done' ? ' is-ended' : '')}>
    ${row ? html`<${Indent} depth=${row.depth} />` : null}
    <a class="row-link" href=${formatRoute({ view: 'team', id: team.id })}>
      <${Glyph} status=${teamStatus(team, sessions)} team=${true} />
      <span class="row-text">
        <span class="row-title">${team.name}</span>
        <span class="row-meta">${teamProgress(team)}${team.paused ? ' · paused' : ''}</span>
      </span>
      ${team.unread ? html`<span class="badge">${team.unread}</span>` : null}
    </a>
    <${Fold} row=${row} onToggle=${onToggle} />
  </li>`;
}

function Counts({ counts, connection }) {
  return html`<div class="counts">
    <span class="glyph is-attention">◆ ${counts.attention}</span>
    <span class="glyph is-working">● ${counts.working}</span>
    <span class="glyph is-idle">◉ ${counts.idle}</span>
    <span class=${'connection is-' + connection} role="img" aria-label=${'Connection: ' + connection}></span>
  </div>`;
}

function NeedsYou({ sessions, teams, route, now }) {
  const waiting = needsYou(sessions);
  if (!waiting.length) return null;
  const teamsById = new Map(teams.map((team) => [team.id, team]));
  return html`<section class="needs">
    <h2 class="section-title">Needs you</h2>
    <ul class="rows">
      ${waiting.map((session) => html`<${SessionRow} key=${session.id} session=${session}
        team=${teamsById.get(session.team_id)} current=${route.view === 'session' && route.id === session.id} now=${now} />`)}
    </ul>
  </section>`;
}

export class ListView extends Component {
  constructor(props) {
    super(props);
    this.state = { query: '', all: false, hideSubagents: false, choices: {}, history: [], notice: '' };
    this.historyTimer = null;
    this.toggle = (node) => this.setState({ choices: toggled(node, this.state.choices) });
    this.setQuery = (event) => this.setState({ query: event.target.value });
    this.setSubagents = (event) => this.setState({ hideSubagents: event.target.checked });
    this.setAll = (event) => this.showAllHistory(event.target.checked);
  }

  componentWillUnmount() {
    clearInterval(this.historyTimer);
  }

  showAllHistory(all) {
    clearInterval(this.historyTimer);
    this.setState({ all, history: [], notice: '' });
    if (!all) return;
    this.loadHistory();
    this.historyTimer = setInterval(() => this.loadHistory(), historyReloadEvery);
  }

  async loadHistory() {
    try {
      const state = await this.props.context.api.state(true);
      if (this.state.all) this.setState({ history: state.sessions, notice: '' });
    } catch (failure) {
      this.setState({ notice: failure.message });
    }
  }

  sessions() {
    const recent = this.props.state.sessions;
    return this.state.all && this.state.history.length ? mergeHistory(recent, this.state.history) : recent;
  }

  renderRows(roots, sessions, emptyText) {
    const { route } = this.props.state;
    const filtering = this.state.query.trim() !== '';
    const rows = flatten(filterTree(roots, this.state.query), this.state.choices, { expandAll: filtering });
    const now = Date.now();
    if (!rows.length) {
      return html`<p class="empty">${filtering ? 'Nothing matches “' + this.state.query.trim() + '”.' : emptyText}</p>`;
    }
    return html`<ul class="rows">
      ${rows.map((row) => (row.node.type === 'team'
        ? html`<${TeamRow} key=${row.node.key} row=${row} team=${row.node.team} sessions=${sessions}
            current=${route.view === 'team' && route.id === row.node.team.id} onToggle=${this.toggle} />`
        : html`<${SessionRow} key=${row.node.key} row=${row} session=${row.node.session} team=${row.node.team}
            current=${route.view === 'session' && route.id === row.node.session.id} now=${now} onToggle=${this.toggle} />`))}
    </ul>`;
  }

  renderBody(sessions) {
    const { route, teams } = this.props.state;
    const list = this.props.state.list || route.view;
    const roots = buildTree(sessions, teams, { hideSubagents: this.state.hideSubagents });
    if (list === 'needs') {
      const waiting = html`<${NeedsYou} sessions=${sessions} teams=${teams} route=${route} now=${Date.now()} />`;
      return needsYou(sessions).length ? waiting : html`<p class="empty">No agent needs you.</p>`;
    }
    if (list === 'teams') {
      return this.renderRows(teamNodes(roots), sessions, 'No teams.');
    }
    return html`
      <${NeedsYou} sessions=${sessions} teams=${teams} route=${route} now=${Date.now()} />
      <h2 class="section-title">${this.state.all ? 'All history' : 'Last 24 hours'}</h2>
      ${this.renderRows(roots, sessions, 'No sessions yet.')}`;
  }

  render() {
    const { counts, connection } = this.props.state;
    return html`<div class="list">
      <header class="list-head">
        <${Counts} counts=${counts} connection=${connection} />
        <input class="filter" type="search" placeholder="Title, folder or ID" aria-label="Filter by title, folder or ID"
          autocomplete="off" autocapitalize="off" spellcheck=${false} value=${this.state.query} onInput=${this.setQuery} />
        <${Menu} label="What the list shows" marked=${this.state.all || this.state.hideSubagents} items=${[
          { label: 'All history', checked: this.state.all, run: this.setAll },
          { label: 'Hide subagents', checked: this.state.hideSubagents, run: this.setSubagents },
        ]} />
      </header>
      ${this.state.notice ? html`<p class="notice">${this.state.notice}</p>` : null}
      ${this.renderBody(this.sessions())}
    </div>`;
  }
}
