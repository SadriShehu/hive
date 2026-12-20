import { html, Component } from './lib.js';
import { formatRoute } from './routes.js';
import { failureText } from './api.js';
import { glyph, teamGlyph, teamStatus, teamProgress } from './treelogic.js';
import {
  addressed, reachableRoles, mergeMessages, lastId, visibleMessages, boardRows, boardCount, memberRows, addressOf, sayState, readTarget, taskMeta,
} from './teamlogic.js';
import { Markdown } from './markdown.js';
import { FollowEnd, HeadStart, Menu, MessageBox, Tabs } from './parts.js';

const feedSize = 100;
const teamTabs = [{ name: 'channel', label: 'Channel' }, { name: 'board', label: 'Board' }];

function clock(at) {
  return new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function Members({ rows, onGoal }) {
  return html`<ul class="members">
    <li class="member"><button type="button" onClick=${onGoal}>Goal</button></li>
    ${rows.map((row) => html`<li class=${'member' + (row.left ? ' is-ended' : '')}>
      <a href=${row.sessionId ? formatRoute({ view: 'session', id: row.sessionId }) : undefined}>
        <span class=${'glyph is-' + row.status}>${glyph(row.status)}</span>
        <span class="member-role">${row.role}</span>
        <span class="row-meta">${row.held || [row.tool, row.model].filter(Boolean).join(' · ')}</span>
      </a>
    </li>`)}
  </ul>`;
}

function GoalText({ team, rows, onClose }) {
  return html`<div class="goal-full">
    <button type="button" class="small" onClick=${onClose}>Close the goal</button>
    <h3>Goal</h3>
    <p class="pre">${team.goal || 'No goal.'}</p>
    ${rows.filter((row) => row.prompt).map((row) => html`<h3>${row.role}</h3><p class="pre">${row.prompt}</p>`)}
  </div>`;
}

function Message({ message, waiting }) {
  const side = message.from === 'hive' ? 'hive' : message.from === 'you' ? 'you' : 'member';
  const waits = waiting && waiting.length ? html`<div class="post-waiting">waits for ${waiting.join(', ')}</div>` : null;
  if (side === 'hive') {
    return html`<li class="post is-hive"><span class="post-body">${message.body}</span> <span class="post-time">${clock(message.at)}</span>${waits}</li>`;
  }
  return html`<li class=${'post is-' + side}>
    <div class="post-head">
      <span class="post-from">${addressOf(message)}</span>
      <span class="post-time">${clock(message.at)}</span>
    </div>
    <div class="post-body"><${Markdown} text=${message.body} /></div>
    ${waits}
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
      tab: 'channel', messages: null, waiting: {}, failure: '', text: props.context.drafts.get(props.state.route.id) || '', to: 'all',
      busy: false, notice: '', error: '', goalOpen: false, hideHive: false,
    };
    this.markedUpTo = 0;
    this.wasOnline = false;
    this.feed = null;
    this.setFeed = (feed) => { this.feed = feed; };
    this.setText = (text) => {
      this.props.context.drafts.set(this.props.state.route.id, text);
      this.setState({ text });
    };
    this.setTo = (event) => this.setState({ to: event.target.value });
    this.setTab = (tab) => this.setState({ tab });
    this.setHideHive = (event) => this.setState({ hideHive: event.target.checked });
    this.toggleGoal = () => this.setState({ goalOpen: !this.state.goalOpen });
    this.submit = () => this.say();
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
    const said = addressed(this.state.text, team.members.map((member) => member.role), this.state.to);
    if (!said.text || !sayState(team, this.props.context.online, this.state.busy).enabled) return;
    this.setState({ busy: true, error: '', notice: '' });
    try {
      const answer = await this.props.context.api.say(team.id, said.to, said.text);
      this.props.context.drafts.delete(team.id);
      this.setState({ busy: false, text: '', notice: answer.result || 'sent' });
      if (this.feed) this.feed.toEnd();
      this.load(lastId(this.state.messages || []));
    } catch (failure) {
      this.setState({ busy: false, error: failureText(failure, 'say') });
    }
  }

  renderChannel() {
    if (this.state.failure) return html`<p class="notice">${this.state.failure}</p>`;
    if (!this.state.messages) return html`<p class="empty">Loading the channel…</p>`;
    const messages = visibleMessages(this.state.messages, this.state.hideHive);
    return html`<${FollowEnd} ref=${this.setFeed}>
      ${messages.length
        ? html`<ol class="posts">${messages.map((message) => html`<${Message} key=${message.id} message=${message}
            waiting=${this.state.waiting[message.id]} />`)}</ol>`
        : html`<p class="empty">No messages.</p>`}
    <//>`;
  }

  renderCompose(team) {
    const state = sayState(team, this.props.context.online, this.state.busy);
    const done = team.status === 'done';
    const roles = reachableRoles(team);
    return html`<footer class="compose">
      ${this.state.error ? html`<p class="notice" role="alert">${this.state.error}</p>` : null}
      ${this.state.notice ? html`<p class="said" role="status">${this.state.notice}</p>` : null}
      <${MessageBox} text=${this.state.text} label="Message to the team" disabled=${done}
        canSend=${state.enabled && this.state.text.trim() !== ''} onText=${this.setText} onSend=${this.submit}>
        <select class="to" aria-label="To" disabled=${done} value=${roles.includes(this.state.to) ? this.state.to : 'all'} onChange=${this.setTo}>
          <option value="all">Everyone</option>
          ${roles.map((role) => html`<option value=${role}>${role}</option>`)}
        </select>
      <//>
      ${state.hint ? html`<p class="hint">${state.hint}</p>` : null}
    </footer>`;
  }

  render() {
    const { context, state } = this.props;
    const team = this.team();
    const start = html`<${HeadStart} context=${context} list=${formatRoute({ view: state.list || 'tree' })} />`;
    if (!team) {
      return html`<div class="detail">
        <header class="detail-head">${start}</header>
        <p class="empty">hive has no team with this ID in the tree.</p>
      </div>`;
    }
    const rows = memberRows(team, state.sessions);
    const { tab, goalOpen, hideHive } = this.state;
    return html`<div class="detail">
      <header class="detail-head">
        ${start}
        <div class="detail-title">
          <span class="row-title"><span class=${'glyph is-' + teamStatus(team, state.sessions)}>${teamGlyph}</span> ${team.name}</span>
          <span class="row-meta">${teamProgress(team)}${team.paused ? ' · paused' : ''}${team.lead ? ' · led by ' + team.lead : ''}</span>
        </div>
        <${Tabs} tabs=${teamTabs} current=${tab} onTab=${this.setTab} />
        <div class="detail-actions">
          <${Menu} label="More" marked=${hideHive} items=${[{ label: 'Hide the posts of hive', checked: hideHive, run: this.setHideHive }]} />
        </div>
      </header>
      ${goalOpen ? html`<${GoalText} team=${team} rows=${rows} onClose=${this.toggleGoal} />` : html`<${Members} rows=${rows} onGoal=${this.toggleGoal} />`}
      <div class="detail-body">${tab === 'channel' ? this.renderChannel() : html`<${Board} tasks=${team.tasks} teamId=${team.id} api=${context.api} />`}</div>
      ${tab === 'channel' ? this.renderCompose(team) : null}
    </div>`;
  }
}
