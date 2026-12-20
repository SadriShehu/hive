import { html, render, Component } from './lib.js';
import { parseRoute, formatRoute, isDetail, listAfter } from './routes.js';
import { createStore, createBus } from './store.js';
import { createApi, apiVersion, eventsUrl } from './api.js';
import { createStream } from './stream.js';
import { readSecret, forgetSecret } from './secret.js';
import { createStateFollower } from './statechange.js';
import { ListView } from './tree.js';
import { pageTitle, alertText } from './treelogic.js';
import { SessionView } from './session.js';
import { TeamView } from './team.js';
import { followTheViewport } from './viewport.js';

const reloadMark = 'hive-reloaded-for-api';
const alertShownFor = 10000;

const drafts = new Map();
const store = createStore({
  route: parseRoute(location.hash),
  list: listAfter(parseRoute(location.hash), 'tree'),
  wide: false,
  connection: 'connecting',
  at: 0,
  counts: { attention: 0, working: 0, idle: 0 },
  sessions: [],
  teams: [],
  alert: null,
});
const bus = createBus();

function showPairPage() {
  stream.stop();
  forgetSecret();
  location.replace('/pair' + location.hash);
}

const api = createApi({ onUnpaired: showPairPage });

let alertTimer = null;

function showAlert(session) {
  clearTimeout(alertTimer);
  store.set({ alert: { id: session.id, text: alertText(session) } });
  alertTimer = setTimeout(() => store.set({ alert: null }), alertShownFor);
  if (navigator.vibrate) navigator.vibrate(200);
}

const stream = createStream({
  url: eventsUrl,
  handlers: {
    state: (state) => follower.state(state),
    change: (change) => follower.change(change),
    feed: (feed) => bus.emit('feed', feed),
    attention: showAlert,
  },
  onStatus: (connection) => store.set({ connection }),
  onUnpaired: showPairPage,
});

const follower = createStateFollower({ store, askForTheFullState: () => stream.start() });

function pairedStream(options) {
  return createStream({ ...options, onUnpaired: showPairPage });
}

async function reloadIfTheContractChanged() {
  const version = await api.version().catch(() => null);
  if (!version || version.api === apiVersion) {
    sessionStorage.removeItem(reloadMark);
    return;
  }
  if (sessionStorage.getItem(reloadMark)) return;
  sessionStorage.setItem(reloadMark, '1');
  location.reload();
}

function followVisibility() {
  if (document.visibilityState === 'visible') {
    stream.start();
    return;
  }
  stream.stop();
  store.set({ connection: 'connecting' });
}

function clock(at) {
  return new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function OfflineBar({ connection, at }) {
  if (connection === 'live') return null;
  if (connection === 'connecting' && !at) {
    return html`<div class="bar-offline is-connecting" role="status">Connecting…</div>`;
  }
  const since = at ? ' State of ' + clock(at) + '.' : '';
  return html`<div class="bar-offline" role="status">No connection.${since}</div>`;
}

function AlertBar({ alert }) {
  if (!alert) return null;
  return html`<a class="bar-alert" role="alert" href=${formatRoute({ view: 'session', id: alert.id })}
    onClick=${() => store.set({ alert: null })}>◆ ${alert.text}</a>`;
}

function BottomBar({ list, counts }) {
  const link = (view, mark, label, badge) => html`
    <a href=${formatRoute({ view })} class=${list === view ? 'is-current' : ''} aria-current=${list === view ? 'page' : undefined}>
      <span class="nav-mark" aria-hidden="true">${mark}</span>
      <span>${label}</span>${badge ? html`<span class="badge">${badge}</span>` : null}
    </a>`;
  return html`<nav class="bottom-bar" aria-label="Lists">
    ${link('tree', '☰', 'Tree')}${link('needs', '◆', 'Needs you', counts.attention)}${link('teams', '⬡', 'Teams')}
  </nav>`;
}

function Detail({ context, state }) {
  if (state.route.view === 'session') return html`<${SessionView} key=${state.route.id} context=${context} state=${state} />`;
  if (state.route.view === 'team') return html`<${TeamView} key=${state.route.id} context=${context} state=${state} />`;
  return html`<p class="empty">Select a session or a team.</p>`;
}

class App extends Component {
  constructor(props) {
    super(props);
    this.state = { failure: '' };
  }

  componentDidCatch(failure) {
    this.setState({ failure: String((failure && failure.message) || failure) });
  }

  componentDidMount() {
    this.unsubscribe = store.subscribe(() => this.forceUpdate());
  }

  componentWillUnmount() {
    this.unsubscribe();
  }

  render() {
    const state = store.get();
    const context = { api, bus, store, drafts, createStream: pairedStream, online: state.connection === 'live' };
    if (this.state.failure) {
      return html`<div class="app"><p class="notice" role="alert">The page failed: ${this.state.failure}</p>
        <p class="empty"><button type="button" onClick=${() => location.reload()}>Load the page again</button></p></div>`;
    }
    return html`<div class="app">
      <div class="bars">
        <${OfflineBar} connection=${state.connection} at=${state.at} />
        <${AlertBar} alert=${state.alert} />
      </div>
      <main class=${'columns' + (isDetail(state.route) ? ' has-detail' + (state.wide ? ' is-wide' : '') : '')}>
        <section class="column column-list"><${ListView} context=${context} state=${state} /></section>
        <${BottomBar} list=${state.list} counts=${state.counts} />
        <section class="column column-detail"><${Detail} context=${context} state=${state} /></section>
      </main>
    </div>`;
  }
}

store.subscribe((state) => {
  const title = pageTitle(state.counts.attention);
  if (document.title !== title) document.title = title;
});

function followTheAddress() {
  const route = parseRoute(location.hash);
  store.set({ route, list: listAfter(route, store.get().list) });
}

window.addEventListener('hashchange', followTheAddress);
document.addEventListener('visibilitychange', followVisibility);

function startTheApp() {
  sessionStorage.removeItem('hive-continued-from-pair-page');
  render(html`<${App} />`, document.getElementById('app'));
  followTheViewport();
  reloadIfTheContractChanged();
  followVisibility();
}

if (readSecret()) startTheApp();
else showPairPage();
