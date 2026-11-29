const english = {
  headline: 'The internet.', headlineAlt: 'Less friction.',
  intro: 'Freeward VPN picks a fast route. Russian sites and services stay accessible while the VPN is on.',
  try: 'Try it free', how: 'How to connect', howNav: 'Setup', plans: 'Plans', status: 'Status',
  auto: 'Auto Select', autoHint: 'Picks the available route with the lowest latency',
  device: 'Device', server: 'Server', routeNote: 'Two entry routes per country',
  price: 'per month on the base plan', trial: '3 days', free: 'free, no card required',
  unlimited: 'Unlimited', traffic: 'traffic on every plan',
  howText: 'The bot gives you a subscription and walks you through setup on your device.',
  step1: 'Open Telegram', step1Body: 'Start the Freeward VPN bot.',
  step2: 'Add a device', step2Body: 'Tap Connect and choose your platform.',
  step3: 'Turn on VPN', step3Body: 'Open your subscription in Happ and connect.',
  support: 'Support', news: 'News', terms: 'Terms', privacy: 'Privacy', details: 'Legal details',
};
const labels = [...document.querySelectorAll('[data-t]')];
const russian = Object.fromEntries(labels.map(label => [label.dataset.t, label.textContent]));
const lang = document.getElementById('lang');

function renderLanguage(selected) {
  const words = selected === 'en' ? english : russian;
  labels.forEach(label => { label.textContent = words[label.dataset.t]; });
  lang.textContent = selected === 'ru' ? 'EN' : 'RU';
  lang.setAttribute('aria-label', selected === 'ru' ? 'Switch to English' : 'Переключить на русский');
  for (const link of document.querySelectorAll('[data-site-lang]')) {
    const url = new URL(link.href);
    url.searchParams.set('lang', selected);
    link.href = url.href;
  }
}

renderLanguage(window.freewardLanguage.get());
lang.addEventListener('click', () => {
  const selected = window.freewardLanguage.get() === 'ru' ? 'en' : 'ru';
  window.freewardLanguage.set(selected);
  const url = new URL(location.href);
  url.searchParams.set('lang', selected);
  history.replaceState(null, '', url);
  renderLanguage(selected);
});

function placeFill(event) {
  const {left, top, width, height} = event.currentTarget.getBoundingClientRect();
  event.currentTarget.style.setProperty('--x', `${100 * (event.clientX - left) / width}%`);
  event.currentTarget.style.setProperty('--y', `${100 * (event.clientY - top) / height}%`);
}

for (const button of document.querySelectorAll('.pill')) {
  button.addEventListener('pointerenter', placeFill);
  button.addEventListener('pointerleave', placeFill);
}
