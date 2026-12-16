import { html, Component } from './lib.js';
import { formatRoute } from './routes.js';
import { paneEventsUrl, failureText } from './api.js';
import { parseAnsi } from './ansi.js';
import { glyph, sessionTitle } from './treelogic.js';
import {
  keyBar, labelOf, tabsOf, defaultTab, composeState, keysState, canSubmit, fitFontSize, metaLine, clockWithSeconds,
  screenModes, defaultScreenMode, screenModeHint,
} from './sessionlogic.js';

const tailLines = 200;
const tailEvery = 5000;
const screenPadding = 16;
const tabLabels = { screen: 'Screen', transcript: 'Transcript' };

function colorStyle(part) {
  if (!part.color && !part.background) return undefined;
  return { color: part.color || undefined, backgroundColor: part.background || undefined };
}

function ScreenLine({ line }) {
  return html`<div class="screen-line">${line.length
    ? line.map((part) => html`<span class=${part.className} style=${colorStyle(part)}>${part.text}</span>`)
    : ' '}</div>`;
}

class Screen extends Component {
  constructor(props) {
    super(props);
    this.state = { mode: '' };
    this.box = null;
    this.placedFor = '';
    this.setBox = (element) => { this.box = element; };
  }

  width() {
    const outer = this.box ? this.box.clientWidth : document.documentElement.clientWidth;
    return Math.max(0, outer - screenPadding);
  }

  mode() {
    return this.state.mode || defaultScreenMode(this.width(), this.props.pane.cols);
  }

  componentDidMount() {
    this.openAtTheBottomLeft();
  }

  componentDidUpdate() {
    this.openAtTheBottomLeft();
  }

  openAtTheBottomLeft() {
    if (!this.box || !this.props.pane) return;
    const mode = this.mode();
    if (this.placedFor === mode) return;
    this.placedFor = mode;
    this.box.scrollTop = this.box.scrollHeight;
    this.box.scrollLeft = 0;
  }

  render() {
    const { pane, gone } = this.props;
    if (gone) return html`<p class="empty">${gone}</p>`;
    if (!pane) return html`<p class="empty">Loading the screen…</p>`;
    const mode = this.mode();
    const width = this.width();
    const size = mode === 'fit' ? { fontSize: fitFontSize(width, pane.cols) + 'px' } : undefined;
    const hint = screenModeHint(mode, width, pane.cols);
    return html`<div class="screen-wrap">
      <div class="screen-bar">
        <span>${pane.cols}×${pane.rows} · snapshot of ${clockWithSeconds(pane.at)}</span>
        <span class="screen-modes" role="group" aria-label="Width of the screen">
          ${screenModes.map((item) => html`<button type="button" aria-pressed=${item.mode === mode}
            class=${'small' + (item.mode === mode ? ' is-current' : '')} onClick=${() => this.setState({ mode: item.mode })}>${item.label}</button>`)}
        </span>
      </div>
      ${hint ? html`<p class="hint screen-hint">${hint}</p>` : null}
      <div class="screen-box" ref=${this.setBox}>
        <pre class=${'screen is-' + mode} style=${size}>${parseAnsi(pane.text).map((line) => html`<${ScreenLine} line=${line} />`)}</pre>
      </div>
    </div>`;
  }
}

function Transcript({ lines, failure }) {
  if (failure) return html`<p class="notice">${failure}</p>`;
  if (!lines) return html`<p class="empty">Loading the transcript…</p>`;
  if (!lines.length) return html`<p class="empty">The tool recorded nothing yet.</p>`;
  return html`<ol class="transcript">
    ${lines.map((line) => html`<li class=${'line is-' + line.role}>
      <span class="line-role">${line.role}</span>
      <div class="line-text">${line.text}</div>
    </li>`)}
  </ol>`;
}

function KeyBar({ state, onKey }) {
  return html`<div class="key-bar" role="group" aria-label="Single keys">
    ${keyBar.map((item) => html`<button type="button" class="key" disabled=${!state.enabled} onClick=${() => onKey(item)}>
      ${item.label}
    </button>`)}
  </div>`;
}

function Confirm({ question, action, onYes, onNo }) {
  return html`<div class="confirm" role="alertdialog">
    <span>${question}</span>
    <button type="button" class="danger" onClick=${onYes}>${action}</button>
    <button type="button" onClick=${onNo}>Cancel</button>
  </div>`;
}

export class SessionView extends Component {
  constructor(props) {
    super(props);
    this.state = {
      tab: '', pane: null, gone: '', lines: null, tailFailure: '', text: '', busy: false, notice: '', error: '',
      confirm: null, changedKey: '', older: null,
    };
    this.paneStream = null;
    this.tailStamp = 0;
    this.tailTimer = null;
    this.followVisibility = () => this.syncStreams();
    this.setText = (event) => this.setState({ text: event.target.value });
    this.submit = (event) => {
      event.preventDefault();
      this.send();
    };
    this.pressKey = (item) => {
      if (item.confirm) this.setState({ confirm: { question: item.confirm, action: 'Send ' + item.label, run: () => this.keys(item.key, false) } });
      else this.keys(item.key, false);
    };
    this.askStop = () => this.setState({ confirm: { question: 'Stop this agent?', action: 'Stop', run: () => this.act('stop') } });
    this.copyId = () => this.copy();
  }

  session() {
    const id = this.props.state.route.id;
    return this.props.state.sessions.find((item) => item.id === id) || this.state.older;
  }

  team(session) {
    return session && this.props.state.teams.find((item) => item.id === session.team_id);
  }

  tab(session) {
    const tabs = tabsOf(session);
    return tabs.includes(this.state.tab) ? this.state.tab : defaultTab(session);
  }

  componentDidMount() {
    document.addEventListener('visibilitychange', this.followVisibility);
    if (!this.session()) this.findOlder();
    this.tailTimer = setInterval(() => this.reloadTailWhileItRuns(), tailEvery);
    this.syncStreams();
  }

  componentDidUpdate() {
    this.syncStreams();
  }

  componentWillUnmount() {
    document.removeEventListener('visibilitychange', this.followVisibility);
    clearInterval(this.tailTimer);
    this.stopPane();
  }

  async findOlder() {
    try {
      const older = await this.props.context.api.session(this.props.state.route.id);
      this.setState({ older, error: '' });
    } catch (failure) {
      this.setState({ error: failure.message });
    }
  }

  syncStreams() {
    const session = this.session();
    if (!session) return;
    const visible = document.visibilityState === 'visible';
    const tab = this.tab(session);
    if (tab === 'screen' && visible && !this.state.gone) this.startPane(session.id);
    else this.stopPane();
    if (tab === 'transcript' && visible) this.loadTail(session);
  }

  reloadTailWhileItRuns() {
    const session = this.session();
    if (!session || !session.live || this.tab(session) !== 'transcript' || !this.props.context.online) return;
    this.tailStamp = 0;
    this.syncStreams();
  }

  startPane(id) {
    if (this.paneStream) return;
    this.paneStream = this.props.context.createStream({
      url: paneEventsUrl(id),
      handlers: {
        pane: (pane) => this.setState({ pane }),
        gone: (event) => {
          this.stopPane();
          this.setState({ gone: event.reason || 'the pane closed' });
        },
      },
    });
    this.paneStream.start();
  }

  stopPane() {
    if (this.paneStream) this.paneStream.stop();
    this.paneStream = null;
  }

  async loadTail(session) {
    const stamp = Math.max(session.updated_at || 0, session.status_at || 0, 1);
    if (stamp === this.tailStamp) return;
    this.tailStamp = stamp;
    try {
      const tail = await this.props.context.api.tail(session.id, tailLines);
      this.setState({ lines: tail.lines, tailFailure: '' });
    } catch (failure) {
      this.tailStamp = 0;
      if (!this.state.tailFailure) this.setState({ tailFailure: failure.message });
    }
  }

  follow(id) {
    if (id && id !== this.props.state.route.id) location.hash = formatRoute({ view: 'session', id });
  }

  async send() {
    const session = this.session();
    const text = this.state.text;
    if (!canSubmit(text, composeState(session, this.props.context.online, this.state.busy))) return;
    this.setState({ busy: true, error: '', notice: '' });
    try {
      const answer = await this.props.context.api.send(session.id, text);
      this.tailStamp = 0;
      this.setState({ busy: false, text: '', notice: answer.result || 'sent' });
      this.follow(answer.id);
    } catch (failure) {
      this.setState({ busy: false, error: failureText(failure, 'send') });
    }
  }

  async keys(key, force) {
    const session = this.session();
    const hash = this.state.pane ? this.state.pane.hash : '';
    this.setState({ busy: true, error: '', notice: '', confirm: null, changedKey: '' });
    try {
      const answer = await this.props.context.api.keys(session.id, [key], hash, force);
      this.setState({ busy: false, pane: answer.pane || this.state.pane, notice: 'pressed ' + labelOf(key) });
    } catch (failure) {
      if (failure.code === 'screen_changed') {
        this.setState({ busy: false, pane: failure.data.pane || this.state.pane, changedKey: key, tab: 'screen' });
        return;
      }
      this.setState({ busy: false, error: failureText(failure, 'keys') });
    }
  }

  async act(action) {
    const session = this.session();
    this.setState({ busy: true, error: '', notice: '', confirm: null });
    try {
      const answer = await this.props.context.api[action](session.id);
      this.setState({ busy: false, notice: action === 'stop' ? 'stopped' : 'reopened' });
      this.follow(answer.id);
    } catch (failure) {
      this.setState({ busy: false, error: failureText(failure, action) });
    }
  }

  async copy() {
    try {
      await navigator.clipboard.writeText(this.props.state.route.id);
      this.setState({ notice: 'copied the ID', error: '' });
    } catch {
      this.setState({ error: 'The browser did not permit the copy.' });
    }
  }

  renderHead(session) {
    const { online } = this.props.context;
    const { stop, reopen } = session.actions;
    const parent = session.kind === 'internal' && session.parent_id;
    return html`<header class="detail-head">
      <a class="back" href="#/" aria-label="Back to the tree">‹</a>
      <div class="detail-title">
        <span class="row-title"><span class=${'glyph is-' + session.status}>${glyph(session.status)}</span> ${sessionTitle(session, this.team(session))}</span>
        <span class="row-meta">${session.status} · ${metaLine(session)}</span>
      </div>
      <div class="detail-actions">
        ${parent ? html`<a class="button small" href=${formatRoute({ view: 'session', id: parent })}>Parent</a>` : null}
        ${stop.ok ? html`<button type="button" class="small danger" disabled=${!online || this.state.busy} onClick=${this.askStop}>Stop</button>` : null}
        ${reopen.ok ? html`<button type="button" class="small" disabled=${!online || this.state.busy} onClick=${() => this.act('reopen')}>Reopen</button>` : null}
        <button type="button" class="small" onClick=${this.copyId}>Copy ID</button>
      </div>
    </header>`;
  }

  renderTabs(session, tab) {
    const tabs = tabsOf(session);
    if (tabs.length < 2) return null;
    return html`<nav class="tabs" role="tablist">
      ${tabs.map((name) => html`<button type="button" role="tab" aria-selected=${name === tab}
        class=${'tab' + (name === tab ? ' is-current' : '')} onClick=${() => this.setState({ tab: name })}>${tabLabels[name]}</button>`)}
    </nav>`;
  }

  renderMessages() {
    const { confirm, changedKey, error, notice } = this.state;
    return html`
      ${confirm ? html`<${Confirm} question=${confirm.question} action=${confirm.action} onYes=${confirm.run}
        onNo=${() => this.setState({ confirm: null })} />` : null}
      ${changedKey ? html`<div class="confirm" role="alert">
        <span>The screen changed. Look again before you send ${labelOf(changedKey)}.</span>
        <button type="button" onClick=${() => this.keys(changedKey, true)}>Send ${labelOf(changedKey)} anyway</button>
        <button type="button" onClick=${() => this.setState({ changedKey: '' })}>Cancel</button>
      </div>` : null}
      ${error ? html`<p class="notice" role="alert">${error}</p>` : null}
      ${notice ? html`<p class="said" role="status">${notice}</p>` : null}`;
  }

  renderCompose(session, tab) {
    const { online } = this.props.context;
    const compose = composeState(session, online, this.state.busy);
    const keyState = keysState(session, online, this.state.busy, this.state.pane);
    return html`<footer class="compose">
      ${this.renderMessages()}
      ${tab === 'screen' ? html`<${KeyBar} state=${keyState} onKey=${this.pressKey} />` : null}
      ${tab === 'screen' && keyState.hint ? html`<p class="hint">${keyState.hint}</p>` : null}
      <form class="message" onSubmit=${this.submit}>
        <textarea rows="2" placeholder="Message" aria-label="Message" enterkeyhint="enter" disabled=${!session.actions.send.ok}
          value=${this.state.text} onInput=${this.setText}></textarea>
        <button type="submit" class="primary" disabled=${!canSubmit(this.state.text, compose)}>Send</button>
      </form>
      ${compose.hint ? html`<p class="hint">${compose.hint}</p>` : null}
    </footer>`;
  }

  render() {
    const session = this.session();
    if (!session) {
      return html`<div class="detail">
        <header class="detail-head"><a class="back" href="#/" aria-label="Back to the tree">‹</a></header>
        <p class="empty">${this.state.error || 'Loading the session…'}</p>
      </div>`;
    }
    const tab = this.tab(session);
    return html`<div class="detail">
      ${this.renderHead(session)}
      ${this.renderTabs(session, tab)}
      <div class="detail-body">
        ${tab === 'screen'
          ? html`<${Screen} pane=${this.state.pane} gone=${this.state.gone} />`
          : html`<${Transcript} lines=${this.state.lines} failure=${this.state.tailFailure} />`}
      </div>
      ${this.renderCompose(session, tab)}
    </div>`;
  }
}
