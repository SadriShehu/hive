import { html, Component } from './lib.js';
import { formatRoute } from './routes.js';
import { paneEventsUrl, failureText } from './api.js';
import { parseAnsi } from './ansi.js';
import { glyph, sessionTitle } from './treelogic.js';
import {
  keyBar, labelOf, tabsOf, defaultTab, composeState, keysState, canSubmit, fitFontSize, metaLine, clockWithSeconds,
  screenModes, defaultScreenMode, screenModeHint, isRule, withoutBoxEnd, transcriptItems, statusWord,
} from './sessionlogic.js';
import { choicesOf } from './promptlogic.js';
import { Markdown } from './markdown.js';
import { FollowEnd, HeadStart, Menu, MessageBox, Tabs } from './parts.js';

const tailLines = 200;
const tailEvery = 5000;
const screenPadding = 16;
const nearTheEnd = 40;
const tabLabels = { screen: 'Screen', transcript: 'Transcript' };

function colorStyle(part) {
  if (!part.color && !part.background) return undefined;
  return { color: part.color || undefined, backgroundColor: part.background || undefined };
}

function ScreenLine({ line, wrap }) {
  const shown = wrap ? withoutBoxEnd(line) : line;
  return html`<div class=${'screen-line' + (wrap && isRule(line) ? ' is-rule' : '')}>${shown.length
    ? shown.map((part) => html`<span class=${part.className} style=${colorStyle(part)}>${part.text}</span>`)
    : ' '}</div>`;
}

class ScreenText extends Component {
  shouldComponentUpdate(next) {
    return next.text !== this.props.text || next.mode !== this.props.mode || next.size !== this.props.size;
  }

  render() {
    const { text, mode, size } = this.props;
    return html`<pre class=${'screen is-' + mode} style=${size ? { fontSize: size + 'px' } : undefined}>
      ${parseAnsi(text).map((line) => html`<${ScreenLine} line=${line} wrap=${mode === 'wrap'} />`)}</pre>`;
  }
}

class Screen extends Component {
  constructor(props) {
    super(props);
    this.state = { mode: '', outer: 0 };
    this.box = null;
    this.placedFor = '';
    this.atEnd = true;
    this.sizes = new ResizeObserver(() => this.measure());
    this.setBox = (element) => {
      if (this.box) this.sizes.unobserve(this.box);
      this.box = element;
      if (element) this.sizes.observe(element);
    };
    this.onScroll = () => {
      this.atEnd = this.box.scrollHeight - this.box.scrollTop - this.box.clientHeight < nearTheEnd;
    };
  }

  measure() {
    if (!this.box) return;
    if (this.box.clientWidth !== this.state.outer) this.setState({ outer: this.box.clientWidth });
    this.keepTheEnd();
  }

  width() {
    const outer = this.state.outer || (this.box ? this.box.clientWidth : document.documentElement.clientWidth);
    return Math.max(0, outer - screenPadding);
  }

  mode() {
    return this.state.mode || defaultScreenMode(this.width(), this.props.pane.cols);
  }

  componentDidMount() {
    this.place();
  }

  componentDidUpdate() {
    this.place();
  }

  componentWillUnmount() {
    this.sizes.disconnect();
  }

  keepTheEnd() {
    if (this.atEnd) this.box.scrollTop = this.box.scrollHeight;
  }

  place() {
    if (!this.box || !this.props.pane) return;
    const mode = this.mode();
    if (this.placedFor !== mode) {
      this.placedFor = mode;
      this.atEnd = true;
      this.box.scrollLeft = 0;
    }
    this.keepTheEnd();
  }

  render() {
    const { pane, gone } = this.props;
    if (gone) return html`<p class="empty">${gone}</p>`;
    if (!pane) return html`<p class="empty">Loading the screen…</p>`;
    const mode = this.mode();
    const width = this.width();
    const hint = screenModeHint(mode, width, pane.cols);
    return html`<div class="screen-wrap">
      <div class="screen-bar">
        <span class="screen-at">${pane.cols}×${pane.rows} · ${clockWithSeconds(pane.at)}</span>
        <span class="screen-modes" role="group" aria-label="Width of the screen">
          ${screenModes.map((item) => html`<button type="button" aria-pressed=${item.mode === mode}
            class=${'small' + (item.mode === mode ? ' is-current' : '')} onClick=${() => this.setState({ mode: item.mode })}>${item.label}</button>`)}
        </span>
      </div>
      ${hint ? html`<p class="hint screen-hint">${hint}</p>` : null}
      <div class="screen-box" ref=${this.setBox} onScroll=${this.onScroll}>
        <${ScreenText} text=${pane.text} mode=${mode} size=${mode === 'fit' ? fitFontSize(width, pane.cols) : 0} />
      </div>
    </div>`;
  }
}

function Steps({ steps }) {
  if (steps.length === 1) return html`<div class="line-text">${steps[0]}</div>`;
  return html`<details class="steps">
    <summary><span class="steps-count">${steps.length} steps</span><span class="steps-last">${steps[steps.length - 1]}</span></summary>
    <ol>${steps.map((step) => html`<li class="line-text">${step}</li>`)}</ol>
  </details>`;
}

function TranscriptItem({ item }) {
  if (item.role === 'tool') return html`<li class="line is-tool"><${Steps} steps=${item.steps} /></li>`;
  return html`<li class=${'line is-' + item.role}>
    <span class="unseen">${item.role === 'user' ? 'You' : 'Agent'}: </span>
    ${item.role === 'user' ? html`<div class="line-text">${item.text}</div>` : html`<${Markdown} text=${item.text} />`}
  </li>`;
}

class Transcript extends Component {
  shouldComponentUpdate(next) {
    return next.lines !== this.props.lines || next.failure !== this.props.failure;
  }

  render() {
    const { lines, failure } = this.props;
    if (failure) return html`<p class="notice">${failure}</p>`;
    if (!lines) return html`<p class="empty">Loading the transcript…</p>`;
    if (!lines.length) return html`<p class="empty">The tool recorded nothing yet.</p>`;
    return html`<${FollowEnd}><ol class="transcript">
      ${transcriptItems(lines).map((item) => html`<${TranscriptItem} key=${item.key} item=${item} />`)}
    </ol><//>`;
  }
}

function Choices({ choices, enabled, onKey }) {
  if (!choices.length) return null;
  return html`<div class="choices" role="group" aria-label="Answers on the screen">
    ${choices.map((choice) => html`<button type="button" class=${'choice' + (choice.current ? ' is-current' : '')} disabled=${!enabled}
      onClick=${() => onKey({ key: choice.key })}><span class="choice-key">${choice.key}</span><span class="choice-label">${choice.label}</span></button>`)}
  </div>`;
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
      tab: '', pane: null, gone: '', lines: null, tailFailure: '', text: props.context.drafts.get(props.state.route.id) || '', busy: false, notice: '', error: '',
      confirm: null, changedKey: '', older: null,
    };
    this.paneStream = null;
    this.tailStamp = 0;
    this.tailTimer = null;
    this.followVisibility = () => this.syncStreams();
    this.setText = (text) => {
      this.props.context.drafts.set(this.props.state.route.id, text);
      this.setState({ text });
    };
    this.submit = () => this.send();
    this.setTab = (tab) => this.setState({ tab });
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
      this.props.context.drafts.delete(session.id);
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

  list() {
    return formatRoute({ view: this.props.state.list || 'tree' });
  }

  renderHead(session, tab) {
    const { online } = this.props.context;
    const { stop, reopen } = session.actions;
    const parent = session.kind === 'internal' && session.parent_id;
    const items = [{ label: 'Copy ID', run: this.copyId }];
    if (parent) items.unshift({ label: 'Open the parent', href: formatRoute({ view: 'session', id: parent }) });
    return html`<header class="detail-head">
      <${HeadStart} context=${this.props.context} list=${this.list()} />
      <div class="detail-title">
        <span class="row-title"><span class=${'glyph is-' + session.status}>${glyph(session.status)}</span> ${sessionTitle(session, this.team(session))}</span>
        <span class="row-meta">${statusWord(session.status)} · ${metaLine(session)}</span>
      </div>
      <${Tabs} tabs=${tabsOf(session).map((name) => ({ name, label: tabLabels[name] }))} current=${tab} onTab=${this.setTab} />
      <div class="detail-actions">
        ${stop.ok ? html`<button type="button" class="small danger" disabled=${!online || this.state.busy} onClick=${this.askStop}>Stop</button>` : null}
        ${reopen.ok ? html`<button type="button" class="small" disabled=${!online || this.state.busy} onClick=${() => this.act('reopen')}>Reopen</button>` : null}
        <${Menu} label="More" items=${items} />
      </div>
    </header>`;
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
    const waits = session.status === 'attention';
    const choices = tab === 'screen' && waits && this.state.pane && !this.state.changedKey ? choicesOf(this.state.pane.text) : [];
    return html`<footer class="compose">
      ${this.renderMessages()}
      ${waits && tab === 'transcript' && tabsOf(session).includes('screen')
        ? html`<button type="button" class="ask" onClick=${() => this.setTab('screen')}>◆ It waits for your answer. Open the screen.</button>` : null}
      <${Choices} choices=${choices} enabled=${keyState.enabled} onKey=${this.pressKey} />
      ${tab === 'screen' ? html`<${KeyBar} state=${keyState} onKey=${this.pressKey} />` : null}
      ${tab === 'screen' && keyState.hint ? html`<p class="hint">${keyState.hint}</p>` : null}
      <${MessageBox} text=${this.state.text} label="Message" disabled=${!session.actions.send.ok}
        canSend=${canSubmit(this.state.text, compose)} onText=${this.setText} onSend=${this.submit} />
      ${compose.hint ? html`<p class="hint">${compose.hint}</p>` : null}
    </footer>`;
  }

  render() {
    const session = this.session();
    if (!session) {
      return html`<div class="detail">
        <header class="detail-head"><${HeadStart} context=${this.props.context} list=${this.list()} /></header>
        <p class="empty">${this.state.error || 'Loading the session…'}</p>
      </div>`;
    }
    const tab = this.tab(session);
    return html`<div class="detail">
      ${this.renderHead(session, tab)}
      <div class="detail-body">
        ${tab === 'screen'
          ? html`<${Screen} pane=${this.state.pane} gone=${this.state.gone} />`
          : html`<${Transcript} lines=${this.state.lines} failure=${this.state.tailFailure} />`}
      </div>
      ${this.renderCompose(session, tab)}
    </div>`;
  }
}
