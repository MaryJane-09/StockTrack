const form = document.querySelector('#login-form');
const emailInput = document.querySelector('#login-email');
const passwordInput = document.querySelector('#login-password');
const errorMessage = document.querySelector('#login-error');
const submitButton = document.querySelector('#login-submit');

form.addEventListener('submit', async function (event) {
  event.preventDefault();
  errorMessage.hidden = true;
  errorMessage.textContent = '';
  submitButton.disabled = true;
  submitButton.textContent = 'Signing in…';

  try {
    const response = await fetch('/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: emailInput.value.trim(),
        password: passwordInput.value
      })
    });
    const raw = await response.text();
    let data = {};
    if (raw) {
      try { data = JSON.parse(raw); } catch (_) { data = {}; }
    }
    if (!response.ok) {
      throw new Error(data.error || 'We could not sign you in. Check your details and try again.');
    }
    window.location.replace('/');
  } catch (error) {
    errorMessage.textContent = error.message || 'Something went wrong. Please try again.';
    errorMessage.hidden = false;
    submitButton.disabled = false;
    submitButton.textContent = 'Sign in';
  }
});
