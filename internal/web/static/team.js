import { html, Component } from './lib.js';
import { formatRoute } from './routes.js';
import { failureText } from './api.js';
import { glyph, teamGlyph, teamStatus, teamProgress } from './treelogic.js';
import {
  parseSay, mergeMessages, lastId, visibleMessages, boardRows, boardCount, memberRows, addressOf, sayState, firstLine, readTarget, taskMeta,
} from './teamlogic.js';

const feedSize = 100;

function clock(at) {
  return new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function Members({ rows }) {
  return html`<ul class="members">
    ${rows.map((row) => html`<li class=${'member' + (row.left ? ' is-ended' : '')}>
      <a href=${row.sessionId ? formatRoute({ view: 'session', id: row.sessionId }) : undefined}>
        <span class=${'glyph is-' + row.status}>${glyph(row.status)}</span>
        <span class="member-role">${row.role}</span>
        <span class="row-meta">${row.held || [row.tool, row.model].filter(Boolean).join(' · ')}</span>
      </a>
    </li>`)}
  </ul>`;
}

function Goal({ team, rows, open, onToggle }) {
  if (!open) {
    return html`<button type="button" class="goal" onClick=${onToggle}>
      <span class="goal-line">${firstLine(team.goal) || 'No goal.'}</span><span class="goal-more">goal</span>
    </button>`;
  }
  return html`<div class="goal-full">
    <button type="button" class="small" onClick=${onToggle}>Close the goal</button>
    <h3>Goal</h3>
    <p class="pre">${team.goal}</p>
    ${rows.filter((row) => row.prompt).map((row) => html`<h3>${row.role}</h3><p class="pre">${row.prompt}</p>`)}
  </div>`;
}

function Message({ message, waiting }) {
  return html`<li class=${'post is-' + (message.from === 'hive' ? 'hive' : message.from === 'you' ? 'you' : 'member')}>
    <div class="post-head">
      <span class="post-from">${addressOf(message)}</span>
      <span class="post-time">${clock(message.at)}</span>
    </div>
    <div class="post-body">${message.body}</div>
    ${waiting && waiting.length ? html`<div class="post-waiting">waits for ${waiting.join(', ')}</div>` : null}
  </li>`;
}

class Task extends Component {
  constructor(props) {
    super(props);
    this.state = { open: false, full: '', failure: '', loading: false };
    this.toggle = () => this.toggleBody();
  }

  async toggleBody() {
    const { task, teamId, api } = this.props;
    if (this.state.open) {
      this.setState({ open: false });
      return;
    }
    this.setState({ open: true, failure: '' });
    if (!task.body_more || this.state.full) return;
    this.setState({ loading: true });
    try {
      const whole = await api.task(teamId, task.n);
      this.setState({ full: whole.body || '', loading: false });
    } catch (failure) {
      this.setState({ failure: failure.message, loading: false });
    }
  }

  render() {
    const { task } = this.props;
    const { open, full, failure, loading } = this.state;
    return html`<li class=${'task is-' + task.status}>
      <div class="task-head">
        <span class="task-n">#${task.n}</span>
        <span class="task-title">${task.title}</span>
      </div>
      <div class="row-meta">${taskMeta(task)}</div>
      ${task.note ? html`<div class="task-note">${task.note}</div>` : null}
      ${task.body ? html`<button type="button" class="small task-more" aria-expanded=${open} onClick=${this.toggle}>
        ${open ? 'Hide the text' : 'Show the text'}
      </button>` : null}
      ${open ? html`<div class="task-body pre">${full || task.body}${loading ? ' …' : ''}</div>` : null}
      ${open && failure ? html`<p class="notice">${failure}</p>` : null}
    </li>`;
  }
}

function Board({ tasks, teamId, api }) {
  if (!tasks.length) return html`<p class="empty">The board has no tasks.</p>`;
  return html`<div class="board">
    <p class="board-count">${boardCount(tasks)} · the board is read-only here</p>
    <ul class="tasks">
      ${boardRows(tasks).map((task) => html`<${Task} key=${task.n} task=${task} teamId=${teamId} api=${api} />`)}
    </ul>
  </div>`;
}

export class TeamView extends Component {
  constructor(props) {
    super(props);
    this.state = {
      tab: 'channel', messages: null, waiting: {}, failure: '', text: '', busy: false, notice: '', error: '',
      goalOpen: false, hideHive: false,
    };
    this.markedUpTo = 0;
    this.wasOnline = false;
    this.feedBox = null;
    this.stickToEnd = true;
    this.setFeedBox = (element) => { this.feedBox = element; };
    this.noteScroll = () => {
      const box = this.feedBox;
      if (box) this.stickToEnd = box.scrollHeight - box.scrollTop - box.clientHeight < 60;
    };
    this.setText = (event) => this.setState({ text: event.target.value });
    this.setHideHive = (event) => this.setState({ hideHive: event.target.checked });
    this.toggleGoal = () => this.setState({ goalOpen: !this.state.goalOpen });
    this.submit = (event) => {
      event.preventDefault();
      this.say();
    };
    this.onFeed = (feed) => {
      if (feed.team === this.props.state.route.id) this.add(feed.messages, {}, false);
    };
    this.onVisibility = () => this.markRead();
  }

  team() {
    return this.props.state.teams.find((item) => item.id === this.props.state.route.id);
  }

  componentDidMount() {
    this.stopFeed = this.props.context.bus.on('feed', this.onFeed);
    document.addEventListener('visibilitychange', this.onVisibility);
    this.wasOnline = this.props.context.online;
    this.load(0);
  }

  componentDidUpdate() {
    const online = this.props.context.online;
    if (online && !this.wasOnline && this.state.messages) this.load(lastId(this.state.messages));
    this.wasOnline = online;
    if (this.stickToEnd && this.feedBox) this.feedBox.scrollTop = this.feedBox.scrollHeight;
    this.markRead();
  }

  componentWillUnmount() {
    this.stopFeed();
    document.removeEventListener('visibilitychange', this.onVisibility);
  }

  async load(after) {
    try {
      const feed = await this.props.context.api.feed(this.props.state.route.id, after ? { after } : { n: feedSize });
      this.add(feed.messages, feed.waiting || {}, true);
    } catch (failure) {
      if (!this.state.messages) this.setState({ failure: failure.message });
    }
  }

  add(messages, waiting, replaceWaiting) {
    this.setState({
      messages: mergeMessages(this.state.messages || [], messages),
      waiting: replaceWaiting ? waiting : this.state.waiting,
      failure: '',
    });
  }

  markRead() {
    const upTo = readTarget({
      messages: this.state.messages,
      channelOpen: this.state.tab === 'channel',
      visible: document.visibilityState === 'visible',
      online: this.props.context.online,
      markedUpTo: this.markedUpTo,
    });
    if (!upTo) return;
    this.markedUpTo = upTo;
    this.props.context.api.read(this.props.state.route.id, upTo).catch((failure) => {
      if (failure.code !== 'no_answer') this.markedUpTo = 0;
    });
  }

  async say() {
    const team = this.team();
    const said = parseSay(this.state.text, team.members.map((member) => member.role));
    if (!said.text || !sayState(team, this.props.context.online, this.state.busy).enabled) return;
    this.setState({ busy: true, error: '', notice: '' });
    try {
      const answer = await this.props.context.api.say(team.id, said.to, said.text);
      this.stickToEnd = true;
      this.setState({ busy: false, text: '', notice: answer.result || 'sent' });
      this.load(lastId(this.state.messages || []));
    } catch (failure) {
      this.setState({ busy: false, error: failureText(failure, 'say') });
    }
  }

  renderChannel() {
    if (this.state.failure) return html`<p class="notice">${this.state.failure}</p>`;
    if (!this.state.messages) return html`<p class="empty">Loading the channel…</p>`;
    const messages = visibleMessages(this.state.messages, this.state.hideHive);
    return html`<div class="feed" ref=${this.setFeedBox} onScroll=${this.noteScroll}>
      <label class="feed-switch"><input type="checkbox" checked=${this.state.hideHive} onChange=${this.setHideHive} /> Hide posts of hive</label>
      ${messages.length
        ? html`<ol class="posts">${messages.map((message) => html`<${Message} key=${message.id} message=${message}
            waiting=${this.state.waiting[message.id]} />`)}</ol>`
        : html`<p class="empty">No messages.</p>`}
    </div>`;
  }

  renderCompose(team) {
    const state = sayState(team, this.props.context.online, this.state.busy);
    return html`<footer class="compose">
      ${this.state.error ? html`<p class="notice" role="alert">${this.state.error}</p>` : null}
      ${this.state.notice ? html`<p class="said" role="status">${this.state.notice}</p>` : null}
      <form class="message" onSubmit=${this.submit}>
        <textarea rows="2" placeholder="Message to the team" aria-label="Message to the team" disabled=${team.status === 'done'}
          value=${this.state.text} onInput=${this.setText}></textarea>
        <button type="submit" class="primary" disabled=${!state.enabled || !this.state.text.trim()}>Send</button>
      </form>
      <p class="hint">${state.hint}</p>
    </footer>`;
  }

  render() {
    const team = this.team();
    if (!team) {
      return html`<div class="detail">
        <header class="detail-head"><a class="back" href="#/" aria-label="Back to the tree">‹</a></header>
        <p class="empty">hive has no team with this ID in the tree.</p>
      </div>`;
    }
    const rows = memberRows(team, this.props.state.sessions);
    const tab = this.state.tab;
    const tabButton = (name, label) => html`<button type="button" role="tab" aria-selected=${tab === name}
      class=${'tab' + (tab === name ? ' is-current' : '')} onClick=${() => this.setState({ tab: name })}>${label}</button>`;
    return html`<div class="detail">
      <header class="team-head">
        <div class="detail-head">
          <a class="back" href="#/" aria-label="Back to the tree">‹</a>
          <div class="detail-title">
            <span class="row-title"><span class=${'glyph is-' + teamStatus(team, this.props.state.sessions)}>${teamGlyph}</span> ${team.name}</span>
            <span class="row-meta">${teamProgress(team)}${team.paused ? ' · paused' : ''}${team.lead ? ' · led by ' + team.lead : ''}</span>
          </div>
        </div>
        <${Goal} team=${team} rows=${rows} open=${this.state.goalOpen} onToggle=${this.toggleGoal} />
        ${this.state.goalOpen ? null : html`<${Members} rows=${rows} />`}
      </header>
      <nav class="tabs" role="tablist">${tabButton('channel', 'Channel')}${tabButton('board', 'Board')}</nav>
      <div class="detail-body">${tab === 'channel' ? this.renderChannel() : html`<${Board} tasks=${team.tasks} teamId=${team.id} api=${this.props.context.api} />`}</div>
      ${tab === 'channel' ? this.renderCompose(team) : null}
    </div>`;
  }
}
