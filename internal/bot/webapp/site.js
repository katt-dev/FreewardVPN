// The public page has one moving part: the same living substance as the app.
// Its words follow the language of the visitor's browser.
// The visitor's browser decides the first time; a manual choice is remembered.
const russian = window.freewardLanguage.get() === 'ru';
const words = russian ? {
  hook: "Интернет, который не следит за тобой.", tagline: "Приватность. Стабильность. Честность.",
  start: "Попробовать 3 дня бесплатно", support: "Написать в поддержку",
  t1: "Без лимита", t1s: "Трафик без ограничений на всех тарифах",
  t2: "От 59 ₽ в месяц", t2s: "За год выходит ещё дешевле",
  t3: "Без истории", t3s: "Мы не храним, какие сайты вы открываете",
  t4: "За минуту", t4s: "Подключение в пару нажатий",
  how: "Как подключиться", s1: "Откройте нашего бота в Telegram",
  s2: "Нажмите «Подключиться» и выберите своё устройство",
  s3: "Установите Happ и нажмите в нём большую круглую кнопку",
  status: "Как мы работаем", terms: "Пользовательское соглашение", privacy: "Политика конфиденциальности",
  tariffs: "Тарифы", requisites: "Реквизиты",
} : {
  hook: "The internet that doesn't watch you.", tagline: "Privacy. Stability. Integrity.",
  start: "Try 3 days free", support: "Message support",
  t1: "No limits", t1s: "Unlimited traffic on every plan",
  t2: "From 59 ₽ a month", t2s: "Even cheaper by the year",
  t3: "No history", t3s: "We don't keep the sites you visit",
  t4: "In a minute", t4s: "Connected in a couple of taps",
  how: "How to connect", s1: "Open our bot in Telegram",
  s2: "Tap “Connect” and choose your device",
  s3: "Install Happ and tap its big round button",
  status: "How we're doing", terms: "Terms of use", privacy: "Privacy policy",
  tariffs: "Plans", requisites: "Details",
};
document.documentElement.lang = russian ? "ru" : "en";
document.querySelectorAll("[data-t]").forEach((el) => { el.textContent = words[el.dataset.t]; });

// Manual language switch, remembered for next time.
const langButton = document.getElementById("lang");
if (langButton) {
  langButton.textContent = russian ? "EN" : "RU";
  langButton.addEventListener("click", () => {
    const next = russian ? "en" : "ru";
    window.freewardLanguage.set(next);
    const target = new URL(location.href); target.searchParams.set("lang", next);
    location.replace(target.href);
  });
}

const dark = matchMedia("(prefers-color-scheme: dark)").matches;
window.substance(document.getElementById("orb"), dark ? [255, 255, 255] : [14, 14, 16], 300, { gap: 33 });
