# Настройка нового бота в @BotFather

Аватарка: `avatar-dark.png` или `avatar-light.png` из этой папки.
Картинка панели приветствия: `description-640x360.png`.

Описания на обоих языках и команды бот выставляет сам при каждом запуске из `internal/bot/texts.go`
(`bot_about`, `bot_description`). Текст ниже приведён для справки: вводить его не нужно, а изменения в BotFather бот перезапишет.

## Имя (/setname)

Freeward VPN

## Короткое описание (/setabouttext)

RU, до 120 символов:

Приватность. Стабильность. Честность. 3 дня бесплатно, трафик без лимита, подключение в пару нажатий.

EN:

Privacy. Stability. Integrity. 3 days free, unlimited traffic, connected in a couple of taps.

## Описание (/setdescription)

RU, видно до нажатия «Запустить»:

Freeward VPN: приватность, стабильность, честность.

• 3 дня бесплатно, без карты
• Трафик без лимита на всех тарифах
• Подключение в пару нажатий
• От 59 ₽ в месяц
• Серверы, которые следят за собой сами
• Открытый код

Нажмите «Запустить».

EN:

Freeward VPN: privacy, stability, integrity.

• 3 days free, no card needed
• Unlimited traffic on every plan
• Connected in a couple of taps
• From 59 ₽ a month
• Servers that look after themselves
• Open source

Tap Start.

## Команды (/setcommands)

Бот выставляет их сам при запуске, вручную вводить не нужно.

## Мини-приложение

После покупки домена: /mybots → бот → Bot Settings → Configure Mini App → адрес `https://ВАШ-ДОМЕН:2053/app/`.

## Куда вписать новый токен

Переменная среды `FREEWARD_VPN_BOT_TOKEN`, на сервере в `/etc/freeward.env`.
