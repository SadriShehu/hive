const cases = [];

export function test(name, run) {
  cases.push({ name, run });
}

export function equal(actual, expected) {
  const got = JSON.stringify(actual);
  const want = JSON.stringify(expected);
  if (got !== want) throw new Error('got ' + got + ', want ' + want);
}

export function truthy(value, what) {
  if (!value) throw new Error(what || 'expected a true value');
}

function report(name, failure) {
  const item = document.createElement('li');
  item.className = failure ? 'fail' : 'pass';
  item.textContent = failure ? 'FAIL ' + name + '\n     ' + failure.message : 'ok   ' + name;
  document.getElementById('results').append(item);
}

export async function runAll() {
  let failed = 0;
  for (const { name, run } of cases) {
    try {
      await run();
      report(name, null);
    } catch (failure) {
      failed += 1;
      report(name, failure);
    }
  }
  const summary = failed ? 'FAIL: ' + failed + ' of ' + cases.length + ' tests failed' : 'PASS: ' + cases.length + ' tests';
  document.getElementById('summary').textContent = summary;
  document.getElementById('summary').className = failed ? 'fail' : 'pass';
  document.title = 'hive tests: ' + summary;
}
