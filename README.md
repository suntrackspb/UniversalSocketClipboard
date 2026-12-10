# Universal Socket Clipboard

---

## Русский

Universal Socket Clipboard — это централизованный буфер обмена для локальной сети с простым WebSocket‑сервером, который можно запустить на роутере OpenWRT, обычном Linux/Windows сервере или NAS.

### Возможности

- Автоматическая синхронизация буфера обмена между устройствами
- Поддержка Windows, Linux, macOS
- WebSocket для real-time коммуникации
- Минимальное потребление ресурсов на роутере

### Установка

**Сервер:** Подробная установка и systemd-юнит — [INSTALL_SERVER.md](INSTALL_SERVER.md).

- OpenWRT (роутер): `./build.sh` и `./deploy.sh`, либо ручная загрузка (см. INSTALL_SERVER.md).
- Linux / Windows: соберите `make server-linux` или `make server-windows`, скопируйте бинарник и запустите `-addr :9090`; на Linux можно настроить systemd (пример юнита в INSTALL_SERVER.md).

**Защита буфера.** Обмен идёт по TLS 1.3 с проверкой сертификатов устройств. Для привязки выпустите одноразовое приглашение на сервере и вставьте его в настройки устройства. Можно также импортировать существующий `.clipprofile`. Для CLI используйте `-profile ПУТЬ`. [Настройка и выдача профилей](INSTALL_SERVER.md#защищённое-подключение)

**Клиент с меню для macOS и Windows.** Соберите приложение командой `make desktop-macos` на Mac или `make desktop-windows` для Windows x64. В каталоге `bin` появится `OpenWRT Clipboard.app` или `clipboard-desktop-windows.exe`. Переместите приложение в постоянную папку, откройте двойным щелчком и вставьте приглашение. При импорте профиля укажите IP и порт, например `192.168.1.1:9090`. Настройки, время последнего обмена, пауза и автозапуск доступны через значок буфера в строке меню или области уведомлений.

Если раньше вы настроили автозапуск CLI, остановите его и отключите прежнее задание перед переходом на графический клиент. Пауза останавливает обмен в обе стороны. После продолжения клиент начинает со следующего изменения буфера. При обычном переподключении приоритет у последнего текста, скопированного офлайн. Сервер подтверждает получение текста.

**Клиент командной строки:**

```bash
# С указанием адреса в параметрах
clipboard-client -server 192.168.1.1:9090

# Или без параметра — адрес берётся из конфиг-файла или значения по умолчанию
clipboard-client
```

Адрес сервера можно задать в конфиг-файле (см. [INSTALL_RU.md](INSTALL_RU.md)#конфигурационный-файл).

Подробнее: [INSTALL_RU.md](INSTALL_RU.md) — установка и автозапуск клиента.

### Сборка

```bash
# Все платформы
make all

# Или быстрая сборка
./build.sh
```

### Технологии

- Go 1.21+
- WebSocket (gorilla/websocket)
- atotto/clipboard

### Лицензия

MIT

---

## English

Universal Socket Clipboard is a centralized clipboard for your local network powered by a simple WebSocket server that can run on an OpenWRT router, a regular Linux/Windows server, or a NAS.

### Features

- Automatic clipboard sync across devices
- Windows, Linux, macOS support
- WebSocket for real-time communication
- Low resource usage on the router

### Installation

**Server:** Full installation and systemd unit — [INSTALL_SERVER.md](INSTALL_SERVER.md).

- OpenWRT: `./build.sh` and `./deploy.sh`, or manual setup (see INSTALL_SERVER.md).
- Linux / Windows: `make server-linux` or `make server-windows`, then copy and run with `-addr :9090`; on Linux you can use the systemd unit (example in INSTALL_SERVER.md).

**Clipboard security.** TLS 1.3 protects the connection. Each device verifies the server and presents its own certificate. Issue a single-use invitation on the server and paste it into device settings, or import an existing `.clipprofile`. The CLI accepts `-profile PATH`. [Setup and enrollment](INSTALL_SERVER.md#secure-connections)

**Menu bar and tray app for macOS and Windows.** Build with `make desktop-macos` on a Mac or `make desktop-windows` for Windows x64. Move the app from `bin` to a permanent folder, double-click it and paste the invitation into Settings. To import a profile file, enter the server IP and port, for example `192.168.1.1:9090`. The app shows connection status, last transfer time, pause, settings and launch at login. Stop any previous CLI instance and disable its startup task before switching. On resume, synchronization starts with the next change. On reconnect, the latest offline copy takes priority. The server acknowledges writes.

**Command-line client:**

```bash
# With server URL on the command line
clipboard-client -server 192.168.1.1:9090

# Or without — URL is read from config file or default
clipboard-client
```

You can put the server URL in a config file (see [INSTALL_EN.md](INSTALL_EN.md)#configuration-file).

See [INSTALL_EN.md](INSTALL_EN.md) for client installation and autostart.

### Build

```bash
# All platforms
make all

# Or quick build
./build.sh
```

### Tech stack

- Go 1.21+
- WebSocket (gorilla/websocket)
- atotto/clipboard

### License

MIT
