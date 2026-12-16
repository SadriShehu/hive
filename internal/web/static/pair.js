const form = document.getElementById('pair-form');
const codeField = document.getElementById('pair-code');
const deviceField = document.getElementById('pair-device');
const submit = document.getElementById('pair-submit');
const message = document.getElementById('pair-message');

function deviceGuess(agent) {
  if (/iPad/.test(agent)) return 'iPad';
  if (/iPhone/.test(agent)) return 'iPhone';
  if (/Android/.test(agent)) return 'Android';
  if (/Macintosh/.test(agent)) return 'Mac';
  return 'Browser';
}

async function pair(code, device) {
  let response;
  try {
    response = await fetch('/api/pair', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code, device }),
    });
  } catch {
    return 'No connection to hive.';
  }
  const data = await response.json().catch(() => ({}));
  if (!response.ok) return data.error || 'hive answered ' + response.status;
  if (!data.secret) return 'hive gave no device secret. Update hive serve, then pair again.';
  if (!keepSecret(data.secret)) return 'This browser does not keep data for this page (private mode). Pair in a normal window.';
  return '';
}

const continueMark = 'hive-continued-from-pair-page';
const secretKey = 'hive_device_secret';
const secretHeader = 'X-Hive-Device';

function storedSecret() {
  try {
    return localStorage.getItem(secretKey) || '';
  } catch {
    return '';
  }
}

function keepSecret(secret) {
  try {
    localStorage.setItem(secretKey, secret);
    return storedSecret() === secret;
  } catch {
    return false;
  }
}

async function continueIfAlreadyPaired() {
  const secret = storedSecret();
  if (!secret || location.pathname === '/pair' || sessionStorage.getItem(continueMark)) return;
  const response = await fetch('/api/version', { credentials: 'same-origin', headers: { [secretHeader]: secret } }).catch(() => null);
  if (!response || !response.ok) return;
  sessionStorage.setItem(continueMark, '1');
  location.replace('/' + location.hash);
}

continueIfAlreadyPaired();
codeField.value = new URLSearchParams(location.search).get('code') || '';
deviceField.value = deviceGuess(navigator.userAgent);

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  submit.disabled = true;
  message.textContent = 'Pairing…';
  const failure = await pair(codeField.value.trim(), deviceField.value.trim());
  if (failure) {
    message.textContent = failure;
    submit.disabled = false;
    return;
  }
  sessionStorage.removeItem(continueMark);
  location.replace('/' + location.hash);
});
