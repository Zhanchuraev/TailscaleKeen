# Изменения

## 14.6.0

- [Доступ устройств](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/lan-146.ru.md) переносит автоприём со службы S99tsk-home-routes после проверки доверия и подтверждения владельца. В приоритетах Tailscale и ZeroTier можно сравнить пути и задать пороги по задержке.
- [Управление маршрутами](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/routing-146.ru.md) проверяет неактивные одобрения целых публичных подсетей. Для отдельных адресов и подсетей предусмотрены разные задания. Срок наблюдения за подсетями составляет семь дней.
- [Состояние и карта сети](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/map-146.ru.md) показывают текущий простой отдельно от завершённых обрывов, поддерживают выбор периода и отчёты Linux-агента. Для событий Headscale за 7 и 30 дней обновите [tsk-events](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/controller-history.ru.md) отдельно.
- [Управление сетью](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/admin-146.ru.md) готовит установщики для независимого Headscale и поддерживаемых сетей tsrecorder, помогает с Tailnet Lock, условиями Device Posture и обновлением ключа подходящего узла Linux.
- [Мастер замены USB](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.6.0/docs/usb-146.ru.md) помогает создать, проверить и восстановить образ на отдельном компьютере Linux. Прошивка роутера в образ не входит.
- [Разные Exit Node](docs/routing-146.ru.md) получили автоматическую выдачу шлюзов через существующий DHCP-сервер dnsmasq на отдельном Linux-компьютере. Штатный DHCP роутера не меняется.

Обновление не запускает новые задания, не снимает одобрения, не отключает накопители и не расширяет права других панелей.

## 14.0.0

В «Доступе устройств» можно проверить путь к конкретному IP и подготовить переход со службы S99tsk-home-routes. Панель показывает выбранные источники, исключения и препятствия. Остановка и возврат старой службы требуют SSH. При обновлении она продолжает работать.

На карте сети выберите до восьми роутеров для проверки одного узла. Таблица покажет, где получен ответ, а где истекло время ожидания. В общей хронологии появился отдельный источник событий Headscale. Для него нужен [сборщик на VPS](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.0.0/docs/controller-history.ru.md). Журнал доступен владельцу привязанной панели.

В «Управлении сетью» можно выбрать отдельные адреса в групповом задании очистки одобрений, настроить период предупреждения о ключах и подготовить план независимой сети по домену. Расширены условия доступа для официального Tailscale.

Поиск в списке клиентов сохраняет фокус и фильтрует строки на месте. Проверка обновления охватывает дополнительные сценарии LAN, AWG, Taildrop и подключения к роутеру.

Обновление сохраняет клиент Tailscale, права и сетевые настройки. В версиях до 1.11.0 включительно при ошибке `Incomplete release assets` нужен [разовый переход через SSH](https://github.com/Zhanchuraev/TailscaleKeen/blob/v14.0.0/README.ru.md#переход-на-tailscalekeen-1111).

## 13.8.0

В «Доступе устройств» выберите доверенные узлы для всего сегмента LAN. Новые устройства этого сегмента получат доступ к разрешённым частным подсетям. Панель проверит конфликты с локальными маршрутами, ZeroTier и правилами прокси. При наличии отдельной службы автоприёма панель покажет её правила и исключит двойное управление.

На карте сети можно сопоставить обрывы, восстановления и пропажу подсетей с состоянием узлов в Headscale. В «Резерве подсетей» доступны IPv6, проверка TCP-порта и длительность наблюдаемого сбоя. Пробы идут по активному пути.

В управлении сетью появились групповой план очистки одобрений Headscale, повторное открытие плана отдельной сети и экспорт Caddyfile. Для официального Tailscale добавлены подтверждаемый отзыв прежнего ключа регистрации при замене и условия доступа для нескольких операционных систем.

В «Приоритете сетей» откройте JSON с профилями Exit Node и проверьте шлюзы всех клиентов до запуска. Одновременные выходы требуют отдельного Linux-хоста. На самом роутере остаётся один активный выход.

В резервных копиях можно выбрать отдельные настройки Entware для переноса на другую модель и оценить место для полного образа USB. Распаковка идёт в новую папку. Для снятия полного образа используйте отключённый накопитель и отдельный компьютер.

При обновлении сохраняются клиент Tailscale и сетевые настройки. Новые разрешения, автоматический приём и задания очистки требуют отдельного включения.

## 13.2.1

Веб-панель получила новое оформление в стиле Netcraze Ultra. Обновлены надпись TailscaleKeen, значки меню, цвета, вкладки, таблицы и выпадающие списки. Шрифт Roboto и значки загружаются с роутера.

В свёрнутом меню нажмите значок раздела. Меню откроется поверх страницы и закроется после перехода, по Esc или по щелчку за его пределами. Чтобы развернуть меню постоянно, нажмите стрелку внизу.

В системном мониторе обновлены карточки, график трафика и индикатор подключения. Быстрые ссылки видны и при свёрнутом меню. На телефоне сохранены крупные кнопки, длинные ряды вкладок переносятся. В карточке клиента для адресов IPv4 и IPv6 отведены отдельные строки с кнопками копирования.

Обновление касается только оформления и навигации. Порядок карточек, избранное, тема, клиент Tailscale и сетевые настройки сохраняются.

## 13.1.1

Перед остановкой клиента панель повторно проверяет место для установки Tailscale-AWG и восстановления предыдущей версии. Если загрузка и резервная копия заняли слишком много места, VPN продолжает работать.

Включает изменения 13.1.0. Раздел AmneziaWG определяет последний стабильный выпуск на GitHub и проверяет оба файла ARM64. Избранное находится у заголовка страницы, поиск открывается через лупу. Для входа в домашнее облако используется только портал. Если шлюз установлен отдельно, обновите и его [по инструкции](docs/portal.ru.md).

## 13.1.0

- **AmneziaWG**. Панель сама проверяет последний стабильный выпуск LiuTangLei для Linux ARM64. Перед установкой сверяет версию, размеры и SHA-256 клиента и службы с GitHub, манифестом и списком контрольных сумм. Если выпуск изменился после подтверждения, проверку нужно повторить. Официальный клиент остаётся основным.
- **Домашнее облако**. Для входа в браузере используется только портал. Обновите также отдельную службу портала с помощью файла из этого выпуска. Для файловой службы нужны только локальный REST API и WebDAV. Подробности в [инструкции](docs/portal.ru.md).
- **Меню**. Звезда избранного перенесена к заголовку страницы. Для поиска разделов оставлена лупа на верхней панели. Сохранённое избранное остаётся на месте.

## 13.0.2

Проверка избранного в Chrome теперь дожидается обновления списка и сверяет имена файлов. Исправлен вход в облако через прокси, который удаляет заголовок Origin. Каждый POST по-прежнему требует cookie и токен своей сессии. При отдельной установке шлюза замените и его исполняемый файл.

- **Домашнее облако**. Новый веб-интерфейс с поиском, избранным, просмотром фото и видео, корзиной, версиями файлов и отзывом ссылок.
- **Сетевой диск**. Отдельный адрес WebDAV для компьютеров и мобильных клиентов. Владелец включает доступ в панели и выдаёт его нужным пользователям.
- **Пользователи**. Редактирование квот, права на общие папки, история входов и удаление отключённых учётных записей с сохранением файлов.
- **Копирование**. Вкладка синхронизации объединяет переход к обмену между роутерами и настройку версионных копий на VPS. В ZHeadscale 0.30.0 добавлена загрузка фотографий через WebDAV.

SFTPGo и шлюз устанавливаются отдельно. Обновление панели не открывает доступ из интернета, не включает синхронизацию и не меняет маршруты.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.2/docs/portal.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.2/docs/portal.md)

## 13.0.1

Исправлен вход в облако через прокси, который удаляет заголовок Origin. Каждый POST по-прежнему требует cookie и токен своей сессии. При отдельной установке шлюза замените и его исполняемый файл.

- **Домашнее облако**. Новый веб-интерфейс с поиском, избранным, просмотром фото и видео, корзиной, версиями файлов и отзывом ссылок.
- **Сетевой диск**. Отдельный адрес WebDAV для компьютеров и мобильных клиентов. Владелец включает доступ в панели и выдаёт его нужным пользователям.
- **Пользователи**. Редактирование квот, права на общие папки, история входов и удаление отключённых учётных записей с сохранением файлов.
- **Копирование**. Вкладка синхронизации объединяет переход к обмену между роутерами и настройку версионных копий на VPS. В ZHeadscale 0.30.0 добавлена загрузка фотографий через WebDAV.

SFTPGo и шлюз устанавливаются отдельно. Обновление панели не открывает доступ из интернета, не включает синхронизацию и не меняет маршруты.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.1/docs/portal.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.1/docs/portal.md)

## 13.0.0

- **Домашнее облако**. Новый веб-интерфейс с поиском, избранным, просмотром фото и видео, корзиной, версиями файлов и отзывом ссылок.
- **Сетевой диск**. Отдельный адрес WebDAV для компьютеров и мобильных клиентов. Владелец включает доступ в панели и выдаёт его нужным пользователям.
- **Пользователи**. Редактирование квот, права на общие папки, история входов и удаление отключённых учётных записей с сохранением файлов.
- **Копирование**. Вкладка синхронизации объединяет переход к обмену между роутерами и настройку версионных копий на VPS. В ZHeadscale 0.30.0 добавлена загрузка фотографий через WebDAV.

SFTPGo и шлюз устанавливаются отдельно. Обновление панели не открывает доступ из интернета, не включает синхронизацию и не меняет маршруты.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.0/docs/portal.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v13.0.0/docs/portal.md)

## 12.6.1

Выпуск включает **Облако** из 12.6.0. В английском интерфейсе раздел теперь называется **Cloud** и в боковом меню. Добавлена проверка названия при первом открытии панели на обоих языках.

- **Домашнее облако** показывает состояние службы и доступное место на USB. Владелец создаёт пользователям отдельные папки с квотой, задаёт пароли и может приостановить доступ.
- **Облако VPS** доступно из нового раздела и из файлового менеджера. **Синхронизация** по запросу или расписанию копирует выбранные файлы владельца с USB на VPS с сохранением версий.
- SFTPGo устанавливается отдельно. Обновление сохраняет текущие настройки сети и не включает передачу файлов.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.6.1/docs/home-cloud.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.6.1/docs/home-cloud.md)

## 12.6.0

- **Облако → Домашнее облако** показывает состояние локальной службы, домена и USB-диска. Войти в облако можно по кнопке из панели.
- Владелец панели может создавать пользователей облака с отдельной папкой и квотой, менять пароли, закрывать и возвращать доступ без удаления файлов.
- **Облако VPS** доступно из нового раздела и из файлового менеджера. **Синхронизация** сохраняет версии выбранных файлов с USB на VPS вручную или по расписанию. Доступ к файлам других пользователей не требуется.
- Обновление сохраняет сетевые настройки. Оно не устанавливает SFTPGo, не публикует домен и не включает передачу файлов.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.6.0/docs/home-cloud.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.6.0/docs/home-cloud.md)

## 12.5.1

Исправлены подписи нижней панели на узких экранах. У папок и файлов в облаке теперь такие же значки, как на USB. Проверены оба языка на ширине 320 пикселей. Выпуск включает все пять изменений версии 12.5.0.

- **Облако VPS** в файловом менеджере. Сохранение проверенного подключения, загрузка с телефона и компьютера, папки, перенос, переименование, удаление и остаток квоты. Нужна служба tsk-replica 12.5.
- **Управление сетью** сравнивает доступ по действующим правилам и черновику, отмечает пересечения и устаревшие разрешения. Добавлен выбор нескольких условий Device Posture.
- **Приоритет сетей** показывает фактический интерфейс, проверяет TCP или ICMP и по желанию выбирает путь по задержке. Мастер отдельных Exit Node готовит план для Linux-шлюза.
- **Перенос Entware** проверяет совместимость устройства, разницу в пакетах и результат распаковки на отдельный диск. Активация вручную.
- **Простой режим** объединяет подсказки и переходы к настройкам. Новые сетевые правила и задания при обновлении не включаются.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.5.1/docs/release-125.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.5.1/docs/release-125.md)

## 12.5.0

- **Облако VPS** в файловом менеджере. Сохранение проверенного подключения, загрузка с телефона и компьютера, папки, перенос, переименование, удаление и остаток квоты. Нужна служба tsk-replica 12.5.
- **Управление сетью** сравнивает доступ по действующим правилам и черновику, отмечает пересечения и устаревшие разрешения. Добавлен выбор нескольких условий Device Posture.
- **Приоритет сетей** показывает фактический интерфейс, проверяет TCP или ICMP и по желанию выбирает путь по задержке. Мастер отдельных Exit Node готовит план для Linux-шлюза.
- **Перенос Entware** проверяет совместимость устройства, разницу в пакетах и результат распаковки на отдельный диск. Активация вручную.
- **Простой режим** объединяет подсказки и переходы к настройкам. Новые сетевые правила и задания при обновлении не включаются.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.5.0/docs/release-125.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.5.0/docs/release-125.md)

## 12.0.1

- В выпуск вошли все функции 12.0. В браузерном тесте роль владельца теперь задаётся в ответе API до открытия раздела файлов. Проверка 12.0.0 обнаружила гонку при загрузке тестовой сессии, поэтому та версия не выпускалась.

- **Передачи.** Докачка папок с проверкой исходных данных, сравнение перед синхронизацией, до двух потоков и очереди получателей. Лимит прямой передачи между панелями повышен до 1 ТиБ.
- **Облако.** В tsk-replica 12 добавлены корзина, хранение предыдущей версии папки, поиск, сортировка, отдельные логины и лимиты скачивания. Для синхронизации можно задать интервал от 15 минут до суток.
- **Диагностика.** Карта сопоставляет события до 32 удалённых панелей, показывает скорость и вероятное место обрыва. Архив за 24 часа включается отдельно.
- **Headscale.** Для новых проектов с разрешением на управление доступны запуск, остановка, перезапуск и настройка HTTPS через Caddy. В редакторе добавлены via и SCTP. Плановая замена сохранённого API-токена проверяет чтение повторно при входе или обновлении списка.
- Панель сохраняет действующие права. Службы VPS устанавливаются отдельно. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.0.1/docs/release-12.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v12.0.1/docs/release-12.md)

## 11.5.1

- При изменении доступа к папке карточка получателя сразу заменяет закрытый список пользователей. Устранено кратковременное дублирование элементов подтверждения. В этот выпуск включены все пять этапов 11.1–11.5.
- **Файлы.** Копирование между USB-дисками роутеров до 64 ГиБ и 512 объектов, перетаскивание папки, выбор каталога на получателе. Владелец может включить продолжение передачи файлов и готовых архивов после перезапуска. Для папок нужен повторный запуск. У Taildrop прежний лимит 2 ГиБ.
- **Собственное облако.** Отдельная служба tsk-replica 11.5 поддерживает копии до 64 ГиБ, бессрочные ссылки с паролем, продление и общий каталог из 2–16 папок. Для новых синхронизируемых папок неизменившиеся файлы берутся из предыдущего снимка на VPS.
- **Независимые выходы.** Помощник exit-profiles на отдельном Linux-хосте запускает до 16 профилей, принимает группы до 32 клиентов и проверяет резервные выходы. Шлюзы на клиентах назначаются вручную.
- **Headscale.** Владелец может запустить заранее разрешённый проект через дополнительную службу tsk-deployer. Мастер переноса проверяет повторную регистрацию в другой сети. Добавлены поиск, дублирование и наборы служб в редакторе, контроль сроков ключей и выбор одобрений для очистки.
- **Диагностика.** Журнал Direct, DERP и Peer Relay за 24 часа, сравнение обрывов на нескольких роутерах и выделение повторных сбоев. Приоритет Tailscale или ZeroTier для пересекающихся IPv6 ULA доступен группам.
- Обновление панели сохраняет настройки. Для новых возможностей VPS и отдельных шлюзов нужно установить соответствующие службы на Linux. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v11.5.1/docs/release-115.ru.md) · [English](https://github.com/Zhanchuraev/TailscaleKeen/blob/v11.5.1/docs/release-115.md)

## 11.0.1

- Порядок роутеров в сравнении путей и отображении циклов Exit Node сохраняется при разной скорости ответов. Версия 11.0.1 включает все изменения этапов 10.6–11.0.
- Публичные ссылки получили короткие имена с паролем, три варианта фона и исключения для файлов и подпапок. Отдельная служба tsk-replica 11 на VPS поддерживает автономные папки с загрузкой отдельных файлов или ZIP и почасовой синхронизацией по выбору владельца.
- В расширенном запросе можно принять папку или до 256 файлов по 64 ГиБ. Два файла передаются параллельно, после обрыва можно продолжить с подтверждённого блока. Уведомления о приёме появляются в панели.
- В «Мои роутеры → Файлы» появились общий поиск по USB, сводка дисков и публикаций. Перетаскивание передаёт один файл до 2 ГиБ через Taildrop с подтверждением. Нужны действующие разрешения.
- Приоритет IPv6 доступен для отдельных клиентов LAN при пересечении сетей Tailscale и ZeroTier. В диагностике можно сравнить маршрут или ответ HTTPS с нескольких роутеров, увидеть циклы Exit Node и признаки возврата пакета в туннель.
- Сокращено число повторных открытий файлов при сборке ZIP. Расширены проверки восстановления, мобильного интерфейса и ограничений доступа. Обновление сохраняет настройки сети и действующие ссылки.

[Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v11.0.1/docs/release-11.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v11.0.1/docs/release-11.md)

## 10.5.0

- По уже опубликованной ссылке можно искать в подпапках, сортировать, просматривать файлы и скачивать выбранное одним ZIP. Докачка в течение часа требует разрешения, неизменного содержимого и поддержки Range и If-Range.
- Приоритет Tailscale или ZeroTier для вложенных сетей IPv4 распространяется на допущенные устройства и группы. Для роутера добавлены локальные IPv6 ULA. Для одновременных Exit Node подготовлены профили и отдельная экспериментальная утилита для Linux.
- На карте доступна проверка TSMP с двух роутеров по отдельному разрешению. Добавлены история одного узла, признаки отключения и оценка времени до 85 °C при устойчивом росте температуры.
- В Headscale можно запланировать еженедельные партии очистки из заранее проверенного списка. Для Tailscale добавлены фильтры ключей, редактор Device Posture и просмотр истории Tailnet Lock.
- Мастер переноса настроек помогает заменить роутер. Владелец может проверить системный архив и восстановить Entware и startup-config в отдельную папку второго USB-диска. Рабочая система остаётся на месте. Локальная системная копия содержит секреты без шифрования.
- Обновление не включает новые права и задания. Для разных Exit Node требуется отдельный Linux-хост и ручная настройка шлюзов.

[Русская инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v10.5.0/docs/release-105.ru.md) · [English guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v10.5.0/docs/release-105.md)

## 10.0.0

- Переработаны страницы скачивания на компьютере и телефоне. Можно открыть папку, скачать её целиком или взять ZIP нужной подпапки. Кнопка «Скопировать ссылку на ZIP» создаёт адрес на основе той же публикации. Один архив расходует одну попытку из лимита. До 4096 объектов, без временного файла на роутере и без докачки ZIP.
- На других роутерах появились отдельные права для параметров ссылок, запросов файлов, копий VPS и Funnel. Прежние разрешения сохраняются.
- Добавлены публикация AAAA по выбору, правила IPv6 и 4via6 для устройств и приоритет вложенных сетей для роутера. Карта сравнивает два направления при наличии наблюдателей, диагностика показывает потери WAN, сводка событий поддерживает JSON.
- Владелец может управлять пользователями и приглашениями Tailscale, проверять атрибуты устройств, выпускать одноразовые ключи, настраивать передачу журналов и подписывать узлы с доверенного клиента. Доступность зависит от прав, API и вида сети.
- Добавлены мастера подготовки отдельного Headscale и записи SSH, а также аварийная копия Entware и startup-config через SSH. Обновление не разворачивает серверы и не включает запись.

[Инструкция и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v10.0.0/docs/release-10.ru.md)

**English**

- Redesigned file and folder pages support streaming ZIP downloads for a whole directory or one subfolder, including a direct ZIP URL. One limited attempt covers one archive. Up to 4,096 entries, no temporary archive, no ZIP resume.
- Remote file requests, link controls, VPS copies and Funnel have opt-in permissions. Existing grants are preserved.
- Optional AAAA, per-device IPv6 and 4via6, nested route priority for router traffic, two-way path observations and event exports.
- Cloud administration tools, independent Headscale and SSH recording configuration assistants, plus SSH-only Entware recovery to a staging directory. No automatic server deployment.

[Guide and limits](https://github.com/Zhanchuraev/TailscaleKeen/blob/v10.0.0/docs/release-10.md)

## 9.0.1

Выпуск объединяет изменения 9.0. Тег 9.0.0 не прошёл тест IPv6 из-за неподходящего имени виртуального интерфейса. Теперь проверяются отказ на чужом интерфейсе, работа с OpkgTun и отсутствие выхода IPv6 через провайдера.

This release includes the full 9.0 update. The 9.0.0 tag stopped at an IPv6 test using the wrong tunnel name. The test now covers both interface rejection and the supported OpkgTun path, including a missing upstream.

**Русский**

- **Публичные ссылки**. Управление активными скачиваниями, докачка с лимитом, настройка страницы, предпросмотр, отдельные папки и скорость для получателей. По одному запросу можно получить несколько файлов. Для автономной копии на VPS нужна служба tsk-replica. Отзывайте копию отдельно.
- **USB**. Обмен каждые 15 минут и выбор приоритетного роутера при конфликтах с сохранением предыдущей версии файла.
- **Маршруты**. Проверка пересечений, группы по подсети, сравнение источников по скорости. Явная публикация IPv6 требует работающего IPv6 у провайдера.
- **Мои роутеры → Центр управления**. Сверка четырёх параметров, история оповещений, общая таблица публикаций, выборочное обновление утилит Entware. Автоисправление и новые права выключены по умолчанию.
- **Управление**. До 16 профилей серверов, редактор правил облачного Tailscale, аудит, сетевые потоки, вебхуки и локальная выдача сертификатов при поддержке сервером.
- **Меню**. Основные разделы или экспертный режим, быстрые переходы на телефоне.

[Инструкция и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v9.0.1/docs/center-9.ru.md)

**English**

- Control and resume downloads, customize the landing page, preview files, assign per-user folders and speed caps, and accept multiple uploads. Independent VPS copies require tsk-replica and separate revocation.
- USB exchange adds a 15-minute interval and a preferred router with conflict copies.
- Review overlaps, group LAN clients by subnet, compare source speeds and opt into manual IPv6 publishing on supported networks.
- Control center compares four settings and unifies alerts, public links and selected Entware utility updates. Automatic corrections and new permissions start off.
- Switch between up to 16 controllers. Manage supported cloud policy, audit and flow logs, webhooks and local certificates.
- Choose Essentials or Expert navigation and use mobile shortcuts.

[Setup and limits](https://github.com/Zhanchuraev/TailscaleKeen/blob/v9.0.1/docs/center-9.md)

## 8.8.1

**Русский**

Тег 8.8.0 не прошёл проверку загрузки списков при переносе копий в Chrome. В 8.8.1 тесты дожидаются ответа роутера на русском и английском языках. Все четыре этапа вошли в один пакет.

- **Файлы → Публичные ссылки**. Один основной и до восьми дополнительных логинов с личными лимитами. Пауза, продление, общая скорость и журнал передач. Генератор пароля и копирование только что введённых данных по кнопке. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/public-links.ru.md#delivery)
- **Резервные копии**. Больше параметров удалённого клиента. Сравнение архивов с разными паролями и перенос выбранных параметров на новый роутер с копией для ручного возврата. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/backup-transfer.ru.md)
- **Состояние сети**. По выбору владельца панель сохраняет до 30 дней истории видимости устройств и обрывов. Диагностика сопоставляет предыдущие замеры и повторяющиеся события. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/monitor-83.ru.md)
- **Headscale**. Матрица доступа групп, временное разрешение на один порт и разовые приглашения временных устройств. Отзыв разрешения выполняет роутер. Если связь с сервером пропала, проверьте результат отзыва. Обновление не применяет новые правила. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/rooms.ru.md)

**English**

8.8.0 did not pass the Chrome check for remote backup lists. The 8.8.1 tests wait for asynchronous lists in both languages. This release combines all four stages.

- [Public links](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/public-links.md#delivery) support up to eight additional users, personal quotas, pause, renewal, bandwidth limits, transfer history, password generation and explicit copying of newly entered details.
- [Backup transfer](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/backup-transfer.md) adds remote client settings, comparison with separate passwords and selective migration with manual recovery.
- [Monitoring](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/monitor-83.md) adds optional 30-day event history and more evidence for outage diagnosis.
- [Headscale](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.8.1/docs/rooms.md) adds a group matrix, temporary port access and ephemeral invitations. The router revokes timed access. Verify revocation if connectivity fails. Upgrades leave policies intact.

## 8.4.1

**Русский**

- **Файлы → Публичные ссылки**. При публикации можно задать свой логин. Если указать только пароль, логин останется `file`.
- **Параметры → Доступ по ссылке**. Добавьте, смените или снимите пароль у файла или папки. Для смены только логина оставьте новый пароль пустым. Для снятия защиты нужно отдельное подтверждение. Адрес, QR-код, срок и статистика сохраняются.
- Управлять доступом можно и из раздела **Мои роутеры**, если обе панели обновлены и целевой роутер уже разрешил управление публикациями. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.1/docs/public-links.ru.md#access)

**English**

- **Files → Public links**. Set a custom username when publishing. The default username for password-protected links remains `file`.
- **Settings → Link access**. Add, change or remove a password for an existing file or folder. Leave the new password blank when changing only the username. Removing protection requires explicit confirmation. The URL, QR code, expiry and counters remain unchanged.
- Remote administration is available in **My routers** when both panels are updated and the target has granted publication rights. [Instructions](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.1/docs/public-links.md#access)

## 8.4.0

**Русский**

- **Маршрутизация**. Мастер Site-to-Site показывает изменения на двух роутерах и даёт до двух минут на проверку. Приоритет Tailscale или ZeroTier можно назначить группе допущенных клиентов. Для одного списка можно сравнить до восьми источников. [Настройка и откат](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/routing-82.ru.md)
- **Мониторинг**. Панель показывает рост потребления памяти, когда устройства появлялись в сети и пропадали, и какие события совпали с обрывом связи. На карте можно посмотреть соединения с точки зрения другого роутера, если он выдал отдельное разрешение. [Как читать результаты](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/monitor-83.ru.md)
- **Файлы на USB**. Прерванную загрузку можно продолжить после закрытия браузера. Сохранённые задания можно выбрать и запустить после перезапуска панели. Для зеркальной копии сначала проверьте список замен и удалений. Предыдущая папка останется в корзине. [Условия восстановления и зеркалирования](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/files-84.ru.md)

**English**

- **Routing**. Review and trial a Site-to-Site setup on both routers for up to two minutes. Apply Tailscale or ZeroTier preferences to groups of authorized clients. Compare up to eight sources per list. [Setup and rollback](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/routing-82.md)
- **Monitoring**. Review process memory trends, device presence history and events around a disconnect. An optional, separate permission allows the network map to show another router's perspective. [Reading the results](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/monitor-83.md)
- **USB files**. Resume an upload after closing the browser or select saved jobs to restart after a panel reboot. Preview replacements and deletions before mirroring a folder. The previous destination stays in the trash. [Requirements and recovery](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.4.0/docs/files-84.md)

## 8.1.0

**Русский**

- **Маршруты**. При конфликте политик видны оба списка, исходные строки и общий адрес или префикс. Нажмите строку, чтобы перейти к исправлению. До подтверждения действующие правила остаются прежними.
- **История трафика списков**. Суточные, недельные и 30-дневные показатели по минутным замерам. Запись почасовых итогов на накопитель включается отдельно. [Ограничения учёта](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.1.0/docs/lists-81.ru.md)
- **Файлы и VPS**. Восстановление из отдельного архива `.tskf` на чистом роутере, лимит скорости отправки и необязательная докачка на совместимом WebDAV. При обычном PUT повторная отправка идёт с начала. [Как восстановить файлы](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.1.0/docs/usb-transfer.ru.md#tskf)

**English**

- **Routing**. Resolve a policy collision by jumping to either original entry, including matches from DNS and compacted ranges.
- **List traffic**. Compare day, week and 30-day usage from minute samples. Hourly storage is opt-in. [Measurement details](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.1.0/docs/lists-81.md)
- **Files and VPS**. Recover a standalone `.tskf` file on a different router. Limit upload speed and resume verified parts on compatible WebDAV servers. Standard PUT restarts from the beginning. [Recovery guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.1.0/docs/usb-transfer.md#tskf)

## 8.0.0

**Русский**

- **Публикация маршрутов**. Сравните два разрешённых источника одного списка. При желании включите выбор по времени ответа. Вручную можно посмотреть трафик активных соединений по спискам.
- **Мои роутеры**. На карте можно выбрать несколько роутеров, сравнить настройки, открыть клиентов и проверить возврат подтверждённых изменений. [Управление и возврат](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/fleet-center.ru.md)
- **Файлы**. Встречные задания синхронизируют вложенные папки. Для локальных версий доступны продолжение копирования, квота и срок хранения. Зашифрованные копии можно отправлять на свой сервер WebDAV. [Настройка и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/usb-transfer.ru.md)
- **Диагностика**. Добавлены цепочка маршрута, история трафика внешних интерфейсов и предупреждение при совпадении снижения трафика с высокой нагрузкой или температурой. В боковом меню появился фильтр, в настройках меню — компактный режим.
- Обновление сохраняет прежний выбор источников, права доступа и расписания. [Проверка после обновления](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/network-8.ru.md)

**English**

- **Route publishing**. Compare two permitted sources for one list. Optionally select by response time. Inspect live connection counters grouped by list.
- **My routers**. Select routers on the map, compare settings, inspect clients and preview a rollback of confirmed changes. [Management and recovery](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/fleet-center.md)
- **Files**. Paired jobs synchronize nested folders. Local versions support resumed copies, quotas and retention. Optionally store encrypted copies on your WebDAV server. [Setup and limits](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/usb-transfer.md)
- **Diagnostics**. Inspect the expected path, WAN traffic history and warnings when traffic drops during high resource usage or heat. Filter sidebar sections and select compact desktop navigation.
- Upgrading retains existing source preferences, access grants and schedules. [Upgrade checks](https://github.com/Zhanchuraev/TailscaleKeen/blob/v8.0.0/docs/network-8.md)

## 7.0.0

**Русский**

- **Публикация маршрутов**. Объединяйте до четырёх подписок TXT, GeoSite и GeoIP. Перед сохранением проверьте исключения, пересечения и содержимое. Автозамена активного списка требует отдельного разрешения.
- **Мои роутеры**. Групповой доступ для 1–16 клиентов, копирование политики, управление DNS. При пробном изменении сети локальная или удалённая панель вернёт настройки через две минуты, если вы не подтвердите результат.
- **Файлы**. Односторонняя синхронизация папок с версиями, расписания копирования, восстановление в новую папку и очистка корзины по сроку. Все задания создаёт владелец.
- **Диагностика**. Сводка за 90 дней, статистика DNS по спискам, проверка соединений клиента и изменения Netfilter по компонентам. В меню шестерёнки можно настроить столбцы таблиц текущей страницы.
- Сохраните резервную копию перед обновлением. Установка не включает автоматические действия и не выдаёт новых прав.

**English**

- **Route publishing**. Merge up to four TXT, GeoSite or GeoIP feeds. Review exclusions, overlaps and entries before saving. Updating an active list requires explicit opt-in.
- **My routers**. Apply a policy to 1–16 clients, copy group policies and manage DNS. Unconfirmed local and remote network trials revert after two minutes.
- **Files**. One-way folder synchronization with version history, scheduled copies, recovery into a new folder and optional trash retention. Only the owner can set up jobs.
- **Diagnostics**. 90 days of daily summaries, per-list DNS counters, observed LAN connections and Netfilter changes by component. Use the gear menu to customize columns for the current page.
- Keep a backup before upgrading. Installation grants no new permissions and enables no new automatic actions.

## 6.0.0

**Русский**

- **Публикация маршрутов**. Импорт GeoSite и GeoIP из файла или по HTTPS. Для TXT-подписки можно разрешить замену одного активного списка по расписанию. Ручная правка его содержимого или политики требует повторного подтверждения.
- **DNS и выбор источника**. Проверка сайта с роутера, статистика запросов к спискам, выбор резервного источника по двум проверкам HTTPS. Отдельный DNS на порту 42587 с DoH или DoT, правилами по доменам и журналом в памяти. По умолчанию новые службы и автоматические действия выключены.
- **Мои роутеры**. Общие списки клиентов и публикаций, пробуждение через нужный роутер, журнал и перенос выбранных настроек с предварительным сравнением. Вкладки одного профиля с одинаковым доступом могут использовать общий опрос.
- **Файлы**. Пакетное копирование, возобновление передачи, права WebDAV и информация о месте на USB. Страница скачивания с QR-кодом для отдельного файла включается владельцем.
- Обновление сохраняет текущие права и маршруты. Роутеры с предыдущей версией могут не поддерживать отдельные команды. Обновляйте панели последовательно.

**English**

- **Route publishing**. Import GeoSite and GeoIP from a file or HTTPS. An opt-in TXT subscription can replace one active list on a schedule. Manual changes to its entries or policy require a fresh confirmation.
- **DNS and source selection**. Test a website from the router, count list queries and select a standby after two HTTPS checks. Optional DNS on port 42587 supports DoH and DoT upstreams, split rules and a memory-only journal. New listeners and automatic actions default to off.
- **My routers**. Combined client and publication views, targeted Wake-on-LAN, combined events and selective configuration transfer with a preview. Tabs in the same profile with identical grants can share an in-flight poll.
- **Files**. Batch copy, resumable transfers, WebDAV permissions and USB usage. The owner can enable a download page with a QR code for an individual file.
- The upgrade preserves existing grants and routes. Earlier versions may lack some remote commands. Upgrade one panel at a time.

## 5.0.0

**Русский**

- **Публикация маршрутов**. В редакторе списка можно объединять соседние адреса IPv4 без добавления лишних адресов, включая результаты DNS. Панель показывает повторы, учитывает ответы DNS для разрешённых поддоменов и сохраняет действующий ответ до истечения TTL. При приёме одноимённых списков можно выбрать основной источник.
- **Мои роутеры**. Графики температуры на одной шкале, сводка за час и выгрузка отчёта. При занятости роутера панель кратко повторяет чтение настроек. Сохранение и команды управления не дублируются.
- **Диагностика**. История состояния внешних подключений, переходов Direct, DERP и Peer Relay и отключений Tailscale. Проверка сайта показывает интерфейс, известный маршрут Tailscale и этап сбоя. Для временного сбоя до отправки HTTP возможна ещё одна попытка.
- **[Управление Headscale](docs/rooms.ru.md)**. До восьми заданий, контроль сроков ключей, групповое переименование с проверкой отката и до трёх зашифрованных снимков API. Восстановление политики начинается с черновика.
- **[Файлы USB](docs/usb-transfer.ru.md)**. Просмотр изображений, видео и текста, включая текст DOCX и ODT. [Запрос одного файла](docs/public-links.ru.md) с отдельным паролем, ограничением размера и срока. Получатель ссылки не видит папку. Для VPS проверьте проксирование пути `/u/`. Новые разрешения и задания включаются отдельно.

**English**

- **Route publishing** can combine adjacent IPv4 prefixes within one list, including DNS results, without adding addresses. The editor flags duplicates. Authorized split DNS reads reuse the current answer for its TTL. Subscribers can prefer one of the selected publishers for matching list names.
- **My routers** adds temperature charts on a shared scale, an hourly summary and a report download. A busy peer prompts a brief retry of settings reads only.
- **Diagnostics** separates Tailscale disconnections from missing data, tracks uplink state and Direct, DERP and Peer Relay changes, and shows the route, interface and stage of site checks. Transient failures before the HTTP request allow one extra attempt.
- **[Headscale management](docs/rooms.md)** supports eight maintenance slots, key expiry warnings, bulk renaming with checked undo and three encrypted API snapshots. Policy recovery starts with a draft.
- **[USB files](docs/usb-transfer.md)** supports inline images, video, text and plain text from DOCX and ODT. [One-time file requests](docs/public-links.md) require a password, size limit and expiry. Senders cannot browse the folder. Check the `/u/` proxy path on a VPS. New permissions and schedules require explicit setup.

## 4.0.0

**Русский**

- Публикации учитывают TTL DNS. Временный список поддоменов вырос до 1024 имён. Таблица показывает домены и общие IP.
- Сверка роутеров, исключения при групповой настройке, проверка HTTPS с выбранных узлов по отдельному разрешению и рекомендации по этапам соединения.
- Очередь из восьми заданий, возобновление отдельных передач, папки между панелями, ZIP и корзина USB.
- Одноразовые приглашения Headscale, сверка адресов групп, временный доступ и выборочная очистка одобрений после семи дней наблюдения. Закрытие доступа зависит от работающей панели и доступности сервера.
- Настраиваемое меню и быстрые переходы с системного монитора. Обновление сохраняет права и не включает новые задания.

**English**

- TTL-aware DNS refresh, up to 1024 learned subdomains, DNS attribution and warnings for shared addresses.
- Compare routers, preserve selected per-router settings in group trials, compare HTTPS paths with explicit permission and review connection-stage advice.
- Eight USB jobs, resumable individual transfers, router-to-router folder copies, ZIP and trash.
- One-use Headscale invitations, group address drift checks, timed access and opt-in cleanup after seven days of observation. Closing access requires a running panel and a reachable server.
- Customizable navigation and dashboard shortcuts. Upgrading preserves grants and leaves new jobs disabled.

## 3.0.1

**Русский**

- В диагностике график температуры и сводка нагрузки теперь открываются сразу после первых замеров, даже если правила маршрутизации ещё не менялись. Исправлено отображение пустой истории после перезапуска панели или смены сети.
- Когда в сети нет других роутеров, раздел обмена списками показывает причину и оставляет доступным импорт по HTTPS.
- Добавлена проверка совместимости с пустым ответом 3.0.0. Настройки, права доступа и маршруты остаются прежними.

**English**

- Diagnostics now displays temperature and load as soon as samples arrive, even before the first network rule change. Fixed empty history after a restart or a profile switch.
- The list exchange page now disables peer actions when no routers are available and keeps HTTPS imports accessible.
- Added regression coverage for empty histories returned by 3.0.0. This patch preserves settings, permissions and routes.

[Возможности 3.0 и инструкции / New features and guides](https://github.com/Zhanchuraev/TailscaleKeen/blob/v3.0.1/README.ru.md)

## 3.0.0

**Русский**

- **Публикация маршрутов**. Отмечайте несколько списков для обмена между роутерами или импортируйте текст по HTTPS. Обновляйте черновики раз в 1, 6 или 24 часа. Проверьте пересечения перед публикацией. Для приёма доступны динамические группы по подсети LAN.
- **Резервные копии**. Владелец может настроить ежедневную запись на свой VPS по HTTPS WebDAV. Поддерживаются срок хранения от 1 до 90 дней, проверка чтения и пробное восстановление параметров без изменения сети.
- **Диагностика**. Добавлена проверка ответа сайта с роутера, время DNS, TCP и TLS, история температуры, нагрузки и изменений сетевых правил.
- **Файловый менеджер**. Скачивайте файлы по прямой HTTPS-ссылке или с доверенного роутера. Есть пауза и продолжение, если источник это поддерживает.
- **Интерфейс**. Быстрый переход к разделам длинных страниц, удобные поля на телефоне и новые команды в поиске настроек.

Обновление не меняет работающие маршруты. Обмен списками и расписание резервных копий по умолчанию выключены. Проверьте права **USB и Taildrop** перед обновлением. Они разрешают доверенному узлу читать и копировать доступные файлы. Сохраните пароль архива отдельно. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v3.0.0/README.ru.md)

**English**

- Exchange multiple route lists, import HTTPS text feeds, compare overlaps and refresh drafts every 1, 6 or 24 hours. Review before publishing. Dynamic LAN groups follow authorized clients by subnet.
- Schedule encrypted daily WebDAV uploads, verify recovery and retain receipts for cleanup after 1–90 days.
- Check real HTTPS response timing from the router, inspect temperature, resource pressure and recent rule changes.
- Download to USB from HTTPS or a trusted router, with pause and resume where supported.
- Jump between sections on long pages and use improved mobile fields and settings search.

List exchange and scheduled backups are opt-in. Review existing **USB and Taildrop** grants. They allow the authorized router to read and copy available files. Keep the archive password separately. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v3.0.0/README.md)

## 2.11.0

**Русский**

- **Приоритет сетей**. Для совпадающих частных IPv4-подсетей можно выбрать Tailscale или ZeroTier для отдельных клиентов LAN и групп. Предпросмотр показывает путь каждого клиента. Есть проверка конечного адреса, автоматический резерв и возврат через 45 секунд без подтверждения.
- **Мои роутеры → Групповая настройка**. Заполните четыре параметра из настроек роутера или сохранённого в браузере шаблона. Перед применением сравните изменения и подтвердите каждый роутер отдельно.
- **Состояние сети → Трафик устройств**. Добавлены графики, сводки за сутки, неделю и 30 дней, сведения об обрывах и предупреждения. Запись суточных итогов на накопитель включается отдельно.
- **Клиент и панель → Пользователи и безопасность**. Роли владельца, администратора и наблюдателя, двухфакторный вход, список сеансов и журнал действий.
- **Резервные копии**. Сравнение настроек, шифрованные архивы USB и HTTPS WebDAV, проверка после записи и импорт на другой роутер. Пароли, ключи и учётные записи в архив не входят.
- Действующие настройки сети и входа сохраняются. Перед откатом на прежнюю версию учитывайте, что она не умеет запрашивать второй фактор.

**English**

- Network priority for selected LAN clients and groups, path previews, optional endpoint-tested failover and a 45-second rollback timer.
- Load four portable client settings from a router or browser template, review each change and confirm each router separately.
- Per-device traffic charts, daily, weekly and 30-day totals, interruptions and alerts. Daily storage is opt-in.
- Additional panel accounts, owner, administrator and viewer roles, optional TOTP, session controls and activity log.
- Comparison, encrypted USB and HTTPS WebDAV backups, read-back verification and import on another router. No passwords, keys or accounts are transferred.
- Existing network and sign-in preferences are preserved. Older versions do not enforce the second factor after a downgrade.

## 2.6.0

**Русский**

- В системном мониторе можно менять порядок пяти блоков и скрывать ненужные. Потяните блок за шесть точек или нажмите **Настроить**. Доступны стрелки, сочетания Alt + ↑ / ↓ и возврат к исходному виду. Сводка сети и предупреждения всегда видны.
- Звезда рядом с поиском закрепляет раздел в **Избранном**. Избранное и раскладка сохраняются в браузере отдельно для каждого адреса панели и пользователя.
- Обновлены светлое и тёмное оформление, размещение блоков и легенда графика. На телефоне стало проще открыть меню, скопировать IP и нажать кнопки в диалогах.
- Обновляется только панель. Версия клиента, публикации, разрешения и маршруты сохраняются.

**English**

- Reorder or hide five system monitor tiles. Drag a six-dot handle or select **Customize** to use the arrows, choose visible tiles and restore defaults. Focus a handle and press Alt + ↑ / ↓ to reorder by keyboard. Network health and warnings stay visible.
- Use the star next to search to pin a section to **Favourites**. Layout and shortcuts are stored in the browser per panel origin and user.
- Updated light and dark layouts and chart legends. Larger tap targets make mobile navigation, address copying and dialogs easier to use.
- This panel update preserves the client, published routes and access settings.

## 2.0.1

**Русский**

- Исправлена проверка занятости приоритета в разделе «Приоритет сетей». Если роутер использует тот же приоритет для отдельного адреса или подсети, панель защищает это направление и разрешает проверять независимые подсети. Общие и неизвестные правила по-прежнему блокируют изменения. Правила роутера сохраняются.
- Включает все возможности 2.0.0. Обновление не включает автоматизацию и не меняет политику Headscale.

**English**

- Fixed network priority detection on routers with a destination-specific rule at the same priority. Overlapping prefixes remain protected. Unrelated subnets are available for trials. Unknown and global rules still block changes. Existing router rules are preserved.
- Includes all 2.0.0 features. Updating leaves automation off on first install and does not change Headscale policy.

## 2.0.0

**Русский**

- Все четыре направления разработки с 1.59 по 1.62 объединены в одном выпуске. Обновляется панель. Новые правила и задания по умолчанию выключены.
- «Приоритет сетей» показывает пересечения Tailscale и ZeroTier. Для одинаковых частных IPv4-сетей /16–/32 можно проверить путь немаркированного трафика самого роутера с откатом при потере связи или отсутствии подтверждения за 45 секунд. Настройки клиентов LAN сохраняются.
- «Карта сети» показывает соединения с роутером, скорости и направления передачи, доступность, Direct, DERP и Peer Relay. Измерение задержки по запросу. До восьми устройств на экране, без дополнительного фонового опроса.
- Headscale поддерживает выборочное снятие неиспользуемых одобрений одного узла и редактор групп с направленными разрешениями. Изоляция заменяет сетевые правила после проверки и отдельного подтверждения. Сохраните независимый вход на сервер.
- «Автоматизация» управляет расписанием списков публикаций, переключением на резервный список, уведомлениями в панели и ежедневными копиями настроек Tailscale.

**English**

- This release combines the work planned for 1.59–1.62. Only the panel is upgraded. New rules and tasks start disabled.
- Network priority compares overlapping Tailscale and ZeroTier routes. Test an unmarked router-originated path for an identical private IPv4 /16–/32. The panel rolls back a failed trial or an unconfirmed change after 45 seconds. LAN clients keep their existing paths.
- Network map shows availability, per-peer rates, traffic direction and Direct, DERP or Peer Relay paths. On-demand latency checks, eight peers per page and no additional background polling.
- Headscale adds reviewed bulk revocation of unused route approvals on one device and a group editor for directional permissions. Isolation replaces network rules after review and separate confirmation. Keep independent server access.
- Automation adds publication schedules, standby list switching, local notifications and daily Tailscale settings backups.

## 1.58.0

**Русский**

- 1.56. Сессия и CSRF проверяются до чтения команд и повторно перед их выполнением. Выход из панели отменяет активные обращения к API управления. Добавлены проверки смены пароля, сохранения токена, нагрузки и восстановления после неудачной миграции. Диагностика различает туннельный и внешний IPv6, DNS и HTTPS.
- 1.57. Вкладки «Моих роутеров» не перекрываются на узких экранах. Упрощены заголовки и подсказки, выровнены элементы управления. Клавиши со стрелками перемещают фокус без сброса черновика. При уходе из «Портов и сервисов» отменяются лишние запросы чтения.
- 1.58. Исправлена остановка проверки резервного выхода при устаревшем статусе Tailscale. Добавлен отдельный [стенд Headscale](docs/audit-158.ru.md) для проверки Peer Relay, потери основного маршрутизатора и возврата после неудачной смены выхода.

Все три этапа входят в одно обновление панели. Клиент Tailscale, настройки маршрутов и права доступа сохраняются. Резервирование и ретрансляция не включаются при установке.

**English**

- 1.56. Check the session and CSRF before reading a command and again before dispatch. Cancel pending controller requests on logout. Added password, token, HTTP load and upgrade rollback tests. IPv6 checks now distinguish the tunnel, public connectivity, DNS and HTTPS.
- 1.57. Fixed overlapping fleet tabs on narrow screens. Simplified headings, adjusted mobile controls and improved keyboard navigation. Cancel obsolete reads when leaving Ports and services.
- 1.58. Handle an outdated offline summary for a verified Exit Node. Added an [isolated Headscale lab](docs/audit-158.md) covering Peer Relay, subnet failover and automatic exit selection with rollback.

This panel update preserves the Tailscale client, routes and permissions. It does not enable any new networking modes.

## 1.55.0

**Русский**

- **Резерв подсетей.** Укажите основной и резервный роутеры для одной сети. Панель показывает выбранный сервером узел, пересечения маршрутов и переключения в журнале. По желанию можно проверять устройство за активным роутером.
- **Peer Relay.** Выберите устройства и проверьте фактические разрешения, прежде чем запускать ретранслятор. Во вкладке доступны порт, сеансы, объём трафика и количество пакетов. Права на сервере и межсетевой экран не изменяются.
- **Диагностика пути.** Проверьте задержку, потери, разброс времени ответа и размер IPv4-пакета, проходящего без фрагментации внутри туннеля. Для проверки фильтрации есть контрольные DNS-запросы и добровольный тест собственного правила AdGuard Home.
- **Умный выбор выхода.** Роутер может сравнивать качество связи с выбранными Exit Node, учитывать порядок приоритетов и пропускать нестабильные узлы. После пробной смены проверяется интернет. При неудаче панель попытается вернуться к прежнему выходу.

Все четыре этапа объединены в одном обновлении. Новые режимы включаются отдельно. [Инструкция](README.ru.md)

**English**

- **Subnet failover.** Define the expected pair of routers for a site, view the router elected by the controller, identify route conflicts and track changes in Events. Optionally probe a host behind the active router.
- **Peer Relay.** Select devices and verify effective grants before enabling the relay. View port, sessions, bytes and packet counts. The panel leaves server permissions and firewall rules intact.
- **Path diagnostics.** Check latency, loss, variation and the IPv4 packet size confirmed without fragmentation inside the tunnel. Verify local DNS filtering with control queries and an optional custom AdGuard Home marker.
- **Smart exit selection.** Compare approved exit nodes by link quality and priority, skip unstable candidates, verify internet access after a trial switch and attempt rollback if verification fails.

All four stages ship together. New modes are opt-in. [Guide](README.md)

## 1.51.0

**Русский**

- Панель отправляет заранее сжатые файлы интерфейса браузерам с поддержкой gzip. Сжатие выполняется при сборке. Содержимое API и пользовательских файлов не меняется.
- В редакторах, файлах и журналах общая сводка обновляется реже при стабильном соединении. В системном мониторе интервал сохранился. Для последних операций панель запрашивает только краткие строки, подробности доступны по нажатию.
- Переключение одного правила публикации сохраняет обе таблицы и фокус. Длинные списки адресов открываются по запросу. Поиск по карте маршрутов повторно использует индекс до обновления данных.
- «Мои роутеры» использует один общий запрос при переключении вкладок во время опроса. Журнал с выбранным роутером при обновлении читает только его события. Неизменившаяся очередь обновлений сохраняет фокус.
- Память истории растёт по мере поступления замеров. Ускорен поиск по временному диапазону и графикам. Повторная запись идентичного блока архива на USB пропускается после проверки файла.
- Клиент Tailscale, права, маршруты, форматы существующих настроек и архивов сохранены.

**English**

- Release builds include precompressed static assets for gzip clients. API replies and shared files are not compressed by this change.
- Stable editors, logs and files poll the dashboard less frequently. System monitor keeps its interval. Recent operations use short summaries with details on demand.
- Toggling a publishing rule preserves both tables and keyboard focus. Large address lists render on expansion. Route search reuses an index until data changes.
- My routers shares in-flight summary reads across tabs, limits journal refreshes to the selected router, and keeps focus when the update queue has not changed.
- History storage grows on demand. Time range and chart lookups use ordered samples. The optional USB archive skips verified identical checkpoints.
- Existing permissions, routes, client version, configuration and archive formats are preserved.

## 1.50.0

**Русский**

- В системном мониторе график скорости поднят выше. Можно выбрать интервал и посмотреть приём и передачу. В истории один выбор времени показывает значения на всех графиках ресурсов.
- В «Моих роутерах» и «Производительности» появилось меню «Действия». Переход к клиентам, маршрутам, управлению и скорости учитывает права и версию панели. Запуск теста требует подтверждения.
- В «Публикации маршрутов» осталось две вкладки — «Публикация» и «Приём». Для списка без правила можно выбрать политику прямо из строки. Приём показывает количество выбранных источников.
- Группы меню можно сворачивать. Поиск открывает дополнительные вкладки и исправляет ошибки раскладки. Добавлены подсказки по выбору разделов, доработаны фокус клавиатуры, диалоги и мобильная вёрстка в обеих темах.
- Обновление не меняет маршруты, права доступа, настройки роутера или клиент Tailscale.

**English**

- Select a traffic interval in System monitor and compare resource samples across charts at the same time in History.
- Open Actions in My routers or Performance for direct access to supported views. Starting a speed test still requires confirmation.
- Publish and Receive have separate tabs. Choose a policy from an unassigned list and check the number of sources selected for each group.
- Collapse sidebar groups, search more destinations and recover from a wrong English or Russian keyboard layout. Added contextual guides and refined keyboard focus, dialogs and small-screen layouts in both themes.
- No changes to routes, permissions, router settings or the Tailscale client.

## 1.49.1

**Русский**

- Исправлена ошибка 502 в разделе «Мои роутеры → Управление» после первого замера ресурсов на удалённом роутере. Обновите принимающую панель до 1.49.1. Формат ответа управления снова совместим с предыдущими версиями. Графики ресурсов и права доступа сохранены.

**English**

- Fixed a 502 when opening remote administration after the first resource sample. Update the remote panel to 1.49.1. Control replies retain their original format while performance graphs and access permissions remain available.

## 1.49.0

**Русский**

- **Мои роутеры → Производительность** сравнивает доступность Tailscale, время ответа, пропущенные пробы, температуру, загрузку процессора и памяти за последний час. Разрывы графика означают отсутствие данных.
- **Мои роутеры → имя удалённого роутера → Скорость** запускает по подтверждению передачу 4 МиБ в каждую сторону. Нужны обе панели 1.49.0 или новее и право администратора на принимающей стороне. Тест использует существующий порт панели, без сторонних серверов проверки скорости.
- **Состояние сети → История** показывает ресурсы роутера и клиента Tailscale. Для фоновых проб можно выбрать до четырёх устройств и сравнить задержку, потери и джиттер. При переходе на DERP доступна ручная проверка UDP и NAT.
- По желанию можно сохранять замеры на накопитель Entware. По умолчанию история остаётся в памяти. Смена профиля разделяет архивы, отключение удаляет сохранённые замеры текущей сети.
- В проверке маршрута разделены путь самого роутера и политика клиента. Добавлены подсказки для XKeen, HydraRoute, NeoFit и ZeroTier. Настройки сети и права доступа при обновлении сохраняются.

**English**

- **My routers → Performance** compares Tailscale availability, latency, missed probes, temperature, CPU and memory over the past hour. Gaps indicate missing data.
- **My routers → remote router name → Speed** sends 4 MiB each way after confirmation. Requires both panels on 1.49.0 or later and router administrator permission on the receiving side. Uses the existing panel port without third-party speed test servers.
- **Network health → History** shows router and Tailscale client resources. Choose up to four peers for background latency, loss and jitter samples. Check UDP and NAT manually on a DERP connection.
- Optional Entware storage preserves samples across restarts. Memory only by default. Archives are scoped to a network and device. Disabling storage deletes that archive.
- Route diagnostics distinguish the router’s own path from the client policy and add guidance for XKeen, HydraRoute, NeoFit and ZeroTier. Existing network settings and access grants are preserved.

## 1.48.0

**Русский**

- В разделе «Состояние сети → Восстановление» можно отдельно разрешить перезапуск зависшего клиента Tailscale и возврат пропавших маршрутов активных публикаций. Панель проверяет каждый сбой три раза и записывает результат в журнал. Оба действия вместе ограничены двумя попытками за час с перерывом не менее 15 минут.
- Добавлены предупреждения о сбое DNS сервера управления и перегреве роутера. Порог задаётся в градусах. В «Моих роутерах» видно состояние проверок на панелях версии 1.48.0 и новее.
- В разделе «Выход в интернет» можно назначить до четырёх резервных Exit Node по приоритету. При включённом автовозврате панель проверит интернет через основной узел и при неудаче попробует вернуть прежний резерв.
- Все новые проверки и автоматические действия по умолчанию выключены. Существующие пары Exit Node сохраняют ручной возврат. Перед намеренной остановкой службы по SSH отключите её автоматический перезапуск.

**English**

- Network health → Recovery adds independent switches for recovering an unresponsive Tailscale client and restoring missing routes from active publications. Each action requires three consecutive failures. The two actions share a persistent limit of two attempts per hour, at least 15 minutes apart.
- Monitor control server DNS and router temperature with a configurable threshold. My routers shows recovery status for panels running 1.48.0 or later.
- Rank up to four backup exit nodes. Optional automatic return tests the primary connection and attempts to restore the previous backup if verification fails.
- New checks and actions default to off. Existing exit node pairs retain manual return. Turn off client recovery before intentionally stopping the service over SSH.

## 1.47.0

**Русский**

- В «Моих роутерах» появился общий журнал с фильтрами по роутеру и типу события. Если панель недоступна, остальные роутеры по-прежнему показывают свои события.
- В групповой настройке можно выбрать DNS, приём маршрутов, SNAT и фильтрацию соединений. Изменения применяются по очереди с отдельным подтверждением на каждом роутере. При потере связи очередь останавливается.
- В карточке роутера можно работать с USB, отправлять файлы через Taildrop, создавать и отзывать публичные ссылки, управлять отдельными портами Serve и Services. Для работы с удалённым роутером обновите обе панели. Все три новых права по умолчанию выключены, в том числе у администраторов.

**English**

- My routers now combines recent alerts, network events and management actions. Filter by router or event type. Unavailable routers do not block other reports.
- Review DNS, route acceptance, SNAT and stateful filtering changes across selected routers. Confirm one router at a time. The queue stops if contact is lost.
- Router details now support USB operations, direct Taildrop transfers, public link creation and revocation, and individual Serve and Services ports. Upgrade both panels. All three new remote permissions default to off, including for existing administrators.

## 1.46.1

**Русский**

- Исправлена настройка первой публичной ссылки через KeenDNS и CrazeDNS на прошивке 5.2.2. Панель сначала создаёт закрытое веб-приложение и проверяет адрес, домен и перенаправление на HTTPS до открытия доступа. При несохранённых изменениях роутера автоматическое сохранение по-прежнему заблокировано.
- Через облако проверены полное скачивание, загрузка по частям и отказ по неверной ссылке. В выпуск включены файловый менеджер USB, ссылки на папки, QR-коды, лимиты и проверки из 1.46.0.

**English**

- Fixed initial KeenDNS and CrazeDNS setup on firmware 5.2.2. The panel creates a private web app first and verifies its target, domain and HTTPS redirect before granting public access. Pending router edits still prevent automatic setup.
- Verified full and partial cloud downloads and rejection of an invalid link. Includes the USB manager, folder links, QR codes, quotas and scheduled checks from 1.46.0.

## 1.46.0

**Русский**

- **Файлы → Файловый менеджер**. Просматривайте накопители USB, загружайте и скачивайте файлы, создавайте папки, переименовывайте и переносите объекты в пределах одного диска. Отправляйте файлы через Taildrop или открывайте черновик публичной ссылки.
- **Публичные ссылки**. Публикуйте файлы и отдельные папки с вложенными каталогами. В ссылку на папку попадут и новые файлы. Подтверждение обязательно. QR-код создаётся локально.
- Задайте предел скачиваний и следите за переданным объёмом. При лимите учитывается начало скачивания, докачка отключена. Без лимита счётчик учитывает завершённые полные ответы.
- Для каждой ссылки можно включить ежечасную проверку через отдельный VPS. По умолчанию она выключена. Обновление не включает публикации. [Настройка и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.46.0/docs/public-links.ru.md).

**English**

- **Files → File manager**. Browse USB drives, upload and download, create folders, rename and move items on the same drive, send files via Taildrop or prepare a public link.
- Public links now support folders, including future files and subfolders, with explicit confirmation. Generate a QR code locally.
- Track traffic and set a download limit. Limited links count downloads when they start and disable resume. Unlimited links count complete full responses.
- Optionally check a link hourly through a separate VPS. No links or scheduled checks are enabled by upgrading. [Setup and limits](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.46.0/docs/public-links.md).

## 1.44.0

**Русский**

- **Файлы → Публичные ссылки → Проверить из интернета**. Отдельный VPS в Tailscale проверяет публичный DNS, HTTPS, сертификат и частичное скачивание через KeenDNS, CrazeDNS или независимый прокси.
- Проверка использует одноразовый тестовый ответ. Постоянная ссылка, пароль и содержимое файла остаются на роутере. Счётчик скачиваний не меняется.
- Служба на VPS включается отдельно. Обновление не публикует файлы и не открывает порты. [Настройка](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.44.0/docs/public-links.ru.md).

**English**

- **Files → Public links → Check from the internet**. An independent VPS on the tailnet verifies public DNS, HTTPS, the certificate and a byte range through KeenDNS, CrazeDNS or a separate proxy.
- The probe uses a one-time synthetic response. Download tokens, passwords and file data stay on the router. Checks do not increment download counts.
- The optional VPS service requires separate setup. Upgrading alone does not publish files or open ports. [Setup](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.44.0/docs/public-links.md).

## 1.43.2

**Русский**

- **Файлы → Публичные ссылки** показывает текущий режим IPv4 и внешний порт HTTPS. Для облачного KeenDNS и CrazeDNS белый IP не требуется. Панель предупреждает, если облако не поддерживает выбранный порт.
- Исправлены создание и распознавание веб-приложения `files` с перенаправлением на HTTPS и свободным доступом. Обновление само по себе ничего не публикует.
- **Проверить ссылку** различает локальный ответ службы и проверку через публичный адрес. Для подтверждения доступа извне откройте ссылку из другой сети. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.2/docs/public-links.ru.md).

**English**

- **Files → Public links** shows the current IPv4 access mode and external HTTPS port, with a warning for ports unsupported by the KeenDNS or CrazeDNS cloud relay. Cloud access works without a public IP.
- Fixed setup and detection of the dedicated `files` web application with HTTPS redirection and public access. Updating alone publishes nothing.
- **Check link** distinguishes a local HTTPS response from a check using a public IP. Verify actual reachability from a separate network. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.2/docs/public-links.md).

## 1.43.1

**Русский**

- **Файлы → Публичные ссылки**. Панель предлагает поддомен `files` с учётом внешнего порта HTTPS и предупреждает, если выбран основной адрес роутера. Кнопка **Изменить домен** исправляет адрес всех ссылок на этом домене. Сохраняются файл, код ссылки, пароль, срок и статистика. Получателям нужно отправить новый адрес.
- **Настроить на роутере** создаёт отдельное веб-приложение KeenDNS или CrazeDNS после подтверждения. При обновлении правила не создаются. Занятые имена и несохранённые настройки защищены от перезаписи.
- **Проверить ссылку** проверяет путь по HTTPS с самого роутера одноразовым запросом без пароля и кода файла. Проверка не расходует скачивания. Для проверки из интернета откройте ссылку через мобильную сеть без Wi-Fi и VPN. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.1/docs/public-links.ru.md).

**English**

- **Files → Public links** suggests a dedicated `files` subdomain with the router's HTTPS port. **Change domain** updates all links at that address while preserving file tokens, passwords, expiry and counters. Send recipients the updated URLs.
- **Set up on router** adds a dedicated KeenDNS or CrazeDNS application only after confirmation, with checks for conflicts and pending edits. An upgrade never creates public access rules.
- **Check link** uses an independent one-time HTTPS challenge from the router. No file token or password is sent, and no download is counted. Test on a separate network to confirm Internet reachability. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.1/docs/public-links.md).

## 1.43.0

**Русский**

- **Файлы → Публичные ссылки**. Выбор между KeenDNS/CrazeDNS и VPS в вашей сети. Один файл на ссылку, пароль и срок по желанию, счётчик полных скачиваний, замена без смены адреса и отзыв. При обновлении публикации выключены. [Подключение отдельного HTTPS-домена](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.0/docs/public-links.ru.md).
- **Мои роутеры**. Температура рядом с нагрузкой и памятью, в карточке, сравнении и обновлениях. Добавлены показания в сведениях о своём роутере. Старые панели продолжают работать без передачи температуры.

**English**

- **Files → Public links** supports individual USB files via KeenDNS/CrazeDNS or a VPS in your network. Optional password and expiry, complete download count, in-place replacement and revocation. No files are published on upgrade. [Configure a separate HTTPS domain](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.43.0/docs/public-links.md).
- **My routers** now shows sensor readings in the list, cards, comparisons and updates. Local router details include the temperature. Older peers keep working without sending readings.

## 1.42.0

**Русский**

- **Системный монитор** показывает температуру SoC или CPU, если прошивка предоставляет подходящий датчик.
- **Диагностика → Проверка маршрута** показывает интерфейс, шлюз, политику и возможный узел Tailscale для роутера или выбранного клиента LAN. Учитываются протокол, порт и расписание доступа. Для домена можно сравнить несколько ответов DNS.
- **Центр устранения проблем** проверяет пересечения с ZeroTier, приоритеты, метки, порядок цепочек и перенаправления. Показывает признаки работы XKeen, Xray, HydraRoute Neo, NeoFit и AdGuard Home. Внешние правила не меняются.
- **Управление сетью → Проверка сети** для Headscale показывает недоступные маршрутизаторы и выходы, сроки ключей, общие подсети и одобрения без объявления. В редакторе правил указаны номера широких разрешений ACL и grants. Изменения требуют подтверждения.

**English**

- **System monitor** displays SoC or CPU temperature when the firmware exposes a supported sensor.
- **Diagnostics → Check a route** looks up a domain or IP from the router or a LAN client. Compare DNS answers, kernel routes, router policies and LAN access by protocol, port and schedule.
- **Troubleshooting** checks subnet overlaps, rule priorities, marks, chain order and redirects. It reports signs of other network services without changing their rules.
- **Headscale network checks** identify offline subnet routers and exit nodes, expiring keys, shared prefixes and approvals without an advertisement. The policy editor highlights broad ACL and grant entries.

## 1.41.0

**Русский**

- **Управление сетью → Правила доступа**. В Headscale можно редактировать группы, имена устройств, владельцев тегов, ACL и grants, выбирать протоколы и порты, задавать автоодобрение подсетей и Exit Node.
- Редактор HuJSON, проверка правил и тестов на сервере, сравнение версий перед применением. Панель покажет предупреждение об общем разрешении доступа.
- В режиме базы данных можно сохранить изменения и вернуть предыдущую версию из зашифрованной копии на роутере. В файловом режиме доступны проверка и скачивание черновика. Обновление панели сохраняет действующие правила и настройки.

**English**

- **Network administration → Access rules** for Headscale. Manage groups, host names, tag owners, ACLs and grants, protocols and ports, subnet and exit node auto-approval.
- Edit HuJSON, validate on the server and review changes before applying. The editor warns about broad access.
- Database mode supports saving and restoring a previous encrypted copy from the router. File mode supports validation and draft downloads. Updating the panel preserves existing policies and settings.

## 1.40.0

**Русский**

- **Мои роутеры → Управление**. Меняйте настройки сети, Exit Node, частные подсети, сохранённые списки публикаций и доступ добавленных LAN-клиентов. Новую роль **Администратор роутера** выдают на каждом получателе отдельно. Прежние разрешения сохраняются.
- Проверяйте изменения перед применением. Если за 120 секунд не подтвердить новые параметры сети, удалённая панель начнёт откат. Данные для восстановления сохраняются и при перезапуске.
- Диагностика, события, создание резервных копий и раздельный перезапуск панели и клиента. Копирование и восстановление поддерживают приём DNS и маршрутов, SNAT и фильтрацию соединений. Пароли и ключи остаются на своих устройствах.

**English**

- **My routers → Manage** supports network preferences, exit nodes, private subnets, existing publication lists and enrolled LAN clients. Grant **Router administrator** on each target separately. Existing grants stay unchanged.
- Review network changes before applying them. The target starts rollback unless you confirm within 120 seconds. Recovery survives panel restarts.
- View diagnostics and recent events, create backups and restart either service. Copy or restore DNS and route acceptance, SNAT and stateful filtering. Passwords and keys stay on their devices.

## 1.39.0

**Русский**

- **Состояние сети → История**. Фоновая статистика за час, сутки и неделю. Скорость, доступность устройств и объём трафика по путям Direct, DERP и Peer Relay. Выберите устройство, чтобы измерять задержку и долю запросов TSMP без ответа.
- **События**. Предупреждения в панели, журнал сбоев и восстановлений, контроль основных маршрутов, DNS, MTU, DERP и срока действия ключей. История хранится в памяти до перезапуска панели или смены сети.
- Экспорт сводных метрик Prometheus и [готовая панель Grafana](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.39.0/docs/grafana/tailscalekeen.json). Фоновые запросы TSMP и токен экспорта включаются вручную. Дополнительные порты не открываются.
- Два этапа мониторинга объединены в одном обновлении. Можно обновиться с 1.37.0 сразу. Клиент Tailscale, маршруты и правила доступа сохраняются.

**English**

- **Network health → History** tracks traffic, available peers and path bytes over one hour, one day or one week. Optional TSMP probes chart latency and unanswered requests.
- **Events** shows alerts and recoveries for connectivity, primary routes, DNS, MTU, DERP and key expiry. History stays in RAM until a restart or network switch.
- Prometheus metrics and an importable Grafana dashboard. Background TSMP and read-only token access are opt-in. No new listeners.
- Both monitoring stages ship in a single update from 1.37.0. The Tailscale client, routes and access policies are preserved.

## 1.37.0

**Русский**

- В **Публикации маршрутов → Приём маршрутов** появились постоянные группы. Выберите все устройства, отмеченные устройства или все, кроме отмеченных. Новые клиенты учитываются после добавления в **Доступ устройств**.
- Для каждой группы можно указать несколько источников, выбрать списки, настроить DNS на порту 42588 или отключить приём внешних маршрутов. Срабатывает первая подходящая группа. Порядок меняется стрелками.
- В карточке устройства видна его группа. Индивидуальные настройки возвращаются при выходе из всех групп. Запрет доступа, ограничения по портам, расписания и ручные разрешения сохраняются.
- Обновление не создаёт групп. Ранее сделанные массовые назначения остаются индивидуальными.

**English**

- **Route publishing → Receive routes** now supports persistent groups for all listed devices, selected devices or all except selected devices. New clients become eligible when added to **Device access**.
- Choose multiple sources, named lists and optional DNS on port 42588 for each group, or disable public route reception. The first matching group wins. Use the arrows to change priority.
- Device access shows the matching group. Individual settings resume when no group matches. Denied devices, port limits, schedules and fixed permissions remain in effect.
- Upgrading creates no groups. Earlier bulk assignments remain individual settings.

## 1.36.2

**Русский**

- Обновлённые панели обмениваются каталогами до 2 048 активных списков страницами по 256, в пределах 1 МиБ на каталог. При поиске и смене страниц выбор сохраняется. Старые клиенты принимают до 256 списков. Для большего каталога обновите обе стороны.
- В приёме маршрутов видны ограничения по длине префикса, число пропущенных крупных сетей и расход общего лимита источников. Группы сохраняют текущий состав устройств.
- Архив настроек загружается по 25 копий. Ошибка чтения одной записи не мешает восстановить остальные.
- В Taildrive появилась сверка неподтверждённой публикации. Снять локальную отметку можно после проверки папки, накопителя, сети и состояния клиента. Файлы остаются на месте.
- При временной ошибке проверки профиля Taildrop сохраняет очередь. Проверьте получателя и продолжите вручную. При смене сети очередь по-прежнему очищается.
- После сбоя установки расписание ставится на паузу с сохранением параметров. Перед возобновлением проверьте журнал.
- В очереди обновлений видно оставшееся время ожидания между установками на одном роутере. Для этого нужны обновлённые панели с обеих сторон. После потери ответа повторный запуск исключён.
- Запланированные и входящие установки проверяют, нет ли отложенной перезагрузки. Во время активной очереди панель блокирует перезагрузку.

**English**

- Updated panels exchange up to 2,048 active lists per catalog in pages of 256 within a 1 MiB budget. Search and paging retain selections. Update both sides for more than 256 lists.
- The receiver shows prefix limits, skipped broad networks and source usage across LAN devices. Groups capture the current selection.
- Settings backups load 25 at a time. An unreadable record no longer blocks access to healthy backups.
- Review uncertain Taildrive publications against the profile, USB volume, folder and live shares before releasing a local reservation. Files are untouched.
- Taildrop preserves the queue on temporary profile lookup errors. Verify the recipient before resuming. Switching networks still clears the queue.
- Failed installations pause scheduled updates while keeping the plan. Review the history before resuming.
- Updated peers report how long to wait between installations. A lost response never triggers another installation.
- Scheduled and incoming installations check for pending reboots. The panel blocks reboot during active update runs.

## 1.36.1

**Русский**

- При обновлении клиента панель ждёт завершения tailscaled. Если остановка дала ошибку, панель проверяет состояние службы и запускает прежний клиент только после подтверждения остановки. При неопределённом результате файлы остаются на месте.
- После обновления панель повторно проверяет доступные до установки таблицы netfilter. Если восстановление не подтверждено, срабатывает механизм отката, очередь останавливается.
- Для DNS клиентов LAN учитываются и домены за пределами первых 1 024 имён. Более точное имя сохраняет приоритет. Если выбранный источник недоступен, панель приостанавливает дополнительный DNS этого клиента до получения всех выбранных списков.
- Отклонение устаревшего плана смены профиля сохраняет пару выходных узлов. После ошибки переключения панель восстанавливает резервирование, если подтверждены прежние профиль, сеть и выход.

**English**

- Client updates wait for tailscaled to exit. If stopping fails, the updater restarts a previously running client only after verifying it has stopped. An uncertain result leaves client files untouched.
- Updates recheck the netfilter tables verified before installation. If verification still fails, the updater attempts rollback and stops the queue.
- LAN split DNS now considers names beyond the first 1,024 entries. More specific suffixes keep priority. An unavailable selection pauses the affected client's split DNS until all selected lists are available.
- Rejected stale profile plans preserve exit node failover. After a failed switch, the panel restores the pair only if it verifies the original profile, network and exit.

## 1.36.0

**Русский**

- В **Управление → Мои роутеры → Обновления** можно выбрать до 32 роутеров и по очереди обновить панель TailscaleKeen или официальный стабильный клиент Tailscale. Свой роутер обновляется последним. Клиент с AWG сохраняется.
- Для первого перехода с 1.35.0 обновите каждую панель отдельно в **Клиент и панель**. Права на удалённое обновление выдаются отдельно на каждом роутере. Прежние права просмотра и пробуждения не расширяются.
- Перед установкой роутер сохраняет копию настроек. После установки проверяет прежнюю сеть Tailscale и обратную связь с управляющим роутером. При потере связи во время проверки запускается откат. Ошибка останавливает очередь.
- Расписание по дням недели и времени UTC включается явно и работает при закрытом браузере. В журнале доступны результаты последних 20 запусков.

**English**

- In **Management → My routers → Updates**, select up to 32 routers to update the TailscaleKeen panel or the official stable Tailscale client one at a time. The controlling router goes last. Existing AWG clients are preserved.
- When upgrading from 1.35.0, update each panel separately under **Client and panel** first. Each router grants update rights explicitly. Existing view and wake permissions stay unchanged.
- Before installation, the router saves a settings backup. After installation, it verifies its original Tailscale network and the return connection to the controlling router. Losing connectivity during this check triggers rollback. An error stops the queue.
- Opt in to scheduled updates by weekday and UTC time. The schedule runs with your browser closed. Update history shows the last 20 runs.

## 1.35.0

**Русский**

- В разделе «Управление → Мои роутеры» можно переключаться между панелями одной сети Tailscale или Headscale. В обзоре видны версии панели и клиента, нагрузка, память и число объявленных маршрутов.
- В карточке роутера можно найти клиента по имени, IP или MAC, проверить пересечения подсетей и сравнить настройки с текущим роутером. Сравнение ничего не меняет.
- На каждом роутере отдельно разрешите «Просмотр» или «Просмотр и пробуждение». Вторая роль позволяет после подтверждения отправить Wake-on-LAN через удалённый роутер.
- По умолчанию другим узлам доступ закрыт. Панели общаются через Tailscale без передачи паролей, сеансов входа и токенов администратора. Обновление сохраняет клиент, маршруты и правила сети.

**English**

- Switch between panels on the same Tailscale or Headscale network in **Management → My routers**. The overview shows panel and client versions, load, memory usage and advertised route counts.
- Find LAN clients by name, IP or MAC, check overlapping subnets and compare settings with the current router. Comparisons are read-only.
- Each router grants **View** or **View and wake** separately. The latter lets you confirm a Wake-on-LAN request and have the remote router send the packet.
- Other nodes have no access by default. Panels communicate over Tailscale without sharing passwords, login sessions or administrator tokens. Upgrading preserves the client, routes and network rules.

## 1.34.0

**Русский**

- В разделе «Файлы → Taildrop» можно выбрать несколько файлов и отправить их очередью. Одновременно передаются до двух файлов. Во время загрузки из браузера видны скорость и прогресс. Передачу можно отменить или повторить с начала.
- Входящий файл можно сохранить на USB. Панель проверяет место и права, оставляет оригинал во входящих и не заменяет существующие файлы. Лимит одной отправки или копии составляет 2 ГиБ.
- На вкладке «Сетевой диск» добавлены папки WebDAV. Для каждого устройства Tailscale выберите чтение или чтение с добавлением новых файлов. Для просмотра и скачивания можно открыть адрес в браузере.
- Штатный Taildrive управляется отдельно, когда это разрешает сервер. Панель показывает причину недоступности и сохраняет за администратором сети управление правами.
- После установки общий доступ выключен для всех новых папок. Обновление сохраняет действующие правила и не меняет клиент Tailscale, маршруты и настройки Headscale.

**English**

- Files → Taildrop now queues multiple files with up to two concurrent transfers. Browser uploads show progress and speed. Cancel individual transfers or retry from the beginning.
- Copy received files to USB with free space and permission checks. The inbox copy remains intact and existing files are never replaced. Sends and copies are limited to 2 GiB per file.
- Files → Network drive offers WebDAV folders. Choose read or read and add for individual Tailscale devices. Browse and download files in a browser.
- Manage native Taildrive separately when the server allows it. The panel explains availability and leaves grants under the network administrator’s control.
- New shares are off by default. Existing rules, Tailscale, routes and Headscale policy are unchanged on upgrade.

## 1.33.0

**Русский**

- В разделе «Порты и сервисы» появилась вкладка «Файлы и сайты». Выберите файл, папку или статический сайт на USB и отметьте устройства Tailscale, которым разрешено чтение.
- На вкладке «Прокси» можно создать SOCKS5 или HTTP-прокси для выбранных устройств. Поддерживаются внешние адреса на портах TCP 80 и 443. Прокси не требует включения Exit Node.
- Файлы и прокси доступны по IPv4 роутера внутри Tailscale. Панель проверяет личность устройства через локальный клиент и закрывает действующие соединения при отзыве доступа.
- Во вкладке Funnel можно опубликовать локальное HTTP-приложение для всего интернета с отдельным подтверждением. Нужны разрешение Tailscale и HTTPS. На Headscale панель объяснит причину недоступности.
- Обновление не включает новые правила и не меняет настройки клиента, WAN, nginx и маршруты.

**English**

- **Files and sites** shares a USB file, folder or static site read-only with selected Tailscale devices.
- **Proxies** offers SOCKS5 and HTTP proxies for selected devices, restricted to public TCP destinations on ports 80 and 443. No exit node is required.
- Shares and proxies listen on the router's Tailscale IPv4. The panel verifies incoming devices with the local client and closes active connections when access is revoked.
- **Funnel** can make a local HTTP app public with explicit consent and verified Tailscale permissions and HTTPS. Headscale users see an explanation of the limitation.
- Upgrading leaves new rules off and preserves the client, WAN, nginx and routing settings.

## 1.32.0

**Русский**

- В «Портах и сервисах» можно добавить до восьми последовательных портов за раз. Панель проверяет пересечения до применения и сверяет изменения после каждого шага. Для TCP и TLS → TCP доступны PROXY v1 и v2, если клиент их поддерживает.
- «Домены и nginx» направляют HTTP по имени сайта к локальному приложению. Можно использовать встроенный прокси или отдельный процесс nginx из Entware. DNS и публикация через Serve настраиваются отдельно. Штатный веб-конфигуратор не меняется.
- «Каталог сети» показывает доступные для просмотра записи с выбранного роутера TailscaleKeen. Владелец указывает читателей по устройствам. Правила LAN видны только своим получателям.
- «Копии правил» хранят до пяти предыдущих непустых конфигураций каждого раздела. Поддерживаются выгрузка и проверка JSON. Включение доступа требует подтверждения.
- После обновления каталог и прокси по умолчанию выключены. Действующие публикации и клиент Tailscale сохраняются.

**English**

- Add up to eight consecutive ports per operation. The panel checks conflicts before applying and verifies each step. TCP and TLS → TCP support PROXY v1 and v2 on compatible clients.
- Route HTTP by host name to local applications using the built-in proxy or an isolated Entware nginx process. Configure DNS and Serve separately. Firmware nginx stays unchanged.
- Browse a selected router's opt-in service catalog. LAN entries also require explicit access to the individual rule.
- Keep the five latest non-empty service backups per section, export JSON and review imports. Enabling access requires confirmation.
- Catalog sharing and the proxy default to off. Existing publications and the Tailscale client are preserved.

## 1.31.0

**Русский**

- В «Портах и сервисах» появилась вкладка «Устройства LAN». Выберите NAS, камеру или другое устройство Keenetic, задайте порты и отметьте узлы Tailscale, которым разрешён доступ. Вкладка «Роутер» также получила шаблоны приложений.
- Сохраните правило выключенным, проверьте доступность TCP с роутера и свой DNS, затем включите его. Для HTTPS сертификат предоставляет само устройство. Записи DNS настраиваются отдельно.
- Проверяются принадлежность узла, IP, MAC, сегмент LAN и конфликты портов. При отключении правила закрываются и его действующие соединения. Обновление не включает публикации и не меняет правила Serve, Funnel или WAN.

**English**

- Ports and services now includes LAN devices. Choose a NAS, camera or other Keenetic client, set the ports and select specific Tailscale peers. The Router tab also gains app presets.
- Save a rule disabled, check TCP connectivity from the router and verify custom DNS, then enable it. HTTPS uses the device certificate. Configure DNS records separately.
- The relay checks peer identity, IP, MAC, LAN segment and port conflicts. Disabling a rule closes its active streams. Upgrades leave all new listeners off and preserve Serve, Funnel and WAN rules.

## 1.30.0

**Русский**

- В «Доступе устройств» и «Приёме маршрутов» снят общий предел в 64 сети. Это касается ручного выбора, автоматических подписок и приёма отдельных списков. У собственной интеграции панели снята граница в 256 префиксов на семейство адресов.
- В длинных списках появились поиск по имени и адресу, страницы по 50 строк и выбор всех совпадений. Выбор на остальных страницах сохраняется.
- Панель проверяет размер итоговых правил с учётом получателей, портов и расписаний. При переполнении автоматической подписки появится предупреждение. Новые разрешения подождут, а отозванные будут сняты. Подробности в разделе «Доступ устройств» руководства.
- Перед обновлением проверьте подписки на все сети. Устройства с такими разрешениями могут получить доступ к сетям, которые раньше не попадали в первые 64.

**English**

- Removed the shared 64-network cutoff for manual LAN access, subscriptions and named lists, and the separate 256-prefix cutoff for managed router integration.
- Long lists now offer search by name or address, 50-row pages and selection across all matches. Selections outside the search are preserved.
- Capacity checks account for clients, ports and schedules. On oversized automatic updates, the panel warns, defers new grants and removes withdrawals. See the device access guide for details.
- Review all-subnet subscriptions before upgrading. Subscribed clients may gain access to networks beyond the previous cutoff.

## 1.29.0

**Русский**

- В «Публикации маршрутов» сняты квоты на 2048 записей, 1024 активных адреса и домена и 256 итоговых префиксов. Внизу виден размер каталога. Если набор после проверки DNS не помещается в одну команду, действующие объявления сохраняются.
- В таблице действующих IPv4-маршрутов появились поиск и страницы по 50 строк. В окне подтверждения длинные списки можно развернуть.
- Ускорена проверка пересечений, правил выхода и обмена списками. Карта маршрутов обрабатывает до 12 288 записей. Проверка одобрений в разделе управления поддерживает большие наборы.
- Обновление не включает списки, не выдаёт разрешения в Headscale и не меняет правила доступа для устройств LAN. На приёмниках действуют отдельные ограничения.

**English**

- Removed the 2,048 saved entry, 1,024 active input and 256 advertised prefix quotas in Route publication. The panel displays catalog size and preserves existing advertisements if DNS expansion exceeds the single-command budget.
- Search active IPv4 routes, browse 50 entries per page and expand long lists in confirmation dialogs.
- Improved overlap detection, egress policy checks and list exchange. The route map processes up to 12,288 rows. Network administration supports larger approvals.
- Updating the panel leaves list activation, Headscale approvals and LAN client access unchanged. Receiver limits apply separately.

## 1.28.0

**Русский**

- В «Управлении сетью» можно запомнить API-токен Headscale или Tailscale в этом браузере. После входа в панель раздел подключается к сохранённому серверу автоматически. На общем устройстве отключите переключатель перед входом.
- **Отключить** приостанавливает автоматическое подключение. **Забыть токен** удаляет сохранённый доступ из браузера. Пароль панели и срок действия токена по-прежнему проверяются.

**English**

- Network administration can remember a Headscale or Tailscale API token in this browser and reconnect after panel sign-in. Turn off this option before signing in on shared devices.
- **Disconnect** pauses automatic reconnection. **Forget token** clears the saved access in this browser. Panel authentication and token validity checks still apply.

## 1.27.1

**Русский**

- Единый вид выпадающих списков на странице входа, в настройках, управлении сетью, маршрутах и остальных формах. Выбранная строка выделяется, стрелка меняет направление, длинные значения переносятся в меню.
- Список открывается с учётом свободного места. Проверены обе темы, короткие экраны и выбор с клавиатуры. Если браузер не поддерживает оформление раскрытого списка, используется его системное меню.

**English**

- A consistent picker on the sign-in page, in settings, network administration, routing and other forms. The selected row is highlighted, the arrow indicates the open state and long options wrap.
- Menus use available space above or below the field. Tested both themes, short viewports and keyboard navigation. Browsers without customizable select support keep their platform menu.

## 1.27.0

**Русский**

- **Управление сетью** открывается прямо в локальной панели. Проверьте выбранный сервер, вставьте API-токен и нажмите Enter. SSH не требуется. По HTTP токен передаётся до роутера без шифрования, используйте доверенную сеть.
- В Headscale можно изменить профиль локального пользователя или удалить его после проверки. При наличии устройств или ключей удаление блокируется. Последнего пользователя удалить нельзя.
- В карточке устройства можно завершить сеанс и изменить уже назначенные теги. [Инструкция](README.ru.md#управление-сетью)

**English**

- **Network administration** now accepts tokens directly over local IPs. Check the preselected server, paste a token and press Enter. No SSH required. HTTP sends the token to the router in cleartext, so use a trusted network.
- Edit local Headscale profiles or delete a user after a preview. Deletion is blocked for the last user and for users with devices or key records.
- Expire device keys and update existing device tags. [Guide](README.md#network-administration)

## 1.26.0

**Русский**

- Появился раздел «Управление сетью» для нового API Headscale 0.30 и официального Tailscale API v2. Для подключения нужен API-токен, настройки VPN роутера сохраняются.
- В карточке устройства можно проверить его адреса, одобрить маршруты и Exit Node, переименовать устройство или удалить регистрацию. В Headscale можно также создать пользователя и зарегистрировать устройство по коду из браузера.
- Ввод токена доступен через локальный SSH-туннель или HTTPS. Для HTTP в локальной сети панель показывает готовую команду. Сеанс завершается при выходе из раздела и после 10 минут бездействия. [Инструкция](README.ru.md#управление-сетью)

**English**

- Network administration supports the new Headscale 0.30 API and Tailscale API v2. Connecting with an API token leaves the router's VPN profile unchanged.
- Inspect devices, review access, approve routes and exit nodes, rename and remove devices. Headscale also supports user creation and registration by request ID.
- Token entry requires a local SSH tunnel or HTTPS. LAN HTTP shows the appropriate SSH command. Credentials expire on leaving the view or after ten idle minutes. [Guide](README.md#network-administration)

## 1.25.0

**Русский**

- В «Публикации маршрутов» можно предоставить доверенным устройствам доступ к действующим спискам сайтов. По умолчанию доступ закрыт. Публикация адресов, локальные подсети и Exit Node сохраняют свои настройки.
- На принимающем роутере выбирайте разные списки у нескольких источников. Источники проверяются по идентификатору и основным маршрутам Tailscale. Старые правила сохраняют прежние границы.
- [ZHeadscale 0.22.0](https://github.com/Zhanchuraev/ZHeadscale/releases/tag/v0.22.0) умеет получать списки и запрашивать DNS для выбранных имён и поддоменов. Новые адреса требуют действующего маршрута, иногда и одобрения на сервере. Для отдельных клиентов LAN доступна условная пересылка DNS. [Инструкция](README.ru.md#выбор-списков-и-dns-на-другом-устройстве).

**English**

- Share enabled IPv4 lists with selected tailnet devices. Access is off by default. Existing LAN, public routes and exit settings are preserved.
- Select lists per source for LAN clients. Named grants are matched against primary routes. ZHeadscale 0.22.0 supports split DNS for selected domains and subdomains. Conditional DNS forwarding is optional for LAN clients.

## 1.24.0

**Русский**

- В «Маршрутах DNS» теперь один редактор для доменов, IP-адресов и подсетей. Каталог хранит до 2048 записей. Списки можно загружать и скачивать в TXT.
- В «Правилах маршрутизации» выберите список и политику Keenetic. Правило можно отключить или удалить отдельно. При создании списка маршруты не включаются.
- Проверка выявляет пересечения политик и показывает имена без ответа DNS. Внешние IPv4 публикуются без Exit Node. IPv6 сохраняется в списке для редактирования и экспорта. Указывайте поддомены отдельно.
- Обновление сохраняет прежние объявления и настройки приёма. Пользовательские списки в дистрибутив не входят.

**English**

- DNS routes now has one editor for domains, IP addresses and subnets, with TXT import and export and up to 2048 saved entries.
- Choose a list and a Keenetic policy under Routing rules. Disable or delete a rule independently. Saving a new list does not publish it.
- Review detects overlapping policies and reports unresolved names. Publish IPv4 without an exit node. IPv6 is stored for editing and export. Enter subdomains separately.
- Existing advertisements and reception settings are preserved. Private lists are excluded from the release.

## 1.23.0

**Русский**

- Публикация маршрутов получила три вкладки. Для IPv4 можно выбрать узел или сеть, указать маску и описание. Для DNS можно создать несколько списков доменов и включать их отдельно.
- Добавлены импорт и выгрузка TXT. В каталоге помещается 1024 записи. Можно включить до 64 разных записей вместо 32. После разрешения DNS общий предел остаётся 64 сети с учётом локальных. Перед записью панель проверяет весь набор.
- В приёме маршрутов можно сразу отметить несколько клиентов и источников. Доступны все устройства из текущего списка и выбор с исключениями. Изменения применяются после подтверждения.
- Обновление сохраняет прежние объявления. Штатные статические маршруты, локальные подсети и Exit Node менять не требуется. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.23.0/README.ru.md#публичные-маршруты-без-exit-node).

**English**

- Route publishing now has tabs for IPv4 hosts and networks, named DNS lists and receiving routes. Each entry or list has its own switch.
- Import or download plain text. Store 1024 entries and enable up to 64 distinct inputs. The combined ceiling of 64 advertised prefixes including LANs still applies after DNS resolution. Review the full plan before applying.
- Select multiple sources for one or more existing clients, including all listed devices or all except selected. Native static routes and existing advertisements remain unchanged on upgrade. [Setup](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.23.0/README.md#public-routes-without-an-exit-node).

## 1.22.0

**Русский**

- В разделе «Сетевые правила → Публикация маршрутов» можно вручную добавить домены, IPv4 и подсети /24–/32. Перед публикацией панель показывает изменения и проверяет пересечения.
- Политику доступа Keenetic или подключение выбирают на источнике. Выход общий для опубликованных адресов и клиентов Exit Node, если он включён. Включать Exit Node для публикации не требуется.
- Для каждого клиента LAN можно принять внешние маршруты сразу от нескольких устройств. Переключатель не меняет публикацию локальных подсетей. На iPhone используйте [ZHeadscale 0.19.0](https://github.com/Zhanchuraev/ZHeadscale/releases/tag/v0.19.0).
- Убрана интеграция с XKeen. Если она была активна, сначала отключите раздачу сервисов, импорт и старый приём в предыдущей панели. Выберите обычный выход или политику Keenetic. [Инструкция и ограничения DNS](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.22.0/README.ru.md#публичные-маршруты-без-exit-node).

**English**

- Under Network rules → Route publishing, enter hostnames, IPv4 addresses and /24–/32 networks. Review the prefix changes and conflicts before applying.
- Choose one uplink or Keenetic policy on the publisher. Existing exit clients share that choice. No exit node is required.
- Each LAN client can accept public routes from several devices without changing local advertisements. iPhone support is available in ZHeadscale 0.19.0.
- Removed the XKeen integration. Disable active service sharing, import and old source selections in the previous version before upgrading. Choose system routing or a Keenetic policy. [Setup and DNS limitations](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.22.0/README.md#public-routes-without-an-exit-node).

## 1.21.0

**Русский**

- В разделе XKeen появились «Сервисы по доменам». Выберите получателя и сервисы YouTube, Instagram и ChatGPT. Источник передаёт соединения локальному SOCKS5 по имени сайта. Правила Xray остаются на роутере.
- Приём доступен в ZHeadscale 0.18 и на второй панели для одного клиента LAN. Добавлены проверка устройства, отдельное подтверждение и счётчики DNS и TCP.
- Функция по умолчанию выключена. Нужна свободная служебная сеть 10.253.240.0/20. Поддерживаются системный DNS и TCP 80/443. Ограничения и отключение описаны в README.

**English**

- XKeen now supports domain selection for YouTube, Instagram and ChatGPT. Choose one receiving peer. The source passes connections by hostname to its local SOCKS5 listener.
- Receive in ZHeadscale 0.18 or on another router for one LAN client. Includes peer validation, explicit confirmation and DNS/TCP counters.
- Off by default. Requires an unused 10.253.240.0/20 service subnet. Supports system DNS and TCP 80/443. See the README for limitations and rollback.

## 1.20.0

**Русский**

- В разделе **XKeen** два направления. Откройте **Раздавать через этот роутер**, чтобы выбрать сервисы, адреса или подходящие правила XKeen. Один переключатель останавливает всю раздачу панели после подтверждения. Вкладка **Использовать на этом роутере** показывает доступ локальных устройств и открывает выбор источника.
- Для выборочной маршрутизации включать Exit Node не требуется. После фоновой проверки панель показывает имена без подходящего IPv4. Остальные маршруты продолжают работать.
- В **Дополнительных настройках** можно объединить соседние IPv4 без добавления лишних адресов. С этой опцией полный импорт принимает до 64 уникальных записей вместо 32. Лимит панели после DNS и объединения составляет 64 сети вместе с обычными подсетями. Новым префиксам может потребоваться одобрение на сервере.
- Обновление сохраняет клиент Tailscale, выход и правила доступа. Объединение выключено по умолчанию.

**English**

- **XKeen** now has two directions. **Share through this router** lets you choose services, destinations or eligible XKeen rules. One switch stops all panel-managed public sharing after confirmation. **Use on this router** shows LAN grants and opens the source selector.
- Selective routing works without enabling an exit node. After a background DNS check the panel lists names without usable IPv4 answers. Other routes keep working.
- Under **Advanced settings**, merge adjacent IPv4 prefixes without including additional addresses. This lets full imports accept up to 64 unique entries instead of 32. The overall panel limit after DNS and merging is 64 prefixes including ordinary subnets. New prefixes may need controller approval.
- Upgrading preserves the Tailscale client, outbound connection and access policies. Merging is off by default.

## 1.19.3

**Русский**

- На главной странице появится предупреждение, если старый обработчик 95 при обновлении сетевых правил перезапускает S07 и ждёт Exit Node. Это ожидание может задерживать запуск следующих обработчиков, включая XKeen.
- В разделе **Диагностика → Обновление правил сети** можно повторить проверку. Для проверенных вариантов доступно исправление с резервной копией и возврат к исходному файлу. После ручных правок панель блокирует автоматическую замену.
- Установка версии 1.19.3 только добавляет проверку. Для замены обработчика нужно отдельно подтвердить действие. Панель не перезапускает VPN и не меняет конфигурацию XKeen.

**English**

- The dashboard warns when an old netfilter callback restarts S07 and waits for an exit node. That wait can delay other callbacks, including XKeen.
- **Diagnostics → Network rule updates** offers a fresh check and, for recognized versions, a backed-up repair and restore. The panel refuses to overwrite edits made after the backup.
- Installing this update enables detection only. Replacing the callback requires separate confirmation. The panel leaves the VPN running and preserves XKeen settings.

## 1.19.2

**Русский**

- В меню «Сетевые правила» появился пункт **XKeen**. Здесь можно выбрать сервисы, добавить адреса вручную, настроить исключения, лимит и выход. В «Подсети и DNS» остались сводка и ссылка на редактор.
- Нажмите на IP в списке устройств, чтобы открыть выбор источника маршрутов именно для этого клиента. На телефоне кнопка «Приём маршрутов» ведёт прямо к списку.
- Поиск по настройкам дожидается загрузки сервисов и раскрывает блок импорта. Обновление сохраняет текущие правила и режим Exit Node.

**English**

- **XKeen** now appears under Network rules. Choose services, enter destinations, set exclusions and limits, and select egress. Subnets and DNS keeps a summary and a link to the editor.
- Select a local IP to edit that device’s route source. On mobile, use Receive routes to jump to the receiving section.
- Settings search waits for the service catalog and expands the import controls. Existing rules and exit node settings are preserved.

## 1.19.1

**Русский**

- При перестройке сетевых правил Keenetic панель до четырёх раз перепроверяет доступность XKeen перед снятием маршрутов. Если DNS временно не отвечает, панель повторяет запрос перед сокращением списка.
- Если во время проверки вы изменили выбор сервисов или исключения, приоритет остаётся за вашими настройками.

**English**

- Background refresh rechecks XKeen up to four times during a Keenetic netfilter reload and retries partial DNS results before withdrawing routes.
- Manual settings saved while a background check is in progress take precedence.

## 1.19.0

**Русский**

- В разделе «Подсети и DNS» можно найти сервисы XKeen по названию, проверить адреса из правил и локальных категорий GeoSite и выбрать нужные группы. Добавлены шаблоны популярных сервисов.
- Выборочная раздача учитывает исключения и лимит внешних маршрутов. Панель обновляет IP по DNS и перепроверяет адреса управления и прокси. Новые имена в группах требуют подтверждения.
- Обновление сохраняет текущие объявления, настройки XKeen, выход и клиент Tailscale. [Настройка и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.19.0/README.ru.md#выбор-сервисов-xkeen).

**English**

- Find and choose XKeen services by name. Review exact destinations from explicit rules, local GeoSite categories and built-in templates.
- Selective sharing supports exclusions, a route budget, DNS refresh and management and proxy address checks. Approve newly discovered names before sharing.
- Upgrading preserves existing advertisements, egress, XKeen settings and the Tailscale client. [Setup and limitations](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.19.0/README.md#choosing-xkeen-services).

## 1.18.0

**Русский**

- В разделе «Подсети и DNS» можно раздать точные адреса из правил XKeen и включить автоматическое обновление списка. Перед сохранением видны подходящие записи и количество пропущенных целей. Отдельные записи можно скопировать в ручной список.
- Для каждого клиента LAN можно выбрать один источник внешних маршрутов или оставить автоматический приём только частных сетей. Учитываются одобренные внешние IPv4 основного узла от /24 до /32, включая объявленные вручную.
- Функция выключена по умолчанию. Обновление сохраняет выход, LAN, настройки XKeen и клиент Tailscale. Для работы не требуется Exit Node. [Настройка и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.18.0/README.ru.md#раздача-маршрутов-xkeen-и-выбор-источника).

**English**

- Preview eligible XKeen destinations and skipped targets, copy selected entries to the manual list or enable automatic sync.
- Choose one source of dynamic public IPv4 routes per LAN client or accept only private automatic routes. This includes the primary peer’s approved /24 to /32 public routes regardless of whether they came from XKeen or a manual advertisement.
- Sharing is opt-in. The update preserves egress, LAN, XKeen and Tailscale client settings. No exit node is required. [Setup and limitations](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.18.0/README.md#advertising-xkeen-routes-and-choosing-a-source).

## 1.17.0

**Русский**

- В «Подсети и DNS» появились независимые настройки «Принимать маршруты» и «Раздавать маршруты». В обычном Headscale и Tailscale можно направить отдельные внешние IPv4 через другой роутер без Exit Node. Обновление сохраняет текущие настройки. Одобрение маршрутов и права доступа остаются на сервере.
- До 32 записей в группе — точные домены, IPv4 или сети от /24 до /32. Всего до 64 префиксов с учётом ручных подсетей. Панель проверяет пересечения и примерно раз в минуту обновляет A-записи через системный DNS. При ошибке убирает адреса, зависящие только от недоступного имени. Общие IP могут затронуть несколько сайтов. Отключение группы сохраняет ручные маршруты и LAN.
- Публичные маршруты и клиенты Exit Node используют один общий выход. В режиме «XKeen — по правилам роутера» проверяются цепочки Hybrid, порты и основной WAN. Разрешённые исключения выходят напрямую. Перед остановкой или обновлением XKeen выберите другой безопасный выход. [Настройка и ограничения](README.ru.md#публичные-маршруты-без-exit-node).
- В разделе «Выход в интернет → Маршруты сайтов» можно направить отдельные сайты через выбранный Exit Node. До 32 доменов с поддоменами для клиентов с политикой по умолчанию и DNS роутера. Нужны ОС 5.1 и новее, поддержка маршрутов DNS и OpkgTun в приоритетах подключений.
- Правило можно приостановить, возобновить или удалить. Панель проверяет пересечения, показывает изменения перед подтверждением и сверяет запись. При несохранённых настройках роутера запись блокируется.
- Вкладка App Connector позволяет включить роль в облачной сети Tailscale и посмотреть домены и количество обнаруженных адресов. Домены и доступ задаются на сервере.

**English**

- **Subnets and DNS** now has independent **Accept routes** and **Advertise routes** controls. Standard Headscale and Tailscale networks can route individual public IPv4 destinations through another router without an exit node. Upgrading preserves existing settings. Route approval and permissions stay on the controller.
- Enter up to 32 exact hostnames, IPv4 addresses or /24 to /32 networks. The 64-prefix limit includes manual subnets. The panel checks for overlaps and refreshes A records through system DNS about once a minute. A failed lookup withdraws addresses exclusive to that name. Shared IPs may affect multiple sites. Disabling the group keeps manual routes and LAN prefixes.
- Public routes and exit node clients share one outbound connection. **XKeen — follow router rules** checks Hybrid chains, listeners and the main WAN. Explicit exceptions go directly. Select a different safe connection before stopping or upgrading XKeen. [Setup and limitations](README.md#public-routes-without-an-exit-node).
- In Internet access → Site routes, send selected sites through the active exit node. Up to 32 domains and their subdomains apply to clients using the default policy and router DNS. Requires OS 5.1 or later, DNS routes and OpkgTun in connection priorities.
- Pause, resume or delete individual rules. The panel checks domain overlaps, previews changes and verifies writes. Unsaved router settings block writes.
- The App Connector tab lets you enable the role on a Tailscale cloud network and inspect domains and learned address counts. Configure domains and permissions on the controller.

## 1.16.0

**Русский**

- В разделе «Выход в интернет» откройте «Выход для устройств». Найдите зарегистрированного клиента по имени, IP или MAC и назначьте ему существующую политику Keenetic с единственным подключением Tailscale. Для возврата выберите политику сегмента или доступную обычную политику.
- Перед назначением панель проверяет выбранный Exit Node, доступ к своей LAN и маршрут IPv4 в таблице политики. Перед сохранением она сверяет, что меняется только выбранное устройство. Несохранённые изменения в Keenetic блокируют запись.
- Все назначенные устройства используют один активный выход роутера. При отключении выхода политика остаётся на устройстве. После обновления распределение клиентов и настройки Tailscale сохраняются.

**English**

- Open Exit node for LAN devices under Internet access to find a registered client by name, IP or MAC. Assign an existing Keenetic policy dedicated to Tailscale, restore segment inheritance or return to an available regular policy.
- Before assigning an exit, the panel checks the selected Exit Node, LAN access and the policy's IPv4 route. Only the selected client's binding may change. Unsaved Keenetic changes block writes.
- Assigned clients share the router's active exit. Their policy stays in place if the exit is turned off. Updating the panel preserves existing assignments and Tailscale settings.

## 1.15.0

**Русский**

- В разделе «Выход в интернет» можно назначить резервный Exit Node для текущего профиля. После трёх последовательных сбоев панель проверит доступность резерва и попробует переключиться один раз. Возврат на основной узел выполняется вручную. По умолчанию резервирование выключено.
- Кнопка «Проверить интернет» проверяет IPv4 через выбранный выход. После выбора узла в панели проверка запускается автоматически. Отдельно показаны проблемы с DNS, маршрутом и контрольными точками.
- При переходе между двумя внешними узлами сохраняется выбор «Доступ к своей LAN». Переключение не использует промежуточный прямой выход.

**English**

- In Internet access, assign a standby exit node to the active profile. After three consecutive failures the panel verifies the backup and attempts a single switch. Select the primary again to return. Failover is off by default.
- Check internet access tests IPv4 through the selected exit. The panel runs the same check after a selection and distinguishes DNS, route and connectivity problems.
- Switching between external exit nodes preserves the LAN access setting without selecting direct internet access in between.

## 1.14.5

**Русский**

- Форма входа теперь выглядит как в веб-конфигураторе Keenetic. Под заголовком «Вход в веб-конфигуратор» сразу идут поля с подсказками «Имя пользователя» и «Пароль» внутри. При первом запуске сохранена инструкция по созданию учётной записи панели.

**English**

- The sign-in form now matches the Keenetic web configurator. Username and password hints appear inside the fields directly below the heading. First-time setup still explains how to create a panel account.

## 1.14.4

**Русский**

- В «Клиентах» появились вкладки Tailscale и «Клиенты роутера». В локальном списке можно найти устройство по имени, IP или MAC, скрыть отключённых клиентов и открыть карточку. «Разбудить по сети» запрашивает подтверждение для выбранной сетевой карты и сегмента.
- В меню шестерёнки доступны язык, оформление, журнал, консоли Keenetic, поддержка и выход. «Перезагрузка» относится ко всему роутеру и требует отдельного подтверждения.
- Обновление данных теперь рядом с заголовком «Системный монитор». Время обновления и ссылка на GitHub перенесены в «Клиент и панель». Индикатор прокрутки меню стал серым.

**English**

- Devices now has Tailscale and Router clients tabs. Search local devices by name, IP or MAC, hide offline clients and open a client card. Wake on LAN asks you to confirm the adapter and segment.
- The gear menu has language, appearance, router logs, console links, support and sign-out controls. Reboot requires a separate confirmation and restarts the entire router.
- Refresh moved to System monitor. Client and panel shows the last refresh time and the GitHub link. The navigation scrollbar is now grey.

## 1.14.3

**Русский**

- Под выбором языка появились «Не могу войти» и «Центр поддержки». Нажмите на команду сброса, чтобы скопировать её для SSH. В центре поддержки есть инструкция, ссылки на GitHub, выпуски и почту автора.
- Лупа рядом с шестерёнкой и сочетание Ctrl+K или ⌘K открывают поиск по 40 настройкам и разделам. Выбранный пункт подсвечивается, запрос остаётся в браузере.
- Из бокового меню убрана строка со статусом и версией. При потере связи предупреждение остаётся видимым.

**English**

- Added **Can't sign in** and **Support center** below the language selector. Copy the reset command for SSH or open the guide, repository, release history, issue tracker and contact email.
- Use the magnifying glass next to the gear, Ctrl+K or ⌘K to search 40 settings and sections. Selected targets are highlighted. Queries stay in the browser.
- Removed the duplicate connection status and version from the sidebar. Connection warnings remain visible.

## 1.14.2

**Русский**

- Исправлено чтение адресов на роутерах с PPP и PPPoE. Когда маска указана у удалённого конца соединения, панель теперь корректно строит список сегментов LAN и клиентов Wake-on-LAN. Адреса обоих концов учитываются при проверке пересечений. Настройки провайдера не меняются.

**English**

- Fixed LAN segment and Wake-on-LAN discovery on routers with PPP and PPPoE interfaces that report the prefix length on the peer. Both endpoints take part in overlap checks. ISP settings are unchanged.

## 1.14.1

**Русский**

- Wake-on-LAN стал доступен для зарегистрированных спящих компьютеров без текущего IPv4. Если Keenetic забыл сегмент, выберите его вручную. Пакет уйдёт только в выбранный сегмент. Появление адреса после пробуждения не мешает проверке устройства.
- Команда `tailscalekeen wake-status` выводит сводку без адресов и имён. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.14.1/README.ru.md#пробуждение-компьютера).

**English**

- Wake-on-LAN now supports registered offline computers without an IPv4 lease. If the router has forgotten the segment, choose one explicitly. Only that segment receives a packet. The status check can recognize a device after it acquires an address.
- `tailscalekeen wake-status` prints counts without names or addresses. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.14.1/README.md#wake-a-computer).

## 1.14.0

**Русский**

- В разделе **Доступ устройств** для каждого клиента можно ограничить доступ к удалённым IPv4-подсетям по протоколу, портам и расписанию. Ограничения распространяются и на автоматически добавляемые маршруты. При обновлении существующие разрешения сохраняются.
- В разделе **Клиенты** можно разбудить компьютер по Wake-on-LAN, проверить его адреса и сегмент перед отправкой, затем отдельно проверить, появился ли он в сети.
- Для расписаний нужен модуль `xt_time` и верное время. Смещение UTC задаётся вручную. Перед откатом на старую версию заблокируйте устройства с ограничениями. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.14.0/README.ru.md#ограничения-для-одного-устройства).

**English**

- **Device access** supports per-device protocols, destination ports and weekly schedules for remote IPv4 subnets, including future automatic routes. Existing permissions are preserved on upgrade.
- **Devices** includes Wake-on-LAN with a target and segment review and a separate online status check.
- Schedules require `xt_time`, an accurate clock and a fixed UTC offset. Block restricted devices before downgrading to a version that ignores limits. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.14.0/README.md#per-device-limits).

## 1.13.0

**Русский**

- В разделе **Сетевые правила → Карта маршрутов** показаны подсети, основные узлы, возможный резерв и пересечения.
- Мастер 4via6 рассчитывает адрес устройства и префикс площадки. Объявление маршрута требует подтверждения. Для Site-to-Site проверяйте обе площадки. Приём маршрутов и отключение SNAT действуют на весь клиент.
- Управление службой панели и штатной интеграцией S07 перенесено в Go. Обновление самой панели не включает новые маршруты. [Инструкция](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.13.0/README.ru.md#карта-маршрутов).

**English**

- The **Route map** shows subnets, primary nodes, potential backups and overlaps.
- Calculate a 4via6 prefix and device address, review the advertisement or configure the local side of a site-to-site link. Route acceptance and subnet SNAT affect the whole client.
- Go now controls the panel service and managed S07 integration. Updating the panel does not enable new routes. [Guide](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.13.0/README.md#route-map).

## 1.12.0

**Русский**

- В разделе **Интернет → Профили подключения** можно добавлять сети Tailscale и Headscale, выбирать сохранённый профиль и возвращаться к предыдущему. Перед переключением откройте панель по LAN. Активные правила LAN и особая политика выхода блокируют смену сети.
- Кнопка **Запомнить настройки** сохраняет параметры без ключей для сравнения. Панель показывает срок действия ключа устройства и различает повторный вход, ожидание одобрения и подключение.
- При неполном ответе GitHub панель повторяет проверку по точному тегу релиза. Сохраняются проверки адресов и SHA-256. С версии 1.11.1 обновляйтесь в панели. Если версия 1.11.0 или старше сообщает `Incomplete release assets` из-за регистра букв, нужен [разовый переход через SSH](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.12.0/README.ru.md#переход-на-tailscalekeen-1111).

**English**

- Use **Internet → Connection profiles** to add Tailscale or Headscale networks, switch saved profiles and return to the previous one. Connect over LAN before switching. Active LAN rules and custom egress policies prevent a network change.
- Save settings for comparison without keys. Check device key expiry and distinguish sign-in, approval and connected states.
- When GitHub returns incomplete metadata, the panel checks the exact release tag again. URL and SHA-256 verification remain in place. Update from 1.11.1 in the panel. If 1.11.0 or earlier reports `Incomplete release assets` because of the repository case change, [update once over SSH](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.12.0/README.md#upgrading-to-tailscalekeen-1111).

## 1.11.1

**Русский**

- Панель и проект на GitHub теперь называются **TailscaleKeen**. Обновлятор поддерживает оба написания. Если в версии 1.11.0 или более ранней проверка выдаёт ошибку `Incomplete release assets`, [один раз обновите панель через SSH](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.11.1/README.ru.md#переход-на-tailscalekeen-1111).
- Диагностика распознаёт вариант запуска XKeen WebUI от umarcheh001. Общие подсети Tailscale и ZeroTier остаются в списке пересечений. Панель считает их по префиксам и показывает отдельно от предупреждений о пересечениях с LAN.
- Проверка Headscale различает недоступность сетевого пути и ошибку HTTPS. Когда другой протокол отвечает, отсутствие пути по одному семейству адресов видно в деталях проверки.

**English**

- The panel and GitHub project are now **TailscaleKeen**. The updater accepts both repository spellings. If 1.11.0 or earlier reports `Incomplete release assets`, [upgrade once via SSH](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.11.1/README.md#upgrading-to-tailscalekeen-1111).
- Recognize the umarcheh001 XKeen WebUI init script. Count Tailscale prefixes overlapping ZeroTier once and keep them in the Routes view, separate from LAN warnings.
- Distinguish an unavailable route or source address from an HTTPS failure. When the other address family works, the affected one remains visible in check details.

## 1.11.0

**Русский**

- Появился раздел **Статус → Состояние сети** с картой активных соединений, счётчиками Direct, DERP и Peer Relay и предупреждением об истечении ключа роутера. У неактивных клиентов последнее имя DERP больше не выдаётся за текущий путь.
- Добавлен поиск источников подсетей, пересечений LAN и ZeroTier, дубликатов и вложенных сетей. Проверяется наличие префикса в таблице 52. Отдельно показаны признаки установки XKeen, XKeen WebUI, HydraRoute Neo и NeoFit.
- По запросу доступны проверки Headscale по IPv4 и IPv6, DNS, MagicDNS, признаков AdGuard, регионов DERP, MTU интерфейса и серий ICMP. Добавлен сводный отчёт без сетевых идентификаторов. Поддержаны обе темы и языки панели.

**English**

- Added **Status → Network health** with active connection paths, Direct, DERP and Peer Relay counters and router key expiry warnings. Idle peers no longer show an old DERP region as an active transport.
- Added searchable route sources, LAN and ZeroTier overlaps, duplicate and nested networks, exact prefix checks in table 52 and installation indicators for XKeen, XKeen WebUI, HydraRoute Neo and NeoFit.
- Added on-demand IPv4 and IPv6 Headscale checks, DNS, MagicDNS, AdGuard indicators, DERP timings, interface MTU, ICMP history and a summary export without network identifiers. Both languages and themes are supported.

## 1.10.2

**Русский**

- При обновлении установщик и стартовый обработчик LAN больше не ждут друг друга. Панель начинает отвечать по HTTP, а затем проверяет правила LAN в фоне после освобождения блокировки. Отключённые и сторонние обработчики не запускаются.

**English**

- Break the installer/startup lock cycle. The server starts accepting HTTP requests before the background LAN sync waits for the installer to finish. Disabled and third-party hooks are left alone.

## 1.10.1

**Русский**

- Обработчики LAN и выхода Tailscale до двух секунд ждут освобождения панели. При ошибке в журнале панели фиксируются имя обработчика и этап сбоя без вывода сетевых команд.
- При перезагрузке XKeen панель проверяет готовность цепочек перед повторной установкой правил. Защита от непредусмотренного выхода в интернет остаётся включённой. Для выхода через XKeen больше не требуется опрашивать список политик Keenetic из обработчика.

**English**

- LAN and egress hooks wait up to two seconds for the operation lock. The audit log identifies a failed hook and stage without storing command output.
- During XKeen reloads, verify proxy targets before retrying an interrupted install, keeping the exit guard in place. XKeen synchronization no longer queries the router's native policy list.

## 1.10.0

**Русский**

- В «Сетевых правилах» появился раздел «Порты и сервисы». Настройте HTTP, HTTPS, TCP или TLS → TCP на локальное приложение, скопируйте адрес и измените назначение. Удаление учитывает конкретный путь. Для именованных сервисов есть приостановка и возобновление объявления.
- Панель читает правила Serve с роутера, проверяет конфликты и сверяет конфигурацию до и после применения. Funnel, временные и неподдерживаемые правила защищены от редактирования. Команда `tailscalekeen serve-status` показывает состояние в JSON.
- Добавлены проверка DNS и MagicDNS, запросы A и AAAA, проверка связи с узлом по ICMP и PeerAPI, рекомендация выходного узла с подтверждением. Монитор показывает график скорости за последнюю минуту. Обновлены меню, таблицы и мобильная вёрстка.
- Установка панели сама не создаёт правил, не обновляет клиент и не меняет nginx. [Инструкция и ограничения](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.10.0/docs/client-coverage.ru.md).

**English**

- **Network rules → Ports and services** supports private HTTP, HTTPS, TCP and TLS-terminated TCP forwarding, address copying, target editing and path-specific removal. Pause and resume named service advertisements.
- Review conflicts and verify the live configuration before and after applying a rule. Funnel, temporary listeners and unsupported handlers stay read-only. Run `tailscalekeen serve-status` for JSON status.
- Check DNS and MagicDNS, A and AAAA records, ICMP and PeerAPI connectivity, and review an exit node suggestion. View one minute of traffic history in the monitor. Navigation, tables and small screens have been refined.
- Panel installation leaves existing listeners, nginx and the Tailscale client intact. [Guide and limitations](https://github.com/Zhanchuraev/TailscaleKeen/blob/v1.10.0/docs/client-coverage.md).

## 1.9.3

**Русский**

- При обновлении панели служба маршрутизации S07 теперь переходит на новый исполняемый файл вместе с панелью. Установщик проверяет запуск и состояние маршрутов. При ошибке он восстанавливает прежнюю версию. Изменение касается только работающей службы, которую ранее перенесла на Go сама панель.
- Обновление клиента Tailscale проверяет сохранность маршрутов к устройствам, принятым подсетям и выбранному Exit Node. Если после повторной проверки ранее работавшие маршруты или правила Tailscale отсутствуют, запускается откат клиента.
- В диагностике появились предупреждения о запуске из старого файла и о пропавших цепочках или переходах iptables. Проверка учитывает режим netfilter и не меняет правила роутера.

**English**

- Panel updates now restart the active S07 routing service from the new executable, verify its routing state and restore the previous version on failure. Only services previously migrated to Go by TailscaleKeen are eligible.
- Tailscale client updates verify routes to devices, accepted subnets and the selected exit node. If previously working routes or firewall rules are still missing after a recheck, the updater starts a rollback.
- Diagnostics now warn about stale executables and missing iptables chains or jumps. Firewall checks respect the netfilter mode and leave router rules unchanged.

## 1.9.2

**Русский**

- Исправлена ошибка «Проверка сессии не пройдена» при входе и создании первой учётной записи в 1.9.1. Панель сохраняет новый код формы, а после выхода очищает предыдущий сеанс. Серверная проверка остаётся включённой.
- Если войти в 1.9.1 не получается, [обновите только панель через SSH](README.ru.md#обновления), затем перезагрузите страницу. Сбрасывать пароль не нужно. Обновление сохраняет учётную запись, клиент Tailscale и сетевые настройки.
- Перед публикацией GitHub Actions проверяет в Chrome вход, первичную настройку, выход и повторный вход с новой сессией.

**English**

- Fixed the session validation error on sign-in and first account setup introduced in 1.9.1. The panel retains the new form token and clears the previous session on sign-out. Server-side validation remains enabled.
- If you cannot sign in to 1.9.1, [update the panel only via SSH](README.md#upgrade-an-existing-panel) and reload the page. No password reset is needed. The update preserves your account, Tailscale client and network settings.
- Before publishing, GitHub Actions checks sign-in, first account setup, sign-out and signing back in with a new session in Chrome.

## 1.9.1

**Русский**

- В «Подсетях и DNS», параметрах Exit Node и дополнительных настройках клиента можно отменить правки в отдельной форме. Если изменить данные во время проверки, панель отменит устаревшее подтверждение.
- Панель различает пропажу связи с роутером и отключение клиента от сети. Повторная проверка связи сохраняет ввод. Увеличен контраст текста в обеих темах, на невысоких экранах меню занимает меньше места.
- Исправлены запаздывающие ответы журналов и повторное создание копии при двойном нажатии. Taildrop сохраняет файл и получателя при возврате к активной передаче. Отмена подтверждения AWG возвращает введённый профиль в скрытое поле.
- В «Доступе устройств» адрес без маски и маска с точками обрабатываются одинаково в списке и в разрешениях. При отключении правил панель снимает собственный обработчик netfilter.
- Уточнены проверки остановки клиента перед откатом, обработка неполного восстановления и сброса времени на роутере. При выходе панель очищает открытые формы и сведения об устройствах. Обновление самой панели сохраняет выбранный клиент.

**English**

- Discard edits independently in subnet, DNS, exit node and advanced client forms. Changing values while a preview is loading cancels the outdated preview.
- The panel distinguishes an unreachable router from an offline client. Retry keeps edits intact. Both themes have clearer labels and short desktop screens have a more compact menu.
- Fixed out-of-order logs and duplicate backup creation on double-click. Returning to an active Taildrop transfer keeps the file and recipient. Cancelling an AWG preview restores the masked draft.
- Device access now handles individual IPs and dotted masks consistently. Disabling the policy removes the panel’s own netfilter hook.
- Improved rollback checks when the client cannot stop, a restore is incomplete or the router clock resets. Signing out clears open forms and device details. Updating the panel keeps the installed client.

## 1.9.0

**Русский**

- Новые установки используют официальный Tailscale Stable. Обновление панели сохраняет выбранную сборку.
- В разделе **Интернет → AmneziaWG** можно отдельно установить проверенную по SHA-256 сборку LiuTangLei для ARM64, обновить её и вернуться на официальный клиент. Сборка v1.106.4-r4 использует базу 1.106.4. Понижение требует отдельного согласия и подтверждённого выключенного Tailnet Lock.
- Добавлены создание, импорт и экспорт JSON, пробное включение AmneziaWG 3.1 и автоматическая попытка возврата через 120 секунд без подтверждения. Режим применяется ко всему узлу, для связи нужен совместимый профиль с обеих сторон. [Инструкция](README.ru.md)

**English**

- Fresh installations use official Tailscale Stable. Panel upgrades keep the chosen client.
- **Internet → AmneziaWG** offers optional installation and updates of the SHA-256 pinned LiuTangLei ARM64 build and a return to the official client. Release v1.106.4-r4 uses base 1.106.4. Downgrades require explicit consent and confirmed disabled Tailnet Lock.
- Generate, import or export JSON profiles and try AmneziaWG 3.1. The panel attempts to revert unconfirmed changes after 120 seconds. The transport applies to the whole node and peers need a compatible profile. [Guide](README.md)

## 1.8.0

**Русский**

- Убраны AWG и сторонний канал обновлений. Панель использует официальный Tailscale. Для замены сторонней сборки с тем же номером версии есть отдельная команда `tailscalekeen restore-official-client`. При замене клиента VPN кратковременно отключится.
- В главном меню появились **Файлы**. Можно посмотреть входящие Taildrop и путь к папке, скачать файл, переслать его с роутера или отправить новый с телефона и компьютера.
- Обновлена обработка правил netfilter и маршрутов при работе рядом с XKeen, XKeen WebUI и ZeroTier. Для HydraRoute Neo и NeoFit проверено сохранение соседних правил на стенде с имитацией цепочек и меток. Границы проверки описаны в [инструкции](README.ru.md).

**English**

- Removed AWG and the third-party update channel. The panel uses official Tailscale. Run `tailscalekeen restore-official-client` to replace a third-party build with the same version number. Replacing the client briefly interrupts VPN connectivity.
- Open **Files** to view Taildrop items and their directory, download or forward a received file, or send a new file from a phone or computer.
- Refined netfilter and routing rule handling alongside XKeen, XKeen WebUI and ZeroTier. Tests for HydraRoute Neo and NeoFit used simulated chains and marks to check preservation of neighbouring rules. See the [compatibility notes](README.md).

## 1.7.1

**Русский.** В «Клиенте и панели» для Tailscale-AWG снова доступна кнопка **Проверить обновления**. Панель показывает полную версию с ревизией, проверяет отдельный канал LiuTangLei и даёт ссылку на изменения. Установка требует подтверждения и сверки обоих файлов с закреплёнными SHA-256. При ошибке проверки после перезапуска панель пытается восстановить предыдущий клиент и состояние. Обычный канал Tailscale не подменяет AWG.

**English.** **Check for updates** is available for Tailscale-AWG under **Client and panel**. The panel shows the full revision and checks the separate LiuTangLei release channel with links to release notes. Installation requires confirmation and both pinned SHA-256 hashes. If checks fail after restarting, the panel attempts to restore the previous client and state. The official Tailscale channel cannot replace AWG.

## 1.7.0

**Русский.** В разделе «Клиент и панель» появился транспорт AmneziaWG 3.1 внутри Tailscale. Для ARM64 доступна отдельная установка совместимого клиента LiuTangLei. Панель проверяет контрольные суммы, сохраняет предыдущий клиент и проверяет регистрацию после замены. WireGuard остаётся включённым до отдельного подтверждения. Для AWG можно создать или импортировать общий JSON. Если не подтвердить связь за 120 секунд, панель попытается вернуть прежний режим.

В режиме «Все подсети Tailscale» фильтр учитывает выходной интерфейс. Если более приоритетное правило уже выбрало ZeroTier для того же адреса, панель сохраняет этот путь.

**English.** Client and panel now supports AmneziaWG 3.1 inside Tailscale. The optional LiuTangLei ARM64 client installer verifies pinned checksums, backs up the previous client and checks its registration after replacement. WireGuard remains active until you explicitly switch. Generate or import a shared JSON profile for AWG. The panel attempts to restore the previous transport if you do not confirm within 120 seconds.

All subnets now respects an earlier routing decision that sends overlapping addresses through another interface such as ZeroTier.

## 1.6.0

**Русский.** В «Доступе устройств» для каждого клиента можно выбрать все текущие и будущие подсети Tailscale, сети определённых узлов или отдельные подсети вручную. Можно также закрыть клиенту доступ через Tailscale. Режим «Все подсети» следует за одобренными маршрутами IPv4 и исключает локальные сети роутера и маршрут по умолчанию. При обновлении сохраняются прежние разрешения, в том числе сочетания ручных подсетей и выбранных узлов.

**English.** Device access now lets each client follow all current and future Tailscale subnets, follow specific peers, or use a manual subnet list. You can also block a client's access through Tailscale. All subnets follows approved IPv4 routes and excludes the router's local networks and the default route. Existing rules keep their permissions on upgrade, including combinations of manual subnets and peer grants.

## 1.5.0

**Русский.** В разделе «Доступ устройств» теперь можно выбрать телефон или другой узел Tailscale как источник подсетей для конкретного клиента Keenetic. Панель показывает активные IPv4-сети, подхватывает новые маршруты и снимает автоматические разрешения при их отзыве. Ручные правила сохраняются отдельно. Добавлены предварительный просмотр изменений, удаление последнего правила с подтверждением и команды SSH для проверки и применения.

**English.** Device access can now follow a phone or another Tailscale peer for each Keenetic client. The panel displays active IPv4 subnets, picks up newly approved routes and removes withdrawn automatic grants. Manual grants stay separate. Review source changes, confirm removal of the last rule or use the new SSH commands to preview and apply a policy.

## 1.4.4

**Русский.** Перед откатом обновлятор проверяет, что новая служба остановилась. При сбое остановки сохраняются обе версии панели. Если исполняемый файл заменили при работающей службе, сценарий управления сохраняет PID процесса и сообщает причину ошибки.

**English.** The updater verifies that the new service has stopped before rolling back. If it cannot stop the service, it keeps both installations. The service script preserves the running process ID and reports an error if its executable was replaced while it was running.

## 1.4.3

**Русский.** Язык выбирается на странице входа. Ссылка на проект GitHub доступна внизу панели. В уведомлениях об обновлениях появились ссылки на список изменений.

**English.** Choose the language on the sign-in screen. The panel footer links to the GitHub project. Update notices include release notes links.

## 1.4.2

**Русский.** Язык можно выбрать в списке под кнопкой входа. Выбор сохраняется в браузере. Удаление разрешений из политики LAN сохраняется, даже когда один из ранее настроенных маршрутов недоступен. Панель проверяет маршруты для новых разрешений.

**English.** Select your language below the sign-in button. The browser remembers your selection. You can revoke LAN permissions while an existing subnet route is unavailable. The panel checks routes for newly granted access.

## 1.4.1

**Русский.** Внешний Exit Node можно выбрать при включённом доступе из LAN. Правила для устройств и сегментов продолжают действовать. Если маршрут к защищённой IPv4-подсети пропадает, подключение к ней приостанавливается до восстановления маршрута.

**English.** You can select an external exit node while the LAN access policy is active. Device and segment rules still apply. If the route to a protected IPv4 subnet disappears, access to that subnet pauses until the route returns.

## 1.4.0

**Русский.** После входа панель проверяет стабильные версии Tailscale и TailscaleKeen. В системном мониторе для каждого доступного обновления показаны установленная и новая версии. Кнопка открывает просмотр изменений перед установкой. Если источник обновлений недоступен, монитор и проверка второго компонента продолжают работать.

**English.** After sign-in, the panel checks the stable releases of Tailscale and TailscaleKeen. The system monitor shows the installed and available versions for each update. Its button opens a review before installation. If one release source is unavailable, the monitor and the other component's check remain available.

## 1.3.1

**Русский.** В шапке осталось название TailscaleKeen. На телефоне адреса и действия клиентов помещаются на экране, а длинные имена устройств и подсетей переносятся. Улучшены навигация с клавиатуры, вход, диалоги и отображение панели при включённой в системе повышенной контрастности. Светлая и тёмная темы сохраняют оформление Keenetic / Netcraze.

**English.** The header now shows TailscaleKeen. On narrow screens, device addresses and actions fit within the page, and long names wrap. This release improves keyboard navigation, sign-in, dialogs and support for increased system contrast. The light and dark themes retain the Keenetic / Netcraze styling.

## 1.3.0

**Русский.** Веб-панель, CLI, обновлятор и управление маршрутами перенесены на Go. Новая установка работает без Python. При обновлении из 1.2.0 сохраняются учётная запись панели, привязка Tailscale, порт, заметки и правила доступа. Доступ из LAN, выход через XKeen и интеграция OpkgTun управляются из прежнего интерфейса на русском и английском.

**English.** The web UI, CLI, updater and router operations now use one native Go executable. A fresh installation runs without Python. Upgrading from 1.2.0 reuses the panel login, Tailscale identity, port, notes and access rules. The Russian and English interfaces retain LAN access controls, XKeen exit selection and OpkgTun management.

## 1.2.0

**Русский.** Веб-сервер панели перенесён на Go. Добавлен переключатель русского и английского языка на странице входа и в панели. Существующие настройки, учётная запись и регистрация Tailscale используются при обновлении. Для отдельных операций с роутером по запросу запускаются существующие модули Python. Подробные инструкции доступны на обоих языках.

**English.** The panel now runs a Go web server. Switch between English and Russian on the sign-in screen or inside the panel. Upgrading reuses your account, configuration and Tailscale registration. Router administration helpers use Entware Python on demand. Both languages have a full installation, configuration and removal guide.

## 1.1.10

- Установщик и обновление панели исправляют две распознанные версии старой интеграции KGTS: метаданные политики читаются через локальную CLI без зависимости от закрытого RCI; `restart` останавливает прежний процесс перед запуском нового.
- Перед миграцией проверяются версии скриптов и текущая политика. Сохраняются отдельные копии, возможен откат и восстановление прерванной операции. Неизвестные или изменённые администратором скрипты автоматически не переписываются. Исправленный скрипт работает самостоятельно, без импорта панели.
- До создания первого аккаунта проверка прав использует файл состояния первоначальной настройки. Отсутствие ещё не созданного файла пароля больше не вызывает ложное предупреждение о правах доступа.

## 1.1.9

- Установщик регистрирует Tailscale как подключение OpkgTun в KeeneticOS, в том числе при установке панели поверх совместимого клиента. Уже настроенные подключения сохраняются.
- В разделе «Подключение Keenetic» появились проверка текущего состояния и кнопка создания отсутствующего подключения. Если работающий Tailscale уже использует этот туннель, панель предупреждает о коротком перерыве, затем проверяет восстановление клиента.
- При наличии основного WAN с более высоким приоритетом новое подключение появляется в «Приоритетах подключений» с минимальным приоритетом 1.

## 1.1.8

- Окно обновления показывает результат после перезапуска панели и до повторного входа. При успехе видна установленная версия, при откате или ошибке — итог операции. Сообщение можно закрыть после прочтения.

## 1.1.7

- При прерывании изменения доступа LAN панель восстанавливает последнюю сохранённую политику. Исправлена проверка маршрутов к одному IPv4-адресу (`/32`).
- При совместной работе сегментов LAN и Exit Node ограничения устройств проверяются перед общими правилами пересылки. Интеграция проверяет таблицу правил один раз для каждого семейства адресов и записывает файл состояния при изменениях.
- Редактор предупреждает о несохранённом выборе при обновлении страницы. Если администратор уже изменил правила в другой вкладке, панель предлагает перечитать их перед сохранением.
- При восстановлении настроек клиента панель проверяет совместимость с действующими правилами LAN. Ошибка фоновой проверки одного компонента больше не прерывает восстановление остальных.
- При обновлении панели проверяется адрес, на котором она действительно слушает. После успешного обновления браузер загружает новый интерфейс. Установщик клиента распаковывает и проверяет исполняемые файлы частями, что уменьшает расход памяти.
- При повреждении файла учётной записи панель сохраняет его для восстановления администратором. При входе в другую сеть панель проверяет, какой сервер управления использует клиент.

## 1.1.6

- Выбирайте один или несколько сегментов Keenetic по имени и IPv4-подсети. Список устройств показывает клиентов выбранных сегментов.
- Можно разрешить доступ всему выбранному сегменту или указать отдельные подсети для каждого устройства. Существующие правила продолжают работать после обновления панели.

## 1.1.5

- Настройка перенесена в отдельный раздел «Доступ устройств». Основной экран показывает устройство и его подсети.
- Выбор из Keenetic открывается в отдельном окне с поиском по имени, IP или MAC. Сетевые поля собраны в дополнительных настройках.

## 1.1.4

- Настройки доступа показывают отдельный список разрешённых подсетей для каждого устройства. Устройство можно выбрать из списка клиентов LAN или добавить по IPv4 и MAC.
- Правила 1.1.3 открываются в редакторе с прежним доступом к каждой разрешённой подсети.

## 1.1.3

- В разделе «Подсети и DNS» добавлены правила доступа к удалённым IPv4-подсетям для отдельных устройств или всего LAN-сегмента.

## 1.1.2

- В списке клиентов IPv6 показан второй строкой под IPv4 меньшим приглушённым шрифтом, по образцу Keenetic.
- У каждого адреса своя кнопка копирования. Клиенты с единственным IPv4 или IPv6 показываются без пустой строки.
- В инструкции пояснено отличие штатного индикатора OpkgTun от состояния клиента Tailscale.

## 1.1.1

- Раздел «Устройства» переименован в «Клиенты»; у группы «Локальная сеть» значок Wi-Fi по образцу Keenetic.
- Рядом с отображаемым IP добавлена компактная кнопка копирования. Поддерживаются IPv4/IPv6, клавиатура и обычный HTTP без Clipboard API.
- MAC-адреса удалённых клиентов не выводятся: Tailscale не передаёт их в статусе узлов. Локальные LAN MAC не подставляются вместо них.

## 1.1.0

- Диагностика состояния компонентов, прав доступа и ресурсов; скачиваемый отчёт по строгому списку полей без адресов, имён, сервера, заметок, журналов и ключей.
- Проверка туннеля WireGuard через TSMP для известных узлов сети.
- Анонимные сессии больше не вытесняют авторизованного администратора; устаревшие адреса не накапливаются в ограничителе попыток входа.
- Отмена и истечение предварительного просмотра удаляют ключ регистрации из ожидающего действия; число планов ограничено, записи сериализованы.
- Настройки повторно проверяются после получения блокировки непосредственно перед выполнением операции.
- Ошибки записи/очистки заданий и отказ запуска потока освобождают блокировку следующих операций.
- Закрытые права журнала устанавливаются с момента создания; запись и ротация журнала сериализованы.
- Условная загрузка статики ETag/304; API остаётся no-store. Ограничено ожидание ответа браузером и устранены повторные параллельные входы при истечении сессии.


## 1.0.2

- Вверху раздела «Клиент и панель» постоянно видны две отдельные кнопки: «Обновить WebUI TailscaleKeen» и «Обновить клиент Tailscale».
- Каждая кнопка проверяет свой компонент и показывает подтверждение перед установкой; скрытых кнопок обновления больше нет.
- Проверка актуальности клиента учитывает версию CLI, файл daemon и версию работающего daemon.

## 1.0.1

- Проверка свободного места до замены панели и установки клиента: 64 МБ для панели, 240 МБ для нового клиента.
- При проверке установленного клиента учитываются версии обоих файлов: `tailscale` и `tailscaled`. Несовпадающая пара восстанавливается проверенным обновлением.
- В установщике и самообновлении учитывается реальный путь `/opt`, в том числе размещение на символической ссылке.
- Дополнительные проверки, что при нехватке места установка останавливается до загрузки бинарного архива и записи кода.

## 1.0.0

Первый публичный выпуск TailscaleKeen для Entware ARM64.

- Подключение Tailscale/Headscale, устройства, Exit node, маршруты, DNS и OpkgTun.
- Для чистых установок: выбор свободного TUN, собственная интеграция NDM/firewall с проверкой конфликтов и защитой штатной LAN. Существующие обработчики сохраняются.
- Выбор выхода собственного Exit node через WAN/политику VPN/совместимый XKeen.
- Русский интерфейс с двумя темами, карточками устройств, заметками и трафиком КБ/МБ/ГБ.
- Независимый аккаунт первого входа; сброс логина и пароля через SSH, проверка нового порта.
- Установка и полное локальное удаление одной командой.
- Обновление панели из фиксированного GitHub Releases с SHA256, манифестом, проверкой запуска и откатом.
- Официальный стабильный Tailscale ARM64 обновляется отдельно, с сохранением идентичности.
- Ограничение истории заданий и правильная сортировка по времени.
- Атомарная запись JSON с закрытыми правами с момента создания временного файла.
- В публичный дистрибутив включаются только разрешённые файлы; примеры и тесты используют вымышленные настройки.
