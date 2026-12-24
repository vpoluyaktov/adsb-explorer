// Accounts and roles: texts and rules, without DOM access.

export const MIN_PASSWORD = 10;
export const MAX_PASSWORD_BYTES = 72;
export const USERNAME_PATTERN = /^[a-z0-9][a-z0-9._-]{1,31}$/;

export const normalizeUsername = (text) => text.trim().toLowerCase();

export const isAdmin = (me) => me?.role === 'admin';

export const roleName = (role) => (role === 'admin' ? 'Admin' : 'Viewer');

export const roleDescription = (role) => (role === 'admin'
  ? 'Can control the dongle and manage users' : 'Can watch only');

export function waitText(seconds) {
  if (!(seconds > 0)) return 'later';
  if (seconds < 90) return `in ${Math.ceil(seconds)} seconds`;
  return `in ${Math.ceil(seconds / 60)} minutes`;
}

const MESSAGES = {
  'password too short': `Use at least ${MIN_PASSWORD} characters.`,
  'password too long': `That password is too long (${MAX_PASSWORD_BYTES} bytes at most).`,
  'password unchanged': 'The new password must differ from the current one.',
  'password is the username': 'The password cannot be your username.',
  'wrong password': 'The current password is not right.',
  'password change required': 'Set your own password first.',
  forbidden: 'Only an admin can do that.',
  'invalid username': 'A username is 2 to 32 characters: a to z, digits, dot, underscore or hyphen, starting with a letter or digit.',
  'invalid role': 'Choose Admin or Viewer.',
  'username taken': 'That username is taken.',
  'too many users': 'There are already 50 users, which is the most.',
  'not on your own account': 'You cannot do that to your own account.',
  'no such user': 'That user no longer exists.',
  'invalid request': 'The server did not accept the request.',
};

// error is the server's text, retryAfter the Retry-After header of a 429.
export function errorMessage(status, error, retryAfter) {
  if (status === 429) return `Too many attempts. Try again ${waitText(Number(retryAfter))}.`;
  return MESSAGES[error] ?? `Something went wrong (HTTP ${status}).`;
}

export async function failureText(response) {
  const body = await response.json().catch(() => ({}));
  return errorMessage(response.status, body.error, response.headers.get('Retry-After'));
}

// What a response says about the session, if anything.
export async function sessionEvent(response) {
  if (response.status === 401) return { type: 'signed-out' };
  if (response.status !== 403 || !response.clone) return undefined;
  const body = await response.clone().json().catch(() => ({}));
  return body.error === 'password change required' ? { type: 'password' } : undefined;
}

// Why a new password would be refused, or ''.
export function passwordProblem({ current, next, repeat }, username) {
  if ([...next].length < MIN_PASSWORD) return MESSAGES['password too short'];
  if (new TextEncoder().encode(next).length > MAX_PASSWORD_BYTES) return MESSAGES['password too long'];
  if (next === current) return MESSAGES['password unchanged'];
  if (next === username) return MESSAGES['password is the username'];
  if (next !== repeat) return 'The two new passwords are not the same.';
  return '';
}

export function userStatus(user) {
  if (user.disabled) return 'Disabled';
  return user.must_change_password ? 'Has to set a password' : 'Active';
}

export const sessionsText = (count) => {
  if (!count) return 'Not signed in';
  return count === 1 ? 'Signed in on 1 device' : `Signed in on ${count} devices`;
};

// What an admin may do to a user. Their own account only changes its password.
export function userActions(user, me) {
  if (user.username === me.username) return ['own-password'];
  return ['role', user.disabled ? 'enable' : 'disable', 'new-password', 'delete'];
}

// Handing out control is asked about first; taking it away is easily undone.
export const roleNeedsConfirm = (role) => role === 'admin';

// True when the text reached the clipboard. The fallback covers pages served without HTTPS.
export async function copyText(text, { clipboard, fallback }) {
  try {
    if (clipboard?.writeText) {
      await clipboard.writeText(text);
      return true;
    }
  } catch (err) {
    console.warn('clipboard refused:', err);
  }
  return fallback();
}
