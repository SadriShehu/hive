import { html, Component } from './lib.js';

const nearTheEnd = 60;

export class FollowEnd extends Component {
  constructor(props) {
    super(props);
    this.state = { away: false };
    this.box = null;
    this.setBox = (element) => { this.box = element; };
    this.onScroll = () => {
      const away = this.box.scrollHeight - this.box.scrollTop - this.box.clientHeight > nearTheEnd;
      if (away !== this.state.away) this.setState({ away });
    };
    this.toEnd = () => {
      this.state.away = false;
      this.settle();
      this.forceUpdate();
    };
  }

  componentDidMount() {
    this.settle();
    this.sizes = new ResizeObserver(() => this.settle());
    this.sizes.observe(this.box);
  }

  componentDidUpdate() {
    this.settle();
  }

  componentWillUnmount() {
    this.sizes.disconnect();
  }

  settle() {
    if (this.box && !this.state.away) this.box.scrollTop = this.box.scrollHeight;
  }

  render() {
    return html`<div class="follow">
      <div class="follow-box" ref=${this.setBox} onScroll=${this.onScroll}>${this.props.children}</div>
      ${this.state.away ? html`<button type="button" class="to-end" aria-label="Go to the latest" onClick=${this.toEnd}>↓</button>` : null}
    </div>`;
  }
}

export class Menu extends Component {
  constructor(props) {
    super(props);
    this.state = { open: false };
    this.root = null;
    this.setRoot = (element) => { this.root = element; };
    this.toggle = () => this.setState({ open: !this.state.open });
    this.close = () => this.setState({ open: false });
    this.onOutside = (event) => {
      if (this.state.open && this.root && !this.root.contains(event.target)) this.close();
    };
    this.onKey = (event) => {
      if (this.state.open && event.key === 'Escape') this.close();
    };
  }

  componentDidMount() {
    document.addEventListener('pointerdown', this.onOutside);
    document.addEventListener('keydown', this.onKey);
  }

  componentWillUnmount() {
    document.removeEventListener('pointerdown', this.onOutside);
    document.removeEventListener('keydown', this.onKey);
  }

  render() {
    const { label, marked, items } = this.props;
    const choose = (item) => {
      this.close();
      item.run();
    };
    return html`<div class="menu" ref=${this.setRoot}>
      <button type="button" class=${'icon' + (marked ? ' is-marked' : '')} aria-label=${label} aria-expanded=${this.state.open} onClick=${this.toggle}>⋯</button>
      ${this.state.open ? html`<div class="menu-list">
        ${items.map((item) => {
          if ('checked' in item) return html`<label class="menu-item"><input type="checkbox" checked=${item.checked} onChange=${item.run} /> ${item.label}</label>`;
          if (item.href) return html`<a class="menu-item" href=${item.href} onClick=${this.close}>${item.label}</a>`;
          return html`<button type="button" class="menu-item" onClick=${() => choose(item)}>${item.label}</button>`;
        })}
      </div>` : null}
    </div>`;
  }
}

export function Tabs({ tabs, current, onTab }) {
  if (tabs.length < 2) return null;
  return html`<div class="tabs" role="tablist">
    ${tabs.map((tab) => html`<button type="button" role="tab" aria-selected=${tab.name === current}
      class=${'tab' + (tab.name === current ? ' is-current' : '')} onClick=${() => onTab(tab.name)}>${tab.label}</button>`)}
  </div>`;
}

export function HeadStart({ context, list }) {
  const { store } = context;
  const wide = Boolean(store && store.get().wide);
  return html`
    <a class="back" href=${list} aria-label="Back to the list">‹</a>
    ${store ? html`<button type="button" class="icon pane-toggle" aria-label=${wide ? 'Show the list' : 'Hide the list'} aria-pressed=${wide}
      onClick=${() => store.set({ wide: !wide })}>${wide ? '⇥' : '⇤'}</button>` : null}`;
}

export class MessageBox extends Component {
  constructor(props) {
    super(props);
    this.field = null;
    this.setField = (element) => { this.field = element; };
    this.onInput = (event) => this.props.onText(event.target.value);
    this.onSubmit = (event) => {
      event.preventDefault();
      this.props.onSend();
    };
    this.onKey = (event) => {
      if (event.key !== 'Enter' || !(event.metaKey || event.ctrlKey) || event.isComposing) return;
      event.preventDefault();
      if (this.props.canSend) this.props.onSend();
    };
  }

  componentDidMount() {
    this.grow();
  }

  componentDidUpdate(before) {
    if (before.text !== this.props.text) this.grow();
  }

  grow() {
    if (!this.field) return;
    const border = this.field.offsetHeight - this.field.clientHeight;
    this.field.style.height = 'auto';
    this.field.style.height = this.field.scrollHeight + border + 'px';
  }

  render() {
    const { text, label, disabled, canSend, children } = this.props;
    return html`<form class="message" onSubmit=${this.onSubmit}>
      ${children}
      <textarea rows="1" ref=${this.setField} placeholder="Message" aria-label=${label} enterkeyhint="enter" disabled=${disabled}
        value=${text} onInput=${this.onInput} onKeyDown=${this.onKey}></textarea>
      <button type="submit" class="primary" disabled=${!canSend}>Send</button>
    </form>`;
  }
}
