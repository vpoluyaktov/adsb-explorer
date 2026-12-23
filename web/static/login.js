'use strict';

const form = document.getElementById('login-form');
const errorText = document.getElementById('login-error');
const button = form.querySelector('button');

function failureMessage(response) {
  switch (response.status) {
    case 401:
      return 'Invalid username or password.';
    case 429: {
      const seconds = Number(response.headers.get('Retry-After'));
      const wait = seconds > 0 ? `in ${Math.ceil(seconds / 60)} min` : 'later';
      return `Too many attempts. Try again ${wait}.`;
    }
    default:
      return `Login failed (HTTP ${response.status}).`;
  }
}

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  errorText.textContent = '';
  button.disabled = true;
  try {
    const response = await fetch('api/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        username: form.elements.username.value,
        password: form.elements.password.value,
      }),
    });
    if (response.ok) {
      location.replace('./');
      return;
    }
    errorText.textContent = failureMessage(response);
  } catch (err) {
    errorText.textContent = `Cannot reach the server: ${err.message}`;
  }
  button.disabled = false;
});
