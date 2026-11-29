// The page only asks and shows. Prices, keys and who you are all live on the
// server, so nothing here can be changed to get something for free.
const tg = window.Telegram.WebApp;
tg.ready();
tg.expand();

const $ = (id) => document.getElementById(id);

const texts = {
  ru: {
    group_sub: "Подписка", group_help: "Подключение и помощь", group_friends: "Друзья",
    group_settings: "Настройки", group_about: "О сервисе",
    more_tv: "Подключить телевизор", more_tv_hint: "Android TV и Apple TV",
    tv_title: "Телевизор", tv_hint: "Подойдёт телевизор на Android TV или Apple TV.",
    tv_1: "Установите на телевизор приложение Happ", tv_2: "Откройте его и выберите Web Import",
    tv_3: "Введите сюда 5 цифр с экрана телевизора", tv_send: "Отправить на телевизор",
    tv_bad: "Нужно 5 цифр с экрана телевизора.", tv_done: "Готово! Нажмите в Happ большую круглую кнопку.",
    more_give: "Передать дни другу", more_give_hint: "Отдать другу часть своей подписки",
    give_title: "Передать дни другу", give_who: "Кому?", give_how: "Сколько дней?", give_send: "Передать",
    give_text: (me) => `Можно передать до ${me.give_max} дн. Сутки всегда остаются у вас. Проверьте юзернейм: дни получит только этот человек.`,
    give_bad: "Проверьте юзернейм и число дней.", give_done: "Дни отправлены!",
    more_vote: "Какую страну добавить", more_vote_hint: "Необязательно, просто подскажите",
    vote_title: "Какую страну добавить", vote_hint: "Голосовать необязательно. Выбор можно поменять, а повторное нажатие его отменит.",
    hero_paused: "Подписка на паузе",
    hero_paused_text: (me) => `Сохранено: ${me.paused_left}. Включится, когда вы нажмёте «Возобновить».`,
    pill_paused: "На паузе", resume: "Возобновить подписку",
    more_pause: "Поставить на паузу", more_pause_hint: "VPN выключится, дни сохранятся",
    pause_ask: "VPN выключится, а оставшееся время сохранится. Подписка продолжится, когда вы нажмёте «Возобновить». Поставить на паузу можно раз в 30 дней. Продолжить?",
    pause_no: "Сейчас пауза недоступна.",
    more_protect: "Проверить VPN", more_protect_hint: "Работает ли он и что делать, если нет",
    protect_title: "Проверка VPN", protect_again: "Проверить ещё раз", protect_wait: "Проверяем…",
    protect_on: "VPN работает", protect_on_text: () => "На этом устройстве всё в порядке: сайты видят наш сервер, а не вас.",
    protect_off: "VPN не работает", protect_off_text: () => "На этом устройстве VPN сейчас выключен или не подключился.",
    friends_levels: (me) => `3 друга с подпиской: месяц бесплатно. 10 друзей: год бесплатно. Уже оплатили: ${me.ref_friends}.`,
    device_family: "Отправить близкому", family_share: "Я подключил тебе VPN. Открой ссылку и сделай 3 простых шага:",
    status_page: "Подробный статус",
    tab_home: "Главная", tab_devices: "Устройства", tab_plans: "Тариф", tab_more: "Ещё",
    pill_on: "Активна", pill_off: "Нет подписки",
    hero_active: "Подписка активна", hero_ever: "Подписка навсегда",
    hero_new: "Подключите VPN", hero_gone: "Подписка закончилась",
    hero_new_text: (me) => `Первые ${me.trial_text} бесплатно, карта не нужна.`,
    hero_gone_text: "Продлите её, и VPN заработает сразу. Настраивать заново ничего не нужно.",
    hero_until: (me) => `До ${me.until}, осталось ${me.left}`,
    connect: "Подключиться", renew: "Продлить подписку",
    trial: (me) => `Бесплатно ${me.trial_text}`, choose_plan: "Выбрать тариф",
    guide_title: "Как подключить за 3 шага",
    guide_1: "Скачайте приложение Happ", guide_2: "Добавьте в него VPN",
    guide_3: "В Happ нажмите большую круглую кнопку",
    download: "Скачать", add: "Добавить",
    tile_devices: "Мои устройства", tile_friends: "Пригласить друга",
    tile_doctor: "Проверить VPN", tile_doctor_hint: "Работает ли он сейчас",
    tile_support: "Поддержка", tile_support_hint: "Написать нам",
    balance: (me) => `Баланс: ${me.balance} ₽`,
    of: (me) => `${me.devices.length} из ${me.max_devices}`,
    devices_title: "Мои устройства",
    devices_hint: "Здесь все телефоны и компьютеры, где работает ваш VPN. Нажмите на устройство, чтобы подключить его, переименовать или удалить.",
    device_add: "Добавить телефон или компьютер",
    devices_none: "Устройств пока нет. Сначала оформите подписку.",
    devices_full: (me) => `Все места заняты: ${me.devices.length} из ${me.max_devices}. Больше устройств можно добавить в разделе «Тариф».`,
    device_connect: "Подключить это устройство", device_copy: "Скопировать ключ",
    device_rename: "Дать другое название", device_remove: "Удалить это устройство",
    device_reissue: "Перевыпустить ключ",
    reissue_ask: (name) => `Перевыпустить ключ для «${name}»? Старый ключ и ссылка сразу перестанут работать. Потом подключите это устройство заново.`,
    remove_ask: (name) => `Удалить «${name}»? VPN на нём перестанет работать. Подписка останется, а устройство потом можно добавить снова.`,
    name_hint: "Например: Телефон мамы", save: "Сохранить", close: "Закрыть", state_wait: "Проверяем…",
    plans_new: "Выберите тариф", plans_renew: "Продлить или изменить",
    plans_hint: "Трафик без лимита на всех тарифах.", term_title: "На какой срок?",
    users_title: "На скольких устройствах?", users_hint: "Устройство — это телефон, планшет или компьютер.",
    servers_title: "Сколько серверов?", servers_hint: "Сервер — это страна, через которую идёт интернет.",
    per_month: "₽ в месяц", no_extra: "без доплаты", extra: (n) => `+${n} ₽ в месяц`,
    gift_toggle: "Это подарок другу", gift_note: "Подарок для друга",
    gift_to_hint: "Напишите юзернейм друга в Telegram и проверьте его: подарок получит только этот человек. Оставьте пустым, и бот пришлёт ссылку, которую можно отдать кому угодно.",
    gift_to_bad: "Проверьте юзернейм: только латинские буквы, цифры и _.",
    sum_note: (monthly) => `${monthly} ₽ в месяц`,
    sum_balance: (n) => `С баланса спишем ${n} ₽`,
    sum_until: (date) => `будет до ${date}`,
    sum_paused: "Новые дни прибавятся к сохранённым. Подписка останется на паузе.",
    plans_left: (me) => `Сейчас осталось ${me.left}, до ${me.until}. Эти дни не пропадут: новый срок прибавится к ним.`,
    buy: (n) => `Оплатить звёздами: ${n}`, buy_card: (n) => `Оплатить картой: ${n} ₽`, buy_sbp: (n) => `Оплатить через СБП: ${n} ₽`, buy_platega: (n) => `СБП · резерв: ${n} ₽`, buy_crypto: (n) => `Криптовалютой: ${n} ₽`, buy_free: "Оплатить с баланса",
    rub_soon: "Оплата картой и через СБП появится совсем скоро, мы её уже подключаем. Сейчас можно оплатить звёздами Telegram: если их не хватает, Telegram сам предложит докупить.",
    more_title: "Ещё", friends_title: "Пригласить друга",
    theme_title: "Тема", theme_auto: "Как в Telegram", theme_dark: "Тёмная", theme_light: "Светлая", lang_title: "Язык",
    more_friends: "Пригласить друга", more_friends_hint: "Деньги на баланс за каждого",
    more_gift: "Подарить подписку", more_gift_hint: "Оплатить подписку другому человеку",
    
    
    more_support: "Поддержка", more_support_hint: "Написать в Telegram",
    more_why: "Почему так дёшево", more_terms: "Пользовательское соглашение", more_privacy: "Политика конфиденциальности",
    more_channel: "Наш канал", more_source: "Открытый код",
    friends_text: (me) => `Друг получит +${me.ref_bonus} дней к первой подписке, а вы ${me.ref_percent}% от его первой оплаты, до ${me.ref_max} ₽ на баланс.`,
    stat_friends: "друзей", stat_earned: "заработано", stat_balance: "на балансе",
    share: "Отправить другу", copy_link: "Скопировать ссылку",
    share_text: "Попробуй Freeward: 3 дня бесплатно, без лимита трафика.",
    servers_screen: "Наши серверы", servers_screen_hint: "Если сервер не отвечает, приложение само перейдёт на другой, когда это возможно.",
    server_up: "Работает", server_down: "Сейчас чиним", server_week: "времени за неделю", server_new: "новый сервер",
    
    fix_connect: "Подключить заново", fix_renew: "Продлить подписку", fix_resume: "Возобновить подписку", fix_start: "Подключиться",
    support: "Написать в поддержку", why_title: "Почему так дёшево",
    why_text: "Мы не тратим деньги на рекламу и большой офис. Подписка оплачивает серверы, а не обещания.\n\nМы не храним историю ваших посещений.\n\nКод открыт: каждый может проверить, что мы делаем.\n\nТрафик без лимита на всех тарифах.",
    tagline: "Приватность. Стабильность. Честность.",
    copied: "Скопировано", manual: "Не получилось скопировать", failed: "Не получилось. Попробуйте ещё раз.",
    closed_title: "Откройте Freeward в Telegram", closed_text: "Это приложение работает внутри Telegram: оно узнаёт вас по аккаунту, поэтому пароль не нужен. Откройте бота и нажмите кнопку «Открыть» внизу.",
    paid_ok: "Оплата прошла, подписка продлена", open_bot: "Открыть бота", load_title: "Не загрузилось", load_failed: "Не получилось загрузить данные. Проверьте интернет и попробуйте ещё раз.", retry: "Попробовать ещё раз",
    closed: "Откройте приложение через бота.", limit: "Все места заняты. Выберите тариф с большим числом устройств.",
    gift_sent: "Готово! Подробности прислал бот.",
  },
  en: {
    group_sub: "Subscription", group_help: "Connection and help", group_friends: "Friends",
    group_settings: "Settings", group_about: "About",
    more_tv: "Connect a TV", more_tv_hint: "Android TV and Apple TV",
    tv_title: "TV", tv_hint: "This works on Android TV and Apple TV.",
    tv_1: "Install the Happ app on your TV", tv_2: "Open it and choose Web Import",
    tv_3: "Enter the 5 digits from the TV screen here", tv_send: "Send to TV",
    tv_bad: "I need the 5 digits from the TV screen.", tv_done: "Done! Tap the big round button in Happ.",
    more_give: "Give days to a friend", more_give_hint: "Give part of your subscription",
    give_title: "Give days to a friend", give_who: "To whom?", give_how: "How many days?", give_send: "Give",
    give_text: (me) => `You can give up to ${me.give_max} days. One day always stays with you. Check the username: only this person gets the days.`,
    give_bad: "Check the username and the number of days.", give_done: "Days sent!",
    more_vote: "Which country next", more_vote_hint: "Optional, just tell us",
    vote_title: "Which country next", vote_hint: "Voting is optional. You can change your choice, and tapping it again takes it back.",
    hero_paused: "Subscription paused",
    hero_paused_text: (me) => `${me.paused_left} saved. Your VPN starts again when you select Resume.`,
    pill_paused: "Paused", resume: "Resume subscription",
    more_pause: "Pause subscription", more_pause_hint: "VPN turns off, days are saved",
    pause_ask: "The VPN turns off and your remaining time is saved. Your subscription starts again when you select Resume. You can pause once every 30 days. Continue?",
    pause_no: "Pausing isn't available right now.",
    more_protect: "Check my VPN", more_protect_hint: "Is it working, and what to do if not",
    protect_title: "VPN check", protect_again: "Check again", protect_wait: "Checking…",
    protect_on: "VPN is working", protect_on_text: () => "All good on this device: sites see our server, not you.",
    protect_off: "VPN isn't working", protect_off_text: () => "The VPN is off on this device, or it didn't connect.",
    friends_levels: (me) => `3 paying friends: a month free. 10 friends: a year free. Paid so far: ${me.ref_friends}.`,
    device_family: "Send to someone close", family_share: "I set up a VPN for you. Open the link and follow 3 easy steps:",
    status_page: "Full status",
    tab_home: "Home", tab_devices: "Devices", tab_plans: "Plan", tab_more: "More",
    pill_on: "Active", pill_off: "No plan",
    hero_active: "Subscription active", hero_ever: "Subscription for life",
    hero_new: "Connect your VPN", hero_gone: "Subscription ended",
    hero_new_text: (me) => `First ${me.trial_text} free, no card needed.`,
    hero_gone_text: "Renew it and the VPN works at once, with nothing to set up again.",
    hero_until: (me) => `Until ${me.until}, ${me.left} left`,
    connect: "Connect", renew: "Renew subscription",
    trial: (me) => `${me.trial_text} free`, choose_plan: "Choose a plan",
    guide_title: "Connect in 3 steps",
    guide_1: "Download the Happ app", guide_2: "Add the VPN to it",
    guide_3: "In Happ, tap the big round button",
    download: "Download", add: "Add",
    tile_devices: "My devices", tile_friends: "Invite a friend",
    tile_doctor: "Check my VPN", tile_doctor_hint: "Is it working now",
    tile_support: "Support", tile_support_hint: "Message us",
    balance: (me) => `Balance: ${me.balance} ₽`,
    of: (me) => `${me.devices.length} of ${me.max_devices}`,
    devices_title: "My devices",
    devices_hint: "These are the phones and computers where your VPN works. Tap one to connect, rename or delete it.",
    device_add: "Add a phone or computer",
    devices_none: "No devices yet. Subscribe first.",
    devices_full: (me) => `All places are taken: ${me.devices.length} of ${me.max_devices}. You can add more under “Plan”.`,
    device_connect: "Connect this device", device_copy: "Copy key",
    device_rename: "Give it another name", device_remove: "Delete this device",
    device_reissue: "Reissue key",
    reissue_ask: (name) => `Reissue the key for “${name}”? The old key and link stop working at once. Then connect this device again.`,
    remove_ask: (name) => `Delete “${name}”? The VPN stops working on it. Your subscription stays, and you can add it again later.`,
    name_hint: "For example: Mum's phone", save: "Save", close: "Close", state_wait: "Checking…",
    plans_new: "Choose a plan", plans_renew: "Renew or change",
    plans_hint: "Unlimited traffic on every plan.", term_title: "How long?",
    users_title: "How many devices?", users_hint: "A device is a phone, a tablet or a computer.",
    servers_title: "How many servers?", servers_hint: "A server is the country your internet goes through.",
    per_month: "₽ a month", no_extra: "no extra cost", extra: (n) => `+${n} ₽ a month`,
    gift_toggle: "This is a gift for a friend", gift_note: "Gift for a friend",
    gift_to_hint: "Enter your friend's Telegram username and check it: only this person gets the gift. Leave it empty and the bot sends a link you can give to anyone.",
    gift_to_bad: "Check the username: Latin letters, digits and _ only.",
    sum_note: (monthly) => `${monthly} ₽ a month`,
    sum_balance: (n) => `${n} ₽ from your balance`,
    sum_until: (date) => `until ${date}`,
    sum_paused: "The new term is added to your saved time. Your subscription stays paused.",
    plans_left: (me) => `You have ${me.left} left, until ${me.until}. You keep these days: the new term is added to them.`,
    buy: (n) => `Pay with stars: ${n}`, buy_card: (n) => `Pay by card: ${n} ₽`, buy_sbp: (n) => `Pay via SBP: ${n} ₽`, buy_platega: (n) => `SBP · backup: ${n} ₽`, buy_crypto: (n) => `Crypto: ${n} ₽`, buy_free: "Pay from balance",
    rub_soon: "Card and SBP payments are coming very soon, we are connecting them now. For now you can pay with Telegram stars: if you are short, Telegram offers to top them up.",
    more_title: "More", friends_title: "Invite a friend",
    theme_title: "Theme", theme_auto: "Like Telegram", theme_dark: "Dark", theme_light: "Light", lang_title: "Language",
    more_friends: "Invite a friend", more_friends_hint: "Earn balance for each one",
    more_gift: "Gift a subscription", more_gift_hint: "Pay for someone else",
    
    
    more_support: "Support", more_support_hint: "Message us in Telegram",
    more_why: "Why so cheap", more_terms: "Terms of use", more_privacy: "Privacy policy",
    more_channel: "Our channel", more_source: "Source code",
    friends_text: (me) => `Your friend gets +${me.ref_bonus} days on their first plan, and you get ${me.ref_percent}% of their first payment, up to ${me.ref_max} ₽ to your balance.`,
    stat_friends: "friends", stat_earned: "earned", stat_balance: "balance",
    share: "Send to a friend", copy_link: "Copy link",
    share_text: "Try Freeward: 3 days free, unlimited traffic.",
    servers_screen: "Our servers", servers_screen_hint: "If a server stops answering, the app moves to another one when it can.",
    server_up: "Working", server_down: "Being fixed", server_week: "of the week", server_new: "new server",
    
    fix_connect: "Reconnect", fix_renew: "Renew subscription", fix_resume: "Resume subscription", fix_start: "Connect",
    support: "Message support", why_title: "Why so cheap",
    why_text: "We don't spend on ads or a big office. Your subscription pays for servers, not promises.\n\nWe keep no history of the sites you visit.\n\nOur code is open, so anyone can check what we do.\n\nUnlimited traffic on every plan.",
    tagline: "Privacy. Stability. Integrity.",
    copied: "Copied", manual: "Could not copy", failed: "That didn't work. Please try again.",
    closed_title: "Open Freeward in Telegram", closed_text: "This app works inside Telegram: it knows you by your account, so no password is needed. Open the bot and tap the Open button at the bottom.",
    paid_ok: "Payment received, subscription extended", open_bot: "Open the bot", load_title: "Did not load", load_failed: "Could not load your data. Check the internet and try again.", retry: "Try again",
    closed: "Open this app through the bot.", limit: "All places are taken. Pick a plan with more devices.",
    gift_sent: "Done! The bot sent you the details.",
  },
};

let me = null;
let live = { devices: {}, servers: [] };
let lang = window.freewardLanguage.get();
const botLink = "https://t.me/FreewardVPN_Bot";
let current = "home";
let orbFlow = null;
const pick = { duration: "T", users: "L", servers: "L" };
const trail = [];

const t = (key, ...args) => {
  const text = texts[lang]?.[key] ?? texts.en[key] ?? key;
  return typeof text === "function" ? text(...args) : text;
};

// Every icon comes from our emoji pack and takes the colour of the text around it.
function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 512 512");
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", window.icons[name]);
  svg.append(path);
  return svg;
}

function make(tag, className, ...children) {
  const element = document.createElement(tag);
  if (className) element.className = className;
  element.append(...children);
  return element;
}

const downloads = {
  ios: { ru: "https://apps.apple.com/app/id6504287215", en: "https://apps.apple.com/app/id6504287215" },
  android: "https://play.google.com/store/apps/details?id=com.happproxy",
  tdesktop: "https://github.com/Happ-proxy/happ-desktop/releases/latest/download/setup-Happ.x64.exe",
  macos: "https://github.com/Happ-proxy/happ-desktop/releases/latest/download/Happ.macOS.universal.dmg",
};

function downloadLink() {
  const entry = downloads[tg.platform] ?? downloads.android;
  return typeof entry === "string" ? entry : entry[lang] ?? entry.en;
}

function haptic(kind) {
  if (kind === "tap") tg.HapticFeedback?.impactOccurred("light");
  else tg.HapticFeedback?.notificationOccurred(kind);
}

async function api(path, method = "GET", body) {
  const res = await fetch(path, {
    method,
    headers: { Authorization: "tma " + tg.initData, "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
  });
  if (!res.ok) {
    const error = new Error("HTTP " + res.status);
    error.status = res.status;
    throw error;
  }
  return res.json();
}

let toastTimer;

function toast(message) {
  $("toast").textContent = message;
  $("toast").classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $("toast").classList.remove("show"), 2600);
}

function showError(message) {
  toast(message);
  haptic("error");
}

// Good news splashes: drops of the substance fly out from the centre.
function celebrate() {
  haptic("success");
  orbFlow?.kick();
  const burst = make("div", "burst");
  for (let i = 0; i < 18; i++) {
    const angle = (i / 18) * Math.PI * 2 + Math.random() * 0.5;
    const reach = 110 + Math.random() * 240;
    const drop = make("i");
    drop.style.setProperty("--dx", `${Math.cos(angle) * reach}px`);
    drop.style.setProperty("--dy", `${Math.sin(angle) * reach}px`);
    drop.style.setProperty("--size", `${10 + Math.random() * 30}px`);
    drop.style.animationDelay = `${Math.random() * 0.12}s`;
    burst.append(drop);
  }
  document.body.append(burst);
  setTimeout(() => burst.remove(), 1500);
}

// A number rolls to its new value instead of jumping.
function rollTo(element, value, suffix) {
  const start = Number.parseInt(element.textContent, 10) || 0;
  const began = performance.now();
  cancelAnimationFrame(element.rolling);
  const frame = (now) => {
    const progress = Math.min((now - began) / 420, 1);
    const eased = 1 - (1 - progress) ** 4;
    element.textContent = `${Math.round(start + (value - start) * eased)} ${suffix}`;
    if (progress < 1) element.rolling = requestAnimationFrame(frame);
  };
  element.rolling = requestAnimationFrame(frame);
}

function applyTheme() {
  const dark = window.themeChoice.scheme() === "dark";
  document.documentElement.dataset.theme = dark ? "dark" : "light";
  for (const choice of ["auto", "dark", "light"]) {
    $("theme-" + choice).setAttribute("aria-pressed", String(window.themeChoice.get() === choice));
  }
  const paper = dark ? "#0e0e10" : "#ffffff";
  tg.setHeaderColor?.(paper);
  tg.setBackgroundColor?.(paper);
  tg.setBottomBarColor?.(paper);
  orbFlow?.stop();
  orbFlow = window.substance($("orb"), dark ? [255, 255, 255] : [14, 14, 16], 300,
    { gap: 33 });
  orbFlow.rest(current !== "home");
}

function applyTexts() {
  document.querySelectorAll("[data-t]").forEach((el) => {
    el.textContent = t(el.dataset.t);
  });
}

const tabs = ["home", "devices", "plans", "more"];
const tabIcons = { home: "home", devices: "phone", plans: "tag", more: "settings" };
let tabNow = 0;

function buildTabs() {
  const row = make("div", "tabs-row", make("i", "tab-mark"));
  for (const name of tabs) {
    const button = make("button", "", icon(tabIcons[name]), make("span"));
    button.dataset.tab = name;
    button.addEventListener("click", () => {
      haptic("tap");
      trail.length = 0;
      go(name);
    });
    row.append(button);
  }
  $("tabs").replaceChildren(row);
}

function renderTabs() {
  $("tabs").hidden = false;
  if (!$("tabs").firstChild) buildTabs();
  for (const button of document.querySelectorAll("#tabs button")) {
    button.lastChild.textContent = t("tab_" + button.dataset.tab);
    if (button.dataset.tab === current) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
  document.querySelector(".tab-mark").style.transform = `translateX(${tabNow * 100}%)`;
}

// Tabs slide towards the side they sit on, and screens under "More" stack on
// top, so the page always moves the way the finger expects.
function go(name, remember = false, back = false) {
  const from = tabs.indexOf(current);
  const to = tabs.indexOf(name);
  let side = 0;
  if (back) side = -1;
  else if (remember) side = 1;
  else if (from >= 0 && to >= 0) side = Math.sign(to - from);
  $("main").style.setProperty("--from-x", `${side * 36}px`);
  $("main").style.setProperty("--from-y", side ? "0px" : "12px");
  if (remember) trail.push(current);
  current = name;
  if (to >= 0) tabNow = to;
  for (const screen of document.querySelectorAll("main > section")) {
    screen.hidden = screen.id !== "screen-" + name;
  }
  window.scrollTo(0, 0);
  if (trail.length) tg.BackButton.show();
  else tg.BackButton.hide();
  renderTabs();
  orbFlow?.rest(name !== "home");
  if (name === "devices" || name === "protect") loadLive();
  if (name === "friends") rollStats();
}

function rollStats() {
  for (const [id, value, suffix] of [["stat-friends", me.friends, ""], ["stat-earned", me.earned, "₽"], ["stat-balance", me.balance, "₽"]]) {
    $(id).textContent = "0";
    rollTo($(id), value, suffix);
  }
}

function renderHome() {
  const fresh = me.trial;
  $("pill").textContent = t(me.paused ? "pill_paused" : me.active ? "pill_on" : "pill_off");
  $("pill").classList.toggle("on", me.active);
  document.querySelector(".orb").classList.toggle("sleep", !me.active && !fresh);
  $("hero-title").textContent = t(me.paused ? "hero_paused" : me.lifetime ? "hero_ever"
    : me.active ? "hero_active" : fresh ? "hero_new" : "hero_gone");
  $("hero-text").textContent = me.paused ? t("hero_paused_text", me) : me.lifetime ? me.plan
    : me.active ? t("hero_until", me) : fresh ? t("hero_new_text", me) : t("hero_gone_text");
  const timed = me.active && !me.lifetime;
  $("hero-bar").hidden = !timed;
  $("hero-bar").classList.toggle("low", me.soon);
  $("hero-bar").firstElementChild.style.width = `${Math.max(me.percent, 3)}%`;

  const actions = [];
  const action = (label, handler, className, name) => {
    const button = make("button", className, ...(name ? [icon(name)] : []), label);
    button.addEventListener("click", handler);
    actions.push(button);
  };
  if (me.active) {
    action(t("connect"), () => openHapp(me.connect), "primary", "power");
    if (!me.lifetime) action(t("renew"), () => go("plans"), "ghost", "refresh");
  } else if (me.paused) {
    action(t("resume"), resumeNow, "primary", "power");
  } else if (fresh) {
    action(t("trial", me), startTrial, "primary", "gift");
    action(t("choose_plan"), () => go("plans"), "ghost");
  } else {
    action(t("renew"), () => go("plans"), "primary");
  }
  $("hero-actions").replaceChildren(...actions);
  $("guide").hidden = !me.active;

  const tile = (id, name, title, hint) => {
    $(id).replaceChildren(icon(name), title, make("small", "", hint));
  };
  tile("tile-devices", "phone", t("tile_devices"), t("of", me));
  tile("tile-friends", "users", t("tile_friends"), t("balance", me));
  tile("tile-doctor", "wrench", t("tile_doctor"), t("tile_doctor_hint"));
  tile("tile-support", "support", t("tile_support"), t("tile_support_hint"));
}

function renderDevices() {
  const rows = me.devices.map((device) => {
    const state = live.devices[device.slot];
    const dot = make("i", "dot" + (state?.online ? " on" : ""));
    const row = make("button", "row",
      make("span", "icon", icon("phone")),
      make("span", "", device.name, make("small", "", state?.state ?? t("state_wait"))),
      dot);
    row.addEventListener("click", () => openSheet(device));
    return row;
  });
  if (!rows.length) rows.push(make("p", "waiting", t("devices_none")));
  else if (me.devices.length >= me.max_devices) rows.push(make("p", "waiting", t("devices_full", me)));
  $("device-list").replaceChildren(...rows);
  $("device-add").hidden = !me.active || me.devices.length >= me.max_devices;
}

function renderServers() {
  $("server-list").replaceChildren(...live.servers.map((server) => make("div", "row panel-row",
    make("span", "icon", icon("server")),
    make("span", "", server.name.replace(/\p{Regional_Indicator}/gu, "").trim(),
      make("small", "", t(server.up ? "server_up" : "server_down") + " · " +
        (server.week ? `${server.week} ${t("server_week")}` : t("server_new")))),
    make("i", "dot " + (server.up ? "on" : "off")))));
}

function selectable(field, letter, className, children) {
  const button = make("button", className, ...children);
  button.dataset.letter = letter;
  button.setAttribute("aria-pressed", String(pick[field] === letter));
  button.addEventListener("click", () => {
    haptic("tap");
    pick[field] = letter;
    for (const other of button.parentElement.children) {
      other.setAttribute("aria-pressed", String(other === button));
    }
    renderSum();
  });
  return button;
}

function renderPlans() {
  $("plans-title").textContent = t(me.active ? "plans_renew" : "plans_new");
  $("plans-left").hidden = !me.until;
  if (me.until) $("plans-left").textContent = t("plans_left", me);
  const base = me.options[0].price;
  $("choose-duration").replaceChildren(...me.options.map((option) => {
    const saved = Math.round((1 - option.price / base) * 100);
    const name = make("span", "", option.name);
    if (saved > 0) name.append(make("i", "deal", `−${saved}%`));
    name.append(make("small", "", option.term));
    return selectable("duration", option.letter, "row",
      [name, make("span", "end", `${option.price} ${t("per_month")}`)]);
  }));
  const chips = (host, field, list, title, price) => {
    host.replaceChildren(...list.map((option) => selectable(field, option.letter, "",
      [option.name, make("small", "", title(option)), make("small", "", price(option) ? t("extra", price(option)) : t("no_extra"))])));
  };
  chips($("choose-users"), "users", me.options, (o) => o.users, (o) => o.user_add);
  const onSale = me.options.filter((o) => o.on_sale);
  if (!onSale.some((o) => o.letter === pick.servers)) pick.servers = "L";
  chips($("choose-servers"), "servers", onSale, (o) => o.servers, (o) => o.server_add);
  renderSum();
}

function renderSum() {
  const option = (field) => me.options.find((o) => o.letter === pick[field]);
  const monthly = option("duration").price + option("users").user_add + option("servers").server_add;
  const total = monthly * option("duration").months;
  const fromBalance = Math.min(me.balance, total);
  const due = total - fromBalance;
  $("gift-box").hidden = !$("gift").checked;
  const until = option("duration").until;
  const note = fromBalance ? t("sum_balance", fromBalance) : t("sum_note", monthly);
  $("sum-note").textContent = $("gift").checked ? t("gift_note")
    : me.paused ? `${note}. ${t("sum_paused")}`
    : until ? `${note}, ${t("sum_until", until)}` : note;
  rollTo($("price"), due, "₽");
  if (due === 0) $("buy").textContent = t("buy_free");
  else $("buy").replaceChildren(t("buy", Math.max(1, Math.ceil(due / me.star_rub))), icon("star"));
  $("buy-card").hidden = !me.card || due === 0;
  $("buy-card").textContent = t("buy_card", due);
  $("buy-sbp").hidden = !me.sbp || due === 0;
  $("buy-sbp").textContent = t("buy_sbp", due);
  const platega = me.platega_min > 0 && due >= me.platega_min && due <= me.platega_max;
  $("buy-platega").hidden = !platega;
  $("buy-platega").textContent = t("buy_platega", due);
  $("buy-platega").className = me.sbp || me.card ? "ghost" : "primary";
  $("buy-crypto").hidden = !me.crypto || due === 0;
  $("buy-crypto").textContent = t("buy_crypto", due);
  // With a ruble way on, stars become the second choice.
  $("buy").className = (me.sbp || me.card || platega) && due > 0 ? "ghost" : "primary";
  $("rub-soon").hidden = me.card || me.sbp || platega || due === 0;
}

// The "More" tab is sorted by what people came for, not by when a feature was
// added. A group with nothing to offer this person simply does not appear.
function renderMore() {
  const entry = (name, title, hint, handler) => {
    const label = make("span", "", title);
    if (hint) label.append(make("small", "", hint));
    const row = make("button", "row", make("span", "icon", icon(name)), label, make("i", "chevron", icon("chevron")));
    row.addEventListener("click", handler);
    return row;
  };
  const when = (shown, ...rows) => (shown ? rows : []);
  const groups = (host, list) => {
    host.replaceChildren(...list.filter(([, rows]) => rows.length).flatMap(([title, rows]) =>
      [make("h2", "", title), make("div", "group", ...rows)]));
  };
  groups($("more-list"), [
    [t("group_sub"), [
      ...when(me.can_pause, entry("clock", t("more_pause"), t("more_pause_hint"), askPause)),
      ...when(me.give_max > 0, entry("swap", t("more_give"), t("more_give_hint"), () => go("give", true))),
      entry("gift", t("more_gift"), t("more_gift_hint"), () => {
        $("gift").checked = true;
        renderPlans();
        go("plans");
      }),
    ]],
    [t("group_help"), [
      ...when(me.active, entry("tv", t("more_tv"), t("more_tv_hint"), () => go("tv", true))),
      entry("shield_check", t("more_protect"), t("more_protect_hint"), openProtect),
      entry("support", t("more_support"), t("more_support_hint"), openSupport),
    ]],
    [t("group_friends"), [
      entry("users", t("more_friends"), t("more_friends_hint"), () => go("friends", true)),
    ]],
  ]);
  groups($("more-about"), [
    [t("group_about"), [
      entry("flag", t("more_vote"), t("more_vote_hint"), openVote),
      entry("bulb", t("more_why"), "", () => go("why", true)),
      entry("book", t("more_terms"), "", () => tg.openLink(me.terms)),
      ...when(me.privacy, entry("lock", t("more_privacy"), "", () => tg.openLink(me.privacy))),
      ...when(me.channel, entry("megaphone", t("more_channel"), "", () => tg.openLink(me.channel))),
      ...when(me.source, entry("code", t("more_source"), "", () => tg.openLink(me.source))),
    ]],
  ]);
  $("lang-ru").setAttribute("aria-pressed", String(lang === "ru"));
  $("lang-en").setAttribute("aria-pressed", String(lang === "en"));
}

function renderFriends() {
  $("friends-text").textContent = t("friends_text", me);
  $("friends-levels").textContent = t("friends_levels", me);
  $("give-text").textContent = t("give_text", me);
  $("stat-friends").textContent = me.friends;
  $("stat-earned").textContent = `${me.earned} ₽`;
  $("stat-balance").textContent = `${me.balance} ₽`;
}

function render(next) {
  const first = me === null;
  me = next;
  lang = me.lang;
  window.freewardLanguage.set(lang);
  if (first && !me.trial && me.plan_code.length === 3) {
    [pick.duration, pick.users, pick.servers] = me.plan_code;
  }
  applyTexts();
  renderHome();
  renderDevices();
  renderPlans();
  renderMore();
  renderFriends();
  renderServers();
  if (first) go("home");
  else renderTabs();
}

async function refresh() {
  render(await api("/api/me"));
  loadLive();
}

// Live answers can take a moment, so the page never waits for them.
async function loadLive() {
  try {
    live = await api("/api/live");
    renderDevices();
    renderServers();
  } catch {
    // The list simply keeps showing "checking".
  }
}

// Telegram stays inside its own window for a plain link, and that window cannot
// start another app. openLink hands the page to the real browser, which can.
function openHapp(address) {
  haptic("tap");
  tg.openLink(address);
}

function openSupport() {
  tg.openTelegramLink("https://t.me/" + me.support);
}

async function resumeNow() {
  try {
    render(await api("/api/pause", "POST", { action: "resume" }));
    celebrate();
  } catch {
    showError(t("failed"));
  }
}

function askPause() {
  const answer = async (yes) => {
    if (!yes) return;
    try {
      render(await api("/api/pause", "POST", { action: "pause" }));
      go("home");
    } catch (error) {
      showError(t(error.status === 409 ? "pause_no" : "failed"));
    }
  };
  if (tg.isVersionAtLeast?.("6.2")) tg.showConfirm(t("pause_ask"), answer);
  else answer(window.confirm(t("pause_ask")));
}

// When the VPN is off, say why and offer the one button that fits.
async function showAdvice() {
  const answer = await api("/api/doctor");
  $("doctor-text").textContent = answer.text;
  $("protect-advice").hidden = false;
  const fix = { doctor_none: "fix_start", doctor_expired: "fix_renew", doctor_paused: "fix_resume" }[answer.key] ?? "fix_connect";
  $("doctor-fix").textContent = t(fix);
  $("doctor-fix").dataset.action = fix;
  $("doctor-fix").hidden = answer.key === "doctor_servers";
}

async function checkProtect() {
  $("protect-advice").hidden = true;
  $("doctor-fix").hidden = true;
  $("protect-mark").className = "";
  $("protect-mark").replaceChildren(icon("shield_check"));
  $("protect-head").textContent = t("protect_wait");
  $("protect-text").textContent = "";
  try {
    const answer = await api("/api/protect");
    $("protect-mark").className = answer.protected ? "on" : "off";
    $("protect-mark").replaceChildren(icon(answer.protected ? "check" : "x"));
    $("protect-head").textContent = t(answer.protected ? "protect_on" : "protect_off");
    $("protect-text").textContent = t(answer.protected ? "protect_on_text" : "protect_off_text", answer.ip);
    haptic(answer.protected ? "success" : "warning");
    if (!answer.protected) await showAdvice();
  } catch {
    $("protect-head").textContent = t("failed");
  }
}

function openProtect() {
  go("protect", true);
  checkProtect();
}

async function sendTV(event) {
  const code = $("tv-code").value.trim();
  if (!/^\d{5}$/.test(code)) {
    showError(t("tv_bad"));
    return;
  }
  event.target.disabled = true;
  try {
    await api("/api/tv", "POST", { code });
    $("tv-code").value = "";
    celebrate();
    toast(t("tv_done"));
  } catch {
    showError(t("failed"));
  } finally {
    event.target.disabled = false;
  }
}

async function giveDays(event) {
  const to = $("give-to").value.trim().replace(/^@/, "");
  const days = Number.parseInt($("give-days").value, 10);
  if (!/^[A-Za-z0-9_]{4,32}$/.test(to) || !(days >= 1 && days <= me.give_max)) {
    showError(t("give_bad"));
    return;
  }
  event.target.disabled = true;
  try {
    render(await api("/api/give", "POST", { to, days }));
    $("give-to").value = $("give-days").value = "";
    celebrate();
    toast(t("give_done"));
    go("home");
  } catch {
    showError(t("failed"));
  } finally {
    event.target.disabled = false;
  }
}

function renderVotes(votes) {
  const most = Math.max(1, ...votes.options.map((o) => o.votes));
  $("vote-list").replaceChildren(...votes.options.map((option) => {
    const fill = make("i", "fill");
    fill.style.width = `${(option.votes / most) * 100}%`;
    const row = make("button", "row vote", fill, make("span", "", option.name), make("span", "end", String(option.votes)));
    row.setAttribute("aria-pressed", String(votes.mine === option.code));
    row.addEventListener("click", async () => {
      haptic("tap");
      try {
        renderVotes(await api("/api/vote", "POST", { code: votes.mine === option.code ? "" : option.code }));
      } catch {
        showError(t("failed"));
      }
    });
    return row;
  }));
}

async function openVote() {
  go("vote", true);
  try {
    renderVotes(await api("/api/vote"));
  } catch {
    showError(t("failed"));
  }
}

async function startTrial(event) {
  haptic("tap");
  event.target.disabled = true;
  try {
    render(await api("/api/trial", "POST"));
    celebrate();
  } catch {
    showError(t("failed"));
    event.target.disabled = false;
  }
}

let open = null;

function openSheet(device) {
  open = device;
  $("sheet-name").textContent = device.name;
  $("sheet-state").textContent = live.devices[device.slot]?.state ?? "";
  $("sheet-rename").hidden = true;
  $("sheet-input").placeholder = t("name_hint");
  const entry = (name, label, handler, className = "ghost") => {
    const button = make("button", className, icon(name), make("span", "", label));
    button.addEventListener("click", handler);
    return button;
  };
  $("sheet-actions").hidden = false;
  $("sheet-actions").replaceChildren(
    entry("power", t("device_connect"), () => openHapp(device.connect), "primary"),
    entry("send", t("device_family"), () => {
      tg.openTelegramLink("https://t.me/share/url?url=" + encodeURIComponent(device.family) +
        "&text=" + encodeURIComponent(t("family_share")));
    }),
    entry("copy", t("device_copy"), (e) => copy(e.currentTarget.lastChild, device.link)),
    entry("edit", t("device_rename"), () => {
      $("sheet-actions").hidden = true;
      $("sheet-rename").hidden = false;
      $("sheet-input").value = device.name;
      $("sheet-input").focus();
    }),
    entry("refresh", t("device_reissue"), () => askReissue(device)),
    entry("trash", t("device_remove"), () => askRemove(device), "ghost danger"),
  );
  $("sheet").hidden = false;
}

function closeSheet() {
  $("sheet").classList.add("closing");
  setTimeout(() => {
    $("sheet").hidden = true;
    $("sheet").classList.remove("closing");
    open = null;
  }, 240);
}

async function deviceAction(body) {
  try {
    render(await api("/api/device", "POST", body));
    closeSheet();
    loadLive();
  } catch (error) {
    showError(t(error.status === 409 ? "limit" : "failed"));
  }
}

function askReissue(device) {
  const ask = t("reissue_ask", device.name);
  const answer = (yes) => {
    if (yes) deviceAction({ action: "reissue", slot: device.slot });
  };
  if (tg.isVersionAtLeast?.("6.2")) tg.showConfirm(ask, answer);
  else answer(window.confirm(ask));
}

function askRemove(device) {
  const ask = t("remove_ask", device.name);
  const answer = (yes) => {
    if (yes) deviceAction({ action: "remove", slot: device.slot });
  };
  if (tg.isVersionAtLeast?.("6.2")) tg.showConfirm(ask, answer);
  else answer(window.confirm(ask));
}

async function buy(method) {
  const gift = $("gift").checked;
  const to = gift ? $("gift-to").value.trim().replace(/^@/, "") : "";
  if (to && !/^[A-Za-z0-9_]{4,32}$/.test(to)) {
    showError(t("gift_to_bad"));
    return;
  }
  $("buy").disabled = true;
  try {
    const invoice = await api("/api/invoice", "POST", { plan: planCode(), gift, to, method });
    if (invoice.page) {
      // A crypto invoice lives in @CryptoBot, so it opens inside Telegram; the
      // SBP page opens in the browser.
      if (invoice.page.startsWith("https://t.me/")) tg.openTelegramLink(invoice.page);
      else tg.openLink(invoice.page);
      if (!gift) watchPayment();
      return;
    }
    const finished = () => {
      celebrate();
      if (gift) toast(t("gift_sent"));
      go("home");
      // The bot extends the subscription a moment later, so look twice.
      setTimeout(refresh, 1500);
      setTimeout(refresh, 4000);
    };
    if (invoice.done) {
      finished();
      return;
    }
    tg.openInvoice(invoice.link, (status) => {
      if (status === "paid") finished();
      else if (status === "failed") showError(t("failed"));
    });
  } catch {
    showError(t("failed"));
  } finally {
    $("buy").disabled = false;
  }
}

// After a payment page opens, the page keeps looking for the subscription to
// grow, so the person sees the result the moment they come back from the bank.
let paymentWatch;

function watchPayment() {
  const before = me.expires_ms ?? 0;
  const pausedBefore = me.paused_left_ms ?? 0;
  const wasActive = me.active;
  const started = Date.now();
  clearInterval(paymentWatch);
  paymentWatch = setInterval(async () => {
    if (Date.now() - started > 15 * 60 * 1000) {
      clearInterval(paymentWatch);
      return;
    }
    try {
      const next = await api("/api/me");
      if ((next.expires_ms ?? 0) > before || (next.active && !wasActive) ||
          (next.paused_left_ms ?? 0) > pausedBefore) {
        clearInterval(paymentWatch);
        render(next);
        go("home");
        celebrate();
        toast(t("paid_ok"));
      }
    } catch {
      // The next look tries again.
    }
  }, 3000);
}

function planCode() {
  return pick.duration + pick.users + pick.servers;
}

async function copy(button, value) {
  try {
    await navigator.clipboard.writeText(value);
    const label = button.textContent;
    button.textContent = t("copied");
    haptic("success");
    setTimeout(() => { button.textContent = label; }, 2000);
  } catch {
    showError(t("manual"));
  }
}

async function setLang(code) {
  if (code === lang) return;
  haptic("tap");
  try {
    render(await api("/api/lang", "POST", { lang: code }));
  } catch {
    showError(t("failed"));
  }
}

$("buy").addEventListener("click", () => buy("stars"));
$("buy-card").addEventListener("click", () => buy("card"));
$("buy-sbp").addEventListener("click", () => buy("sbp"));
$("buy-platega").addEventListener("click", () => buy("platega"));
$("buy-crypto").addEventListener("click", () => buy("crypto"));
$("gift").addEventListener("change", renderSum);
$("device-add").addEventListener("click", () => deviceAction({ action: "add" }));
$("guide-download").addEventListener("click", () => tg.openLink(downloadLink()));
$("guide-add").addEventListener("click", () => openHapp(me.connect));
$("tile-devices").addEventListener("click", () => go("devices"));
$("tile-friends").addEventListener("click", () => go("friends", true));
$("tile-doctor").addEventListener("click", openProtect);
$("protect-again").addEventListener("click", checkProtect);
$("tv-send").addEventListener("click", sendTV);
$("give-send").addEventListener("click", giveDays);
$("status-page").addEventListener("click", () => tg.openLink(location.origin + "/status"));
$("tile-support").addEventListener("click", openSupport);
$("doctor-support").addEventListener("click", openSupport);
$("doctor-fix").addEventListener("click", (e) => {
  const action = e.target.dataset.action;
  if (action === "fix_connect") openHapp(me.connect);
  else if (action === "fix_resume") resumeNow();
  else go(action === "fix_renew" ? "plans" : "home");
});
$("sheet-close").addEventListener("click", closeSheet);
$("sheet").addEventListener("click", (e) => { if (e.target === $("sheet")) closeSheet(); });
$("sheet-save").addEventListener("click", () => {
  deviceAction({ action: "rename", slot: open.slot, name: $("sheet-input").value });
});
$("copy-ref").addEventListener("click", (e) => copy(e.target, me.ref));
$("share").addEventListener("click", () => {
  const url = "https://t.me/share/url?url=" + encodeURIComponent(me.ref) +
    "&text=" + encodeURIComponent(t("share_text"));
  tg.openTelegramLink(url);
});
for (const choice of ["auto", "dark", "light"]) {
  $("theme-" + choice).addEventListener("click", () => {
    haptic("tap");
    window.themeChoice.set(choice);
    applyTheme();
  });
}
$("lang-ru").addEventListener("click", () => setLang("ru"));
$("lang-en").addEventListener("click", () => setLang("en"));
tg.BackButton.onClick(() => go(trail.pop() ?? "home", false, true));
tg.onEvent?.("themeChanged", applyTheme);

applyTheme();
// The page never stays blank. Opened outside Telegram it says where to go;
// inside Telegram a failed load offers another try.
function showClosed() {
  const inside = Boolean(tg.initData);
  $("closed-title").textContent = t(inside ? "load_title" : "closed_title");
  $("closed-text").textContent = t(inside ? "load_failed" : "closed_text");
  $("closed-go").textContent = t(inside ? "retry" : "open_bot");
  $("tabs").hidden = true;
  for (const screen of document.querySelectorAll("main > section")) {
    screen.hidden = screen.id !== "screen-closed";
  }
}

$("closed-go").addEventListener("click", () => {
  if (!tg.initData) {
    location.href = botLink;
    return;
  }
  refresh().catch(showClosed);
});

const start = tg.initData ? refresh() : Promise.reject(new Error("outside Telegram"));
start.catch(showClosed).finally(() => {
  window.splash.hide();
  setTimeout(() => orbFlow?.kick(), 1500); // the drops open up as the page appears
});

window.addEventListener("focus", () => { if (me) refresh().catch(() => {}); });
