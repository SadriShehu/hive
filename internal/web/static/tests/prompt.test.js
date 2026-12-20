import { test, equal } from './harness.js';
import { choicesOf } from '../promptlogic.js';

const esc = '\u001b';
const keys = (text) => choicesOf(text).map((choice) => choice.key + ' ' + choice.label);

test('prompt: the numbered answers at the end of the screen, with the marked one', () => {
  const text = 'Bash command\n\n   git rm x\n\nDo you want to proceed?\n ' + esc + '[34m❯ 1. Yes' + esc + '[0m\n   2. Yes, for git rm\n   3. No (esc)\n\n Esc to cancel\n\n\n';
  equal(choicesOf(text), [
    { key: '1', label: 'Yes', current: true }, { key: '2', label: 'Yes, for git rm', current: false }, { key: '3', label: 'No (esc)', current: false },
  ]);
});

test('prompt: answers in a box, and answers with a line of explanation', () => {
  equal(keys('│ Run it?          │\n│ › 1. Yes         │\n│   2. No          │\n╰──────────╯'), ['1 Yes', '2 No']);
  equal(keys('Which one?\n  1. Redis\n     fast, in memory\n❯ 2. Postgres\n     we run it already\n  3. Other'), ['1 Redis', '2 Postgres', '3 Other']);
});

test('prompt: a numbered list in a reply is not a question', () => {
  equal(keys('Plan:\n1. Merge the steps\n2. Drop the route\n\n> '), []);
  equal(keys('❯ 1. Yes'), []);
  equal(keys('  2. b\n❯ 3. c'), []);
  equal(keys('❯ 1. Yes\n  2. No\n' + 'later output\n'.repeat(12)), []);
  equal([keys(''), keys('done')], [[], []]);
});
