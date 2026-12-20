import { plainText } from './ansi.js';

const option = /^[\s│┃|]*([❯›▶➤>]\s*)?([1-9])[.)]\s+(\S.*?)[\s│┃|]*$/;
const linesBelowTheChoices = 8;
const linesInsideAChoice = 4;
const fewestChoices = 2;

export function choicesOf(text) {
  const lines = plainText(text).trimEnd().split('\n');
  const found = [];
  let gap = 0;
  for (let at = lines.length - 1; at >= 0; at -= 1) {
    const match = option.exec(lines[at]);
    const n = match ? Number(match[2]) : 0;
    const fits = match && (!found.length || n === Number(found[0].key) - 1);
    if (!fits) {
      gap += 1;
      if (gap > (found.length ? linesInsideAChoice : linesBelowTheChoices)) return [];
      continue;
    }
    gap = 0;
    found.unshift({ key: match[2], label: match[3], current: Boolean(match[1]) });
    if (n === 1) break;
  }
  const whole = found.length >= fewestChoices && found[0].key === '1' && found.some((choice) => choice.current);
  return whole ? found : [];
}
