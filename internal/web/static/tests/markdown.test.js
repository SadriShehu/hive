import { test, equal } from './harness.js';
import { html, render } from '../lib.js';
import { Markdown, parseBlocks, parseInline, linkHost } from '../markdown.js';

const types = (text) => parseBlocks(text).map((block) => block.type);

test('markdown: a reply splits into its blocks', () => {
  equal(types('## Found\n\nText\nmore\n- one\n- two\n\n> said\n\n---\n```ts\nconst a = 1;\n```'),
    ['heading', 'text', 'list', 'quote', 'rule', 'code']);
  equal(parseBlocks('Text\nmore')[0].text, 'Text\nmore');
  equal([types(''), types(undefined)], [[], []]);
});

test('markdown: a code block keeps its text, also when the end is not there yet', () => {
  equal(parseBlocks('```go\nif a {\n\n  # b\n}\n```\nafter'), [{ type: 'code', text: 'if a {\n\n  # b\n}' }, { type: 'text', text: 'after' }]);
  equal(parseBlocks('```\nopen'), [{ type: 'code', text: 'open' }]);
  equal(parseBlocks('````\n```\n````'), [{ type: 'code', text: '```' }]);
});

test('markdown: a list keeps its numbers, its depth and the lines that belong to an item', () => {
  equal(parseBlocks('1. a\n   more\n  - b\n\n2) c')[0].items, [
    { depth: 0, mark: '1.', text: 'a\nmore' }, { depth: 1, mark: '•', text: 'b' }, { depth: 0, mark: '2.', text: 'c' },
  ]);
});

test('markdown: a table needs its rule line', () => {
  equal(parseBlocks('| a | b |\n|---|:-:|\n| 1 | 2 |'), [{ type: 'table', head: ['a', 'b'], rows: [['1', '2']] }]);
  equal(types('a | b\nc | d'), ['text']);
});

test('markdown: marks inside a line', () => {
  const shape = (text) => parseInline(text).map((part) => part.type + ':' + (part.text || part.parts.map((inner) => inner.text).join('')));
  equal(shape('a **b** `c*d*` *e* ~~f~~'), ['text:a ', 'strong:b', 'text: ', 'code:c*d*', 'text: ', 'em:e', 'text: ', 'strike:f']);
  equal(shape('2 * 3 * 4 and snake_case_name and **open'), ['text:2 * 3 * 4 and snake_case_name and **open']);
});

test('markdown: only http links open, and a link with other words shows its host', () => {
  equal(parseInline('[docs](https://a.dev/x)'), [{ type: 'link', text: 'docs', url: 'https://a.dev/x' }]);
  equal(parseInline('[x](javascript:alert(1))').map((part) => part.type), ['text']);
  equal(parseInline('see https://a.dev/x.').map((part) => part.text), ['see ', 'https://a.dev/x', '.']);
  equal([linkHost({ text: 'docs', url: 'https://a.dev/x' }), linkHost({ text: 'https://a.dev', url: 'https://a.dev' })], ['a.dev', '']);
});

test('markdown: markup in the text stays text in every block', () => {
  const hostile = '<img src=x onerror=alert(1)>';
  const box = document.createElement('div');
  render(html`<${Markdown} text=${['# ' + hostile, hostile, '- ' + hostile, '> ' + hostile, '`' + hostile + '`', '**' + hostile + '**', '|' + hostile + '|b|\n|---|---|\n|1|' + hostile + '|', '```\n' + hostile + '\n```'].join('\n\n')} />`, box);
  equal(box.querySelectorAll('img, script').length, 0);
  equal(box.textContent.split(hostile).length - 1, 9);
});

test('markdown: a long line of marks takes no long time', () => {
  const before = performance.now();
  parseInline('*a '.repeat(4000));
  parseInline('**a'.repeat(4000));
  parseInline('`'.repeat(4000) + 'a');
  parseBlocks('| - '.repeat(4000) + '\n' + '|--'.repeat(4000) + 'x');
  equal(performance.now() - before < 1500, true);
});
