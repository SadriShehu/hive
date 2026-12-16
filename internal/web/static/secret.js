export const secretKey = 'hive_device_secret';
export const secretHeader = 'X-Hive-Device';

export function readSecret() {
  try {
    return localStorage.getItem(secretKey) || '';
  } catch {
    return '';
  }
}

export function forgetSecret() {
  try {
    localStorage.removeItem(secretKey);
  } catch {
    return;
  }
}

export function secretHeaders(secret) {
  return secret ? { [secretHeader]: secret } : {};
}
