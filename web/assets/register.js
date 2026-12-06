const form = document.querySelector('#register-form');
const errorMessage = document.querySelector('#register-error');
const submitButton = document.querySelector('#register-submit');

form.addEventListener('submit', async function (event) {
  event.preventDefault();
  errorMessage.hidden = true;
  errorMessage.textContent = '';
  submitButton.disabled = true;
  submitButton.textContent = 'Creating workspace…';

  const payload = {
    institution_name: document.querySelector('#organisation-name').value.trim(),
    institution_type: document.querySelector('#organisation-type').value,
    full_name: document.querySelector('#manager-name').value.trim(),
    email: document.querySelector('#register-email').value.trim(),
    password: document.querySelector('#register-password').value
  };

  try {
    const response = await fetch('/auth/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    });
    const raw = await response.text();
    let data = {};
    if (raw) {
      try { data = JSON.parse(raw); } catch (_) { data = {}; }
    }
    if (!response.ok) {
      throw new Error(data.error || 'We could not create your organisation. Please try again.');
    }
    window.location.replace('/');
  } catch (error) {
    errorMessage.textContent = error.message || 'Something went wrong. Please try again.';
    errorMessage.hidden = false;
    submitButton.disabled = false;
    submitButton.textContent = 'Create organisation';
  }
});
