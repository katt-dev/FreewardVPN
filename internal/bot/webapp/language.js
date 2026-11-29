// Bot links and the authenticated app share only a two-letter language preference.
(() => {
  const valid = value => value === 'ru' || value === 'en';
  const query = new URL(location.href).searchParams.get('lang');
  let cookie = null, saved = null;
  try { cookie = document.cookie.split('; ').find(v => v.startsWith('freeward_lang='))?.split('=')[1]; } catch (_) {}
  try { saved = localStorage.getItem('lang'); } catch (_) {}
  let selected = valid(query) ? query : valid(cookie) ? cookie : valid(saved) ? saved : ((navigator.language || '').toLowerCase().startsWith('ru') ? 'ru' : 'en');
  function updateLinks() {
    document.querySelectorAll("a[href]").forEach(link => {
      const raw = link.getAttribute("href");
      if (!raw || raw.startsWith("#")) return;
      const target = new URL(raw, location.href);
      if (target.origin === location.origin) { target.searchParams.set("lang", selected); link.href = target.href; }
    });
  }
  function set(value) {
    if (!valid(value)) return;
    selected = value;
    document.documentElement.lang = value;
    if (document.readyState !== "loading") updateLinks();
    try { localStorage.setItem('lang', value); } catch (_) {}
    try { document.cookie = `freeward_lang=${value}; Path=/; Max-Age=31536000; SameSite=Lax${location.protocol === 'https:' ? '; Secure' : ''}`; } catch (_) {}
  }
  window.freewardLanguage = { get: () => selected, set };
  set(selected);
  document.addEventListener('DOMContentLoaded', () => {
    updateLinks();
    if (selected === 'en' && document.body.classList.contains('document')) document.getElementById('en')?.scrollIntoView();
  });
})();