# Установка и автозапуск клиента

Инструкции по установке клиента как системного сервиса для автоматического запуска при включении/пробуждении системы.

## Графический клиент для macOS и Windows

Соберите приложение через `make desktop-macos` на Mac или `make desktop-windows` для Windows x64. В релизах с графическим клиентом приложения упакованы в отдельные архивы `clipboard-desktop-*.zip`. Распакуйте приложение в постоянную папку и откройте его. При первом запуске появятся настройки. Вставьте приглашение из команды сервера `-invite` и нажмите «Привязать». Для существующего файла `.clipprofile` укажите IP и порт, например `192.168.1.1:9090`, нажмите «Сохранить» и выберите «Импорт профиля…». После настройки клиент начнёт синхронизацию. Закрытие окна оставляет приложение в трее. Через значок можно снова открыть настройки, приостановить обмен или завершить приложение. [Выдача приглашений, профилей и отзыв доступа](INSTALL_SERVER.md#защищённое-подключение)

При переходе со старого клиента сначала остановите его и отключите созданный для него LaunchAgent или задание Windows.

## Конфигурационный файл

Адрес сервера можно не передавать в параметрах, а указать в файле конфигурации. Если при запуске не указан `-server`, клиент ищет файл конфига и при наличии считывает оттуда URL; иначе используется значение по умолчанию `wss://192.168.1.1:9090/ws`.

**Расположение файла конфига по ОС:**

| ОС      | Путь к файлу конфига |
|---------|------------------------|
| Linux   | `~/.config/clipboard-client/config` (или `$XDG_CONFIG_HOME/clipboard-client/config`) |
| macOS   | `~/Library/Application Support/clipboard-client/config` |
| Windows | `%APPDATA%\clipboard-client\config` (например `C:\Users\<user>\AppData\Roaming\clipboard-client\config`) |

**Формат файла** — одна строка с ключом `server=` (строки, начинающиеся с `#`, игнорируются):

```
# WebSocket-адрес сервера
server=192.168.1.1:9090
```

Параметр `-server` в командной строке имеет приоритет над конфигом.

## Linux — запуск при входе в графический сеанс

Для клиента, установленного в `/usr/local/bin/clipboard-client`, создайте файл `~/.config/autostart/clipboard-client.desktop` со следующим содержимым. Если задан `XDG_CONFIG_HOME`, используйте его каталог `autostart`. Клиент запустится при следующем входе с настройками дисплея своего сеанса. Адрес сервера читается из обычного конфига. Если была включена системная служба из следующего раздела, предварительно остановите её командой `sudo systemctl disable --now clipboard-client`.

```ini
[Desktop Entry]
Type=Application
Name=OpenWRT Clipboard
Exec=/usr/local/bin/clipboard-client
Terminal=false
```

## Linux (systemd)

### Автоматическая установка

```bash
sudo ./install-linux.sh
```

### Ручная установка

1. Скопировать бинарник:
```bash
sudo cp clipboard-client-linux /usr/local/bin/clipboard-client
sudo chmod +x /usr/local/bin/clipboard-client
```

2. Создать systemd unit файл `/etc/systemd/system/clipboard-client.service`:
```ini
[Unit]
Description=OpenWRT Clipboard Client
After=network.target

[Service]
Type=simple
User=YOUR_USERNAME
Environment="DISPLAY=:0"
Environment="XAUTHORITY=/home/YOUR_USERNAME/.Xauthority"
ExecStart=/usr/local/bin/clipboard-client -server wss://192.168.1.1:9090/ws
# Для отладки добавьте -debug:
# ExecStart=/usr/local/bin/clipboard-client -server wss://192.168.1.1:9090/ws -debug
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

3. Включить и запустить:
```bash
sudo systemctl daemon-reload
sudo systemctl enable clipboard-client
sudo systemctl start clipboard-client
```

### Управление сервисом

```bash
# Статус
sudo systemctl status clipboard-client

# Остановка
sudo systemctl stop clipboard-client

# Запуск
sudo systemctl start clipboard-client

# Перезапуск
sudo systemctl restart clipboard-client

# Просмотр логов
journalctl -u clipboard-client -f

# Отключить автозапуск
sudo systemctl disable clipboard-client
```

---

## macOS (LaunchAgent)

### Установка

1. Скопировать бинарник:
```bash
sudo cp clipboard-client-macos /usr/local/bin/clipboard-client
sudo chmod +x /usr/local/bin/clipboard-client
```

2. Создать LaunchAgent файл `~/Library/LaunchAgents/com.clipboard.client.plist`:
```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.clipboard.client</string>
    <key>ProgramArguments</key>
    <array>
        <string>/usr/local/bin/clipboard-client</string>
        <string>-server</string>
        <string>wss://192.168.1.1:9090/ws</string>
        <!-- Для отладки раскомментируйте следующую строку: -->
        <!-- <string>-debug</string> -->
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>/dev/null</string>
    <key>StandardErrorPath</key>
    <string>/dev/null</string>
</dict>
</plist>
```

3. Загрузить агент:
```bash
launchctl load ~/Library/LaunchAgents/com.clipboard.client.plist
```

### Управление

```bash
# Запустить
launchctl start com.clipboard.client

# Остановить
launchctl stop com.clipboard.client

# Перезагрузить конфигурацию
launchctl unload ~/Library/LaunchAgents/com.clipboard.client.plist
launchctl load ~/Library/LaunchAgents/com.clipboard.client.plist

# Проверить статус
launchctl list | grep clipboard

# Удалить автозапуск
launchctl unload ~/Library/LaunchAgents/com.clipboard.client.plist
rm ~/Library/LaunchAgents/com.clipboard.client.plist
```

---

## Windows (Task Scheduler)

### Установка

1. Скопировать `clipboard-client-windows.exe` в `C:\Program Files\clipboard-client\`

2. Создать задачу в Планировщике заданий:

**Через PowerShell (от имени администратора):**
```powershell
$action = New-ScheduledTaskAction -Execute "C:\Program Files\clipboard-client\clipboard-client-windows.exe" -Argument "-server wss://192.168.1.1:9090/ws"
$trigger = New-ScheduledTaskTrigger -AtLogOn
$principal = New-ScheduledTaskPrincipal -UserId $env:USERNAME -LogonType Interactive
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
Register-ScheduledTask -TaskName "ClipboardClient" -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Description "OpenWRT Clipboard Client"
```

**Или через GUI:**
1. Открыть Планировщик заданий (Task Scheduler)
2. Создать задачу (Create Task)
3. **General:**
   - Имя: `ClipboardClient`
   - Запуск: `Только когда пользователь вошел в систему` (Run only when user is logged on)
   - Отметить: `Запускать с наивысшими правами` (Run with highest privileges)
4. **Triggers:**
   - New → `При входе в систему` (At log on)
5. **Actions:**
   - New → Program: `C:\Program Files\clipboard-client\clipboard-client-windows.exe`
   - Arguments: `-server wss://192.168.1.1:9090/ws`
   - Для отладки: `-server wss://192.168.1.1:9090/ws -debug`
6. **Conditions:**
   - Снять галочку "Запускать задачу только при питании от электросети"
7. **Settings:**
   - Отметить "Запускать задачу как можно скорее после пропуска запланированного запуска"
   - Отметить "При сбое выполнения задачи перезапускать через: 1 минута"
   - Попытки перезапуска: 3

### Управление

```powershell
# Запустить задачу
Start-ScheduledTask -TaskName "ClipboardClient"

# Остановить задачу
Stop-ScheduledTask -TaskName "ClipboardClient"

# Проверить статус
Get-ScheduledTask -TaskName "ClipboardClient"

# Удалить задачу
Unregister-ScheduledTask -TaskName "ClipboardClient" -Confirm:$false
```

**Или через GUI:**
- Планировщик заданий → Библиотека планировщика заданий → ClipboardClient → Правая кнопка → Запустить/Остановить/Удалить

---

## Режим отладки

По умолчанию клиент работает тихо - не логирует ошибки подключения и реконнекты.

Для включения подробного логирования используйте флаг `-debug`:

```bash
clipboard-client -server wss://192.168.1.1:9090/ws -debug
```

**Без `-debug`:**
- Только важные сообщения (начало работы)
- Нет логов об ошибках подключения
- Нет логов о реконнектах
- Нет логов об ошибках отправки/получения

**С `-debug`:**
- Все логи включены
- Видны все попытки подключения
- Видны все ошибки и реконнекты
- Полезно для отладки проблем

---

## Настройка

### Изменение URL сервера

**Linux (systemd):**
```bash
sudo systemctl edit clipboard-client
```
Добавить:
```ini
[Service]
Environment="SERVER_URL=wss://192.168.1.1:9090/ws"
ExecStart=
ExecStart=/usr/local/bin/clipboard-client -server ${SERVER_URL}
```

**macOS:**
Отредактировать `~/Library/LaunchAgents/com.clipboard.client.plist` и изменить аргумент `-server`.

**Windows:**
Отредактировать задачу в Планировщике заданий и изменить аргументы.

---

## Проверка работы

После установки проверьте что клиент запущен:

**Linux:**
```bash
systemctl status clipboard-client
```

**macOS:**
```bash
launchctl list | grep clipboard
ps aux | grep clipboard-client
```

**Windows:**
```powershell
Get-Process | Where-Object {$_.ProcessName -like "*clipboard*"}
```

---

## Удаление

**Linux:**
```bash
sudo systemctl stop clipboard-client
sudo systemctl disable clipboard-client
sudo rm /etc/systemd/system/clipboard-client.service
sudo systemctl daemon-reload
sudo rm /usr/local/bin/clipboard-client
```

**macOS:**
```bash
launchctl unload ~/Library/LaunchAgents/com.clipboard.client.plist
rm ~/Library/LaunchAgents/com.clipboard.client.plist
sudo rm /usr/local/bin/clipboard-client
```

**Windows:**
```powershell
Unregister-ScheduledTask -TaskName "ClipboardClient" -Confirm:$false
Remove-Item "C:\Program Files\clipboard-client\" -Recurse -Force
```
