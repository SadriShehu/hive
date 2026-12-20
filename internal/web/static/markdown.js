import { html, Component } from './lib.js';

const fence = /^\s*(```+|~~~+)\s*([\w+#.-]*)\s*$/;
const heading = /^(#{1,6})\s+(.+?)\s*#*\s*$/;
const rule = /^\s*([-*_])(\s*\1){2,}\s*$/;
const quote = /^\s*>\s?(.*)$/;
const item = /^(\s*)([-*+]|\d{1,4}[.)])\s+(.*)$/;
const tableRule = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
const inlineMark = /(`+)([^`]|[^`][\s\S]*?[^`])\1(?!`)|\*\*([^\s*](?:[\s\S]*?[^\s])?)\*\*|~~([^\s~](?:[\s\S]*?[^\s])?)~~|\*([^\s*](?:[^*]*?[^\s*])?)\*(?!\*)|\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"])/;

function cellsOf(line) {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((cell) => cell.trim());
}

function startsABlock(lines, at) {
  const line = lines[at];
  return fence.test(line) || heading.test(line) || rule.test(line) || quote.test(line) || item.test(line) || startsATable(lines, at);
}

function startsATable(lines, at) {
  return lines[at].includes('|') && at + 1 < lines.length && lines[at + 1].includes('|') && tableRule.test(lines[at + 1]);
}

export function parseBlocks(text) {
  const lines = String(text || '').replace(/\r\n?/g, '\n').split('\n');
  const blocks = [];
  let at = 0;
  while (at < lines.length) {
    const line = lines[at];
    if (!line.trim()) {
      at += 1;
      continue;
    }
    const opened = fence.exec(line);
    if (opened) {
      const body = [];
      at += 1;
      while (at < lines.length && !(lines[at].trim().startsWith(opened[1]) && !lines[at].trim().slice(opened[1].length).trim())) {
        body.push(lines[at]);
        at += 1;
      }
      at += 1;
      blocks.push({ type: 'code', text: body.join('\n') });
      continue;
    }
    const title = heading.exec(line);
    if (title) {
      blocks.push({ type: 'heading', level: title[1].length, text: title[2] });
      at += 1;
      continue;
    }
    if (rule.test(line)) {
      blocks.push({ type: 'rule' });
      at += 1;
      continue;
    }
    if (quote.test(line)) {
      const body = [];
      while (at < lines.length && quote.test(lines[at])) {
        body.push(quote.exec(lines[at])[1]);
        at += 1;
      }
      blocks.push({ type: 'quote', text: body.join('\n') });
      continue;
    }
    if (startsATable(lines, at)) {
      const head = cellsOf(line);
      const rows = [];
      at += 2;
      while (at < lines.length && lines[at].includes('|') && lines[at].trim()) {
        rows.push(cellsOf(lines[at]));
        at += 1;
      }
      blocks.push({ type: 'table', head, rows });
      continue;
    }
    if (item.test(line)) {
      const items = [];
      while (at < lines.length) {
        const found = item.exec(lines[at]);
        if (found) {
          items.push({ depth: Math.min(4, Math.floor(found[1].length / 2)), mark: /\d/.test(found[2]) ? found[2].replace(')', '.') : '•', text: found[3] });
        } else if (lines[at].trim() && /^\s+/.test(lines[at]) && !fence.test(lines[at])) {
          items[items.length - 1].text += '\n' + lines[at].trim();
        } else if (lines[at].trim() || at + 1 >= lines.length || !item.test(lines[at + 1])) {
          break;
        }
        at += 1;
      }
      blocks.push({ type: 'list', items });
      continue;
    }
    const body = [line];
    at += 1;
    while (at < lines.length && lines[at].trim() && !startsABlock(lines, at)) {
      body.push(lines[at]);
      at += 1;
    }
    blocks.push({ type: 'text', text: body.join('\n') });
  }
  return blocks;
}

export function parseInline(text) {
  const parts = [];
  let rest = String(text || '');
  while (rest) {
    const found = inlineMark.exec(rest);
    if (!found) break;
    if (found.index) parts.push({ type: 'text', text: rest.slice(0, found.index) });
    const [whole, , code, strong, strike, em, label, target, address] = found;
    if (code !== undefined) parts.push({ type: 'code', text: code });
    else if (strong !== undefined) parts.push({ type: 'strong', parts: parseInline(strong) });
    else if (strike !== undefined) parts.push({ type: 'strike', parts: parseInline(strike) });
    else if (em !== undefined) parts.push({ type: 'em', parts: parseInline(em) });
    else parts.push({ type: 'link', text: label || address, url: target || address });
    rest = rest.slice(found.index + whole.length);
  }
  if (rest) parts.push({ type: 'text', text: rest });
  return parts;
}

export function linkHost(part) {
  if (part.text === part.url) return '';
  try {
    return new URL(part.url).host;
  } catch {
    return part.url;
  }
}

function inline(parts) {
  return parts.map((part) => {
    if (part.type === 'code') return html`<code>${part.text}</code>`;
    if (part.type === 'strong') return html`<strong>${inline(part.parts)}</strong>`;
    if (part.type === 'em') return html`<em>${inline(part.parts)}</em>`;
    if (part.type === 'strike') return html`<s>${inline(part.parts)}</s>`;
    if (part.type === 'link') {
      const host = linkHost(part);
      return html`<a href=${part.url} target="_blank" rel="noopener noreferrer">${part.text}</a>${host ? html`<span class="md-host"> (${host})</span>` : null}`;
    }
    return part.text;
  });
}

const spans = (text) => inline(parseInline(text));

function block(entry) {
  if (entry.type === 'code') return html`<pre class="md-code"><code>${entry.text}</code></pre>`;
  if (entry.type === 'heading') return html`<p class=${'md-heading is-' + Math.min(entry.level, 4)} role="heading" aria-level=${entry.level + 1}>${spans(entry.text)}</p>`;
  if (entry.type === 'rule') return html`<hr />`;
  if (entry.type === 'quote') return html`<blockquote>${spans(entry.text)}</blockquote>`;
  if (entry.type === 'table') {
    return html`<div class="md-table"><table>
      <thead><tr>${entry.head.map((cell) => html`<th>${spans(cell)}</th>`)}</tr></thead>
      <tbody>${entry.rows.map((row) => html`<tr>${row.map((cell) => html`<td>${spans(cell)}</td>`)}</tr>`)}</tbody>
    </table></div>`;
  }
  if (entry.type === 'list') {
    return html`<ul class="md-list">${entry.items.map((line) => html`<li class=${'md-item depth-' + line.depth}>
      <span class="md-mark">${line.mark}</span><span class="md-words">${spans(line.text)}</span></li>`)}</ul>`;
  }
  return html`<p>${spans(entry.text)}</p>`;
}

export class Markdown extends Component {
  shouldComponentUpdate(next) {
    return next.text !== this.props.text;
  }

  render() {
    return html`<div class="md">${parseBlocks(this.props.text).map(block)}</div>`;
  }
}
