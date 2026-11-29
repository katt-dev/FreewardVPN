// Shows the same numbers the bot reports, refreshed once a minute, in the
// language of the visitor's browser.
const russian = window.freewardLanguage.get() === "ru";
const words = russian ? {
  title: "Как мы работаем", intro: "Эта страница обновляется сама и ничего не скрывает, аварии тоже.",
  uptime: "работали в этом месяце", servers: "Серверы", outages: "Аварии", home: "На главную",
  up: "Работает", down: "Сейчас чиним", minutes: "мин.", going: "Идёт уже", bonus: "всем начислено дней",
  clean: "Аварий не было", always: "За всё время наблюдений", week: "времени за неделю", fresh: "новый сервер",
} : {
  title: "How we're doing", intro: "This page updates by itself and hides nothing, outages included.",
  uptime: "up this month", servers: "Servers", outages: "Outages", home: "Home",
  up: "Working", down: "Being fixed", minutes: "min", going: "Going on for", bonus: "days added for everyone",
  clean: "No outages", always: "Since we started watching", week: "of the week", fresh: "new server",
};
document.documentElement.lang = russian ? "ru" : "en";
document.querySelectorAll("[data-t]").forEach((el) => { el.textContent = words[el.dataset.t]; });

const line = (title, note, state) => {
  const row = document.createElement("div");
  row.className = "row";
  const text = document.createElement("span");
  text.textContent = title;
  const small = document.createElement("small");
  small.textContent = note;
  text.append(small);
  const dot = document.createElement("i");
  dot.className = "dot " + state;
  row.append(text, dot);
  return row;
};

async function load() {
  const res = await fetch("/api/status");
  if (!res.ok) return;
  const status = await res.json();
  document.getElementById("uptime").textContent = status.checks ? `${status.uptime}%` : "—";
  document.getElementById("servers").replaceChildren(...(status.servers ?? []).map(
    (s) => line((russian ? s.name_ru || s.name : s.name).replace(/\p{Regional_Indicator}/gu, "").trim(),
      `${s.up ? words.up : words.down} · ${s.week ? `${russian ? s.week.replace(".", ",") : s.week} ${words.week}` : words.fresh}`,
      s.up ? "on" : "off")));
  const incidents = (status.incidents ?? []).map((i) => line(i.start,
    (i.open ? `${words.going} ${i.minutes} ${words.minutes}` : `${i.minutes} ${words.minutes}`) +
    (i.bonus_days ? `, ${words.bonus}: ${i.bonus_days}` : ""), i.open ? "off" : ""));
  if (!incidents.length) incidents.push(line(words.clean, words.always, "on"));
  document.getElementById("incidents").replaceChildren(...incidents);
}

load();
setInterval(load, 60000);
