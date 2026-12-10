# Установка сервера / Server installation

Ручная установка и автозапуск сервера Universal Socket Clipboard на OpenWRT, Linux и Windows.

Manual installation and autostart of the Universal Socket Clipboard server on OpenWRT, Linux, and Windows.

---

## Русский

### Обзор

Сервер доступен в трёх вариантах бинарников:

- **OpenWRT (ARM64)** — `clipboard-server-openwrt` — для роутеров
- **Linux (x64)** — `clipboard-server-linux` — для серверов, NAS, обычного Linux
- **Windows (x64)** — `clipboard-server-windows.exe` — для Windows-серверов и рабочих станций

Параметр запуска: `-addr` — адрес и порт HTTPS (по умолчанию `:9090`). Эндпоинты: `/ws` (WebSocket), `/health` (JSON), `/` (веб-страница статуса).

---

### Защищённое подключение

Сервер использует TLS 1.3. Для доступа к буферу клиент предъявляет сертификат своего устройства и проверяет сертификат и адрес сервера. Страницы `/` и `/health` доступны по HTTPS без профиля и содержат только статистику. Сервер и подключённые устройства видят текст буфера. Держите порт в локальной сети.

При первой установке создайте удостоверение сервера для IP или DNS-имени, по которому к нему будут подключаться. Если сервер уже настроен, используйте его существующий TLS-каталог.

```sh
/tmp/clipboard-server -tls-dir /etc/clipboard-server -init-tls 192.168.1.1
```

Для графического клиента обновите работающий сервер до сборки с поддержкой `-invite`. На сервере выпустите приглашение с отдельным именем для каждого устройства. Укажите порт работающей службы.

```sh
/tmp/clipboard-server -tls-dir /etc/clipboard-server -addr :9090 -invite windows
```

Передайте строку `clip1.…` приватно. Она действует 10 минут и даёт право зарегистрировать одно устройство. Вставьте её в поле «Одноразовое приглашение с сервера» и нажмите «Привязать». Клиент получит адрес и сертификат сервера из приглашения, создаст ключ на устройстве и отправит серверу публичный сертификат. После успешной привязки начнётся синхронизация.

Для CLI или ручного импорта можно выпустить файл командой `/tmp/clipboard-server -tls-dir /etc/clipboard-server -pair /tmp/mac.clipprofile`. Перенесите его на нужное устройство через SSH/SCP или USB. В окне «Настройки» укажите адрес и выберите «Импорт профиля…». Для CLI подойдёт `clipboard-client -server 192.168.1.1:9090 -profile ./mac.clipprofile`. В этом файле есть закрытый ключ устройства. После импорта удалите лишние копии. Закрытый ключ сервера `server.pem` храните в каталоге сервера.

Чтобы отозвать доступ Mac, удалите его **публичный** сертификат `devices/mac.crt` из каталога сервера. Новые подключения сразу будут отклонены. Для немедленного отключения уже открытого соединения перезапустите сервер. Сертификаты действуют пять лет. Для смены адреса в сертификате или обновления удостоверения сервера создайте новый TLS-каталог и заново выдайте профили.

При переходе с предыдущей версии остановите старый сервер и обновите все клиенты. Сохранённые адреса `ws://` клиент автоматически открывает по `wss://`. Для Linux-сервера используйте тот же постоянный каталог во всех командах, в том числе в systemd. На Windows можно использовать `-tls-dir "$env:LOCALAPPDATA\OpenWRTClipboard\server"` в PowerShell, а в задаче автозапуска укажите полный путь. Доступ к каталогу с ключом сервера и папке выдачи профилей должен быть только у учётной записи администратора или службы. В Windows проверьте унаследованные права этих папок.

---

### OpenWRT (роутер)

1. Соберите или скачайте бинарник `clipboard-server-openwrt`.
2. Загрузите на роутер и запустите:

```bash
# Сборка
make server-openwrt

# Загрузка (замените IP и пользователя при необходимости)
scp bin/clipboard-server-openwrt root@192.168.1.1:/tmp/clipboard-server
ssh root@192.168.1.1 "chmod +x /tmp/clipboard-server"

# Сначала выполните -init-tls и -pair из раздела выше.
# Запуск вручную (в фоне)
ssh root@192.168.1.1 "nohup /tmp/clipboard-server -tls-dir /etc/clipboard-server -addr :9090 > /tmp/clipboard-server.log 2>&1 &"
```

Либо используйте скрипт развёртывания: `./deploy.sh` (см. README).

**Полезные команды на роутере:**

```bash
# Логи
tail -f /tmp/clipboard-server.log

# Остановка
killall clipboard-server

# Проверка
curl --cacert /etc/clipboard-server/server.crt https://192.168.1.1:9090/health
```

---

### Linux (x64) — systemd

Подходит для постоянной работы сервера на Linux (VPS, NAS, домашний сервер).

#### 1. Копирование бинарника

```bash
sudo cp clipboard-server-linux /usr/local/bin/clipboard-server
sudo chmod +x /usr/local/bin/clipboard-server
```

#### 2. Создание systemd unit

Создайте файл `/etc/systemd/system/clipboard-server.service`:

```ini
[Unit]
Description=Universal Socket Clipboard Server
After=network.target

[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/clipboard-server -tls-dir /etc/clipboard-server -addr :9090
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

При необходимости замените `User=root` на отдельного пользователя (например `User=clipboard`); тогда убедитесь, что порт 9090 не занят и при необходимости измените порт в `-addr`.

#### 3. Включение и запуск

```bash
sudo systemctl daemon-reload
sudo systemctl enable clipboard-server
sudo systemctl start clipboard-server
```

#### Управление сервисом

```bash
# Статус
sudo systemctl status clipboard-server

# Остановка
sudo systemctl stop clipboard-server

# Запуск
sudo systemctl start clipboard-server

# Перезапуск
sudo systemctl restart clipboard-server

# Логи
journalctl -u clipboard-server -f

# Отключить автозапуск
sudo systemctl disable clipboard-server
```

#### Смена порта

Отредактируйте unit или создайте override:

```bash
sudo systemctl edit clipboard-server
```

Добавьте/измените в секции `[Service]`:

```ini
[Service]
ExecStart=
ExecStart=/usr/local/bin/clipboard-server -tls-dir /etc/clipboard-server -addr :8080
```

Затем:

```bash
sudo systemctl daemon-reload
sudo systemctl restart clipboard-server
```

---

### Windows (x64)

1. Скопируйте `clipboard-server-windows.exe` на целевую машину (например в `C:\Program Files\clipboard-server\`).
2. Запуск вручную (PowerShell):

```powershell
cd "C:\Program Files\clipboard-server"
.\clipboard-server-windows.exe -tls-dir "$env:LOCALAPPDATA\OpenWRTClipboard\server" -addr :9090
```

Для постоянной работы можно создать задачу в Планировщике заданий (аналогично клиенту в INSTALL_RU.md / INSTALL_EN.md): триггер «При запуске» или «При входе в систему», действие — запуск того же бинарника с полным путём к TLS-каталогу в аргументах.

---

### Эндпоинты сервера

- **`/ws`** — WebSocket для клиентов буфера обмена.
- **`/health`** — JSON с полями `status`, `clients`, `version` (для мониторинга).
- **`/`** — веб-страница со статусом и количеством клиентов.

---

## English

### Overview

The server is provided as three binaries:

- **OpenWRT (ARM64)** — `clipboard-server-openwrt` — for routers
- **Linux (x64)** — `clipboard-server-linux` — for servers, NAS, desktop Linux
- **Windows (x64)** — `clipboard-server-windows.exe` — for Windows servers and workstations

Launch option: `-addr` — HTTPS address and port (default `:9090`). Endpoints: `/ws` (WebSocket), `/health` (JSON), `/` (status page).

---

### Secure connections

The server uses TLS 1.3. Clipboard clients verify the server certificate and hostname and present an enrolled device certificate. The HTTPS status endpoints expose only statistics and do not require a device profile. The server and paired endpoints can read clipboard text. Keep the port on the LAN.

On first installation, initialize the server identity for the IP or DNS hostname clients will use. For an existing installation, use its existing TLS directory.

```sh
/tmp/clipboard-server -tls-dir /etc/clipboard-server -init-tls 192.168.1.1
```

To enroll a desktop client, upgrade the running server to a build with invitation support. On the server, use its listening port and a unique device name.

```sh
/tmp/clipboard-server -tls-dir /etc/clipboard-server -addr :9090 -invite windows
```

Send the `clip1.…` line privately. It allows one device to enroll within ten minutes. Paste it into the invitation field in Settings and select **Привязать**. The invitation supplies the address and server certificate. The client generates its private key locally and registers its public certificate. Synchronization starts after enrollment.

For the CLI or manual import, run `/tmp/clipboard-server -tls-dir /etc/clipboard-server -pair /tmp/mac.clipprofile`. Transfer the file privately over SSH/SCP or USB. Enter the server address in Settings and select **Импорт профиля…**, or run `clipboard-client -server 192.168.1.1:9090 -profile ./mac.clipprofile`. These files contain private device keys. Remove spare copies after importing. Keep `server.pem` private on the server.

To revoke the Mac, remove its public certificate `devices/mac.crt` from the TLS directory. New connections are denied immediately. Restart the server to disconnect existing sessions immediately. Certificates last five years. To rotate the server identity or change its certified hostname, initialize a new directory and reissue profiles.

When upgrading, stop the old server and upgrade all clients. Saved `ws://` addresses automatically use `wss://`. On Linux, specify the same persistent TLS directory in setup commands and in systemd. On Windows, for example, use `-tls-dir "$env:LOCALAPPDATA\OpenWRTClipboard\server"` in PowerShell and the expanded absolute path in the scheduled task. Restrict access to the server key directory and profile export folder to the server administrator or service account. On Windows check the inherited permissions of these folders.

---

### OpenWRT (router)

1. Build or download `clipboard-server-openwrt`.
2. Upload and run on the router:

```bash
# Build
make server-openwrt

# Upload (change IP and user if needed)
scp bin/clipboard-server-openwrt root@192.168.1.1:/tmp/clipboard-server
ssh root@192.168.1.1 "chmod +x /tmp/clipboard-server"

# Run -init-tls and -pair as described above, then start the server.
ssh root@192.168.1.1 "nohup /tmp/clipboard-server -tls-dir /etc/clipboard-server -addr :9090 > /tmp/clipboard-server.log 2>&1 &"
```

Or use the deploy script: `./deploy.sh` (see README).

**Useful commands on the router:**

```bash
# Logs
tail -f /tmp/clipboard-server.log

# Stop
killall clipboard-server

# Check
curl --cacert /etc/clipboard-server/server.crt https://192.168.1.1:9090/health
```

---

### Linux (x64) — systemd

Suitable for running the server permanently on Linux (VPS, NAS, home server).

#### 1. Copy the binary

```bash
sudo cp clipboard-server-linux /usr/local/bin/clipboard-server
sudo chmod +x /usr/local/bin/clipboard-server
```

#### 2. Create systemd unit

Create `/etc/systemd/system/clipboard-server.service`:

```ini
[Unit]
Description=Universal Socket Clipboard Server
After=network.target

[Service]
Type=simple
User=root
ExecStart=/usr/local/bin/clipboard-server -tls-dir /etc/clipboard-server -addr :9090
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

You can change `User=root` to a dedicated user (e.g. `User=clipboard`) if desired; ensure port 9090 is free or adjust `-addr` accordingly.

#### 3. Enable and start

```bash
sudo systemctl daemon-reload
sudo systemctl enable clipboard-server
sudo systemctl start clipboard-server
```

#### Service management

```bash
# Status
sudo systemctl status clipboard-server

# Stop
sudo systemctl stop clipboard-server

# Start
sudo systemctl start clipboard-server

# Restart
sudo systemctl restart clipboard-server

# Logs
journalctl -u clipboard-server -f

# Disable autostart
sudo systemctl disable clipboard-server
```

#### Changing the port

Edit the unit or create an override:

```bash
sudo systemctl edit clipboard-server
```

Add or change in the `[Service]` section:

```ini
[Service]
ExecStart=
ExecStart=/usr/local/bin/clipboard-server -tls-dir /etc/clipboard-server -addr :8080
```

Then:

```bash
sudo systemctl daemon-reload
sudo systemctl restart clipboard-server
```

---

### Windows (x64)

1. Copy `clipboard-server-windows.exe` to the target machine (e.g. `C:\Program Files\clipboard-server\`).
2. Run manually (PowerShell):

```powershell
cd "C:\Program Files\clipboard-server"
.\clipboard-server-windows.exe -tls-dir "$env:LOCALAPPDATA\OpenWRTClipboard\server" -addr :9090
```

For running at startup, create a scheduled task (similar to the client in INSTALL_RU.md / INSTALL_EN.md): trigger “At startup” or “At log on”, action — run the same binary with the absolute TLS directory path in its arguments.

---

### Server endpoints

- **`/ws`** — WebSocket for clipboard clients.
- **`/health`** — JSON with `status`, `clients`, `version` (for monitoring).
- **`/`** — Web status page with client count.
