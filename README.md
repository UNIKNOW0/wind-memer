# wind-memer

### [⬇ Скачать последнюю версию](https://github.com/UNIKNOW0/wind-memer/releases/latest)

Windows 11, x64. Установщик: `memer-setup.exe` (без прав администратора).

---

Быстрый менеджер личной библиотеки мемов для Windows 11: теги, оценки,
полнотекстовый поиск по названиям и тегам, masonry-сетка, полноэкранный
просмотрщик и копирование файлов в буфер обмена одной клавишей — для Discord и
Telegram.

## Возможности

* **Поиск.** Обычные слова ищут и по названию файла, и по тегам, `#тег` — только
  по тегам. Поддерживаются `OR`, `-слово` (исключить), `is:unsorted`, фразы в
  кавычках. Строка поиска всегда под рукой: приложение сразу пишет в неё.
* **Теги и рейтинг.** Панель тегов с количеством файлов (клик добавляет `#тег` в
  поиск, ПКМ — переименовать/удалить). Оценка 1–10 цифрами, есть автопереход к
  следующему медиа. Редактор по `F2` или ПКМ: имя, имя на диске, рейтинг, теги
  с автодополнением.
* **Копирование для чатов.** `Ctrl+C` или `Пробел` кладёт сам файл в буфер
  обмена (`CF_HDROP`) и сразу прячет приложение в трей — остаётся вставить его
  в Discord или Telegram.
* **Просмотр.** `Enter` открывает просмотрщик: картинки, GIF/WebP/AVIF,
  mp4/webm/mkv/mov, аудио. MOV на лету пересобирается в MP4, а кодеки, которые
  не тянет WebView2 (например HEVC без расширения Windows), играет нативный
  GStreamer-плеер. Громкость по умолчанию — 50%.
* **Внешний вид.** Квадратные углы, 9 тем Open Color + свои цвета, любой
  системный шрифт (по умолчанию встроенный Unbounded), прозрачная размытая
  верхняя панель, плавные анимации.
* **Сетка.** Masonry с сохранением пропорций медиа, виртуализация (в DOM только
  видимые карточки), бесконечная прокрутка, количество медиа в ширину 1–32.
  Выбранная карточка увеличивается, видео и гифки на ней проигрываются.
* **Трей и хоткей.** `Ctrl+Alt+M` показывает/прячет окно из любого места
  (бинду меняется в настройках). Окно без рамки. При скрытии в трей WebView2
  переводится в режим низкого потребления памяти.
* **Свои папки.** Медиа можно держать в нескольких папках: добавить/удалить
  папку, пересканировать. Изменения на диске подхватываются на лету.

## Как это работает

1. Приложение следит за папкой `%USERPROFILE%\Pictures\memes` (по умолчанию;
   свои папки добавляются кнопкой с папкой в верхней панели) и индексирует
   файлы в SQLite с полнотекстовым поиском (FTS5).
2. Превью генерируются лениво: видео — через `ffmpeg`, картинки — нативными
   Go-декодерами, и кэшируются в `%LOCALAPPDATA%\memer\thumbs`.
3. Интерфейс — окно WebView2 (Wails): Go-бэкенд плюс HTML/CSS/JS, всё встроено
   в один exe. Файлы и превью отдаются встроенным обработчиком, без сетевых
   портов.
4. Копирование (`Ctrl+C` / `Пробел`) кладёт путь файла в буфер в формате
   `CF_HDROP` и скрывает окно в трей.
5. Всё хранится локально: база и лог — `%LOCALAPPDATA%\memer`, настройки —
   `%APPDATA%\memer\config.toml`, кэш MOV→MP4 — `%LOCALAPPDATA%\memer\remux`.

### Горячие клавиши

| Клавиши | Действие |
|---|---|
| `Ctrl+C` или `Пробел` | Скопировать медиа и скрыть приложение (работает и на русской раскладке) |
| `Стрелки`, `Home`, `End` | Перемещение по медиа |
| `Enter` | Открыть просмотрщик; в просмотрщике `Enter`/`Esc` — закрыть, `←`/`→` — соседние файлы |
| `1`–`9`, `0` | Оценка 1–9 или 10 |
| `ПКМ` или `F2` | Редактор: имя, имя на диске, рейтинг, теги |
| `/` | Выделить строку поиска |
| `Ctrl+F` | Перейти к строке поиска |
| `Ctrl+B` или `F9` | Панель тегов |
| `F5` | Пересканировать папки |
| `Esc` | Закрыть окно/панель; иначе скрыть в трей |
| `Ctrl+Alt+M` | Показать/скрыть окно (бинду меняется в настройках) |

Поиск ищет и по тегам, и по названию файлов.

## Установка

1. Скачайте `memer-setup.exe` из
   [последнего релиза](https://github.com/UNIKNOW0/wind-memer/releases/latest).
2. Запустите установщик. Установка персональная (в `%LOCALAPPDATA%\Programs\memer`),
   права администратора не нужны. Внутри уже есть `ffmpeg`/`ffprobe` и
   GStreamer-плагины для нативного видеоплеера; WebView2 входит в Windows 11.
3. Запустите **memer** из меню «Пуск» или с ярлыка на рабочем столе.
4. Положите медиа в `%USERPROFILE%\Pictures\memes` или добавьте свои папки
   кнопкой с папкой в верхней панели.

## Для разработчиков

Нужны: Go 1.26+, cgo, MSYS2 UCRT64 (`C:\msys64`) с gcc, pkg-config, GStreamer,
ffmpeg/ffprobe, SQLite. Подробности и спецификация — в [AGENT.md](AGENT.md),
план и статусы — в [PLAN.md](PLAN.md).

```powershell
. .\scripts\env.ps1         # PATH, PKG_CONFIG_PATH, CC, GOROOT, GStreamer
.\scripts\build.ps1         # -> bin\memer.exe (Wails + WebView2, без консоли)
.\scripts\package.ps1       # -> dist\ (exe, GStreamer-фолбэк, ffmpeg, DLL)
.\scripts\installer.ps1     # -> installer-out\memer-setup.exe (Inno Setup 6)

go test -tags sqlite_fts5 ./...
go vet  -tags sqlite_fts5 ./...

# после изменения методов Api в api.go — перегенерировать JS-биндинги
wails3 generate bindings -b -noevents -d frontend/bindings .
```

Структура:

```
main.go, api.go, assets.go  Wails-приложение: окно, трей, хоткей, Api, ассеты
frontend/                   index.html, style.css, app.js, themes.js, шрифт, иконки
internal/backend            общий старт: лог, конфиг, БД, скан, watcher, руты
internal/config             config.toml (work_dirs, тема, шрифт, колонки, хоткей)
internal/db                 SQLite: files, tags, file_tags, FTS5; поиск (search.go)
internal/hash, probe        быстрый хэш (xxh3), метаданные через ffprobe
internal/syncer             fsnotify watcher, скан папок, руты
internal/thumbs             превью: Go-декодеры, ffmpeg для видео
internal/layout             математика masonry (без cgo)
internal/clipboard          Win32 CF_HDROP (cgo)
internal/nativeplayer       GStreamer: playbin + d3d11videosink в дочернем HWND
internal/webviewmem         WebView2: MemoryUsageTargetLevel Low/Normal
internal/systemtheme        светло/тёмная тема Windows
internal/sysfonts           список установленных шрифтов (GDI)
internal/executil           запуск ffmpeg/ffprobe без консольного окна
internal/winmsg             Win32 message box для фатальных ошибок старта
internal/ui, player, tray, cmd/memer   старый GTK4-фолбэк (только для дева)
```

Дев-хелперы (переменные окружения): `MEMER_UI_HASH` (`#tags`, `#roots`,
`#settings`, `#exit`, `#edit`, `#editsuggest`, `#viewer`), `MEMER_CDP_PORT`
(порт отладки WebView2 для CDP), `MEMER_TEST_HIDE_MS`/`MEMER_TEST_SHOW_MS`,
`MEMER_DEBUG=1`, `MEMER_DATA_DIR`/`MEMER_CACHE_DIR`/`MEMER_CONFIG_DIR`.

Известные ограничения: прогон на 20 000 файлов не делался; `.webp` в этой
сборке классифицируется как статичная картинка (превью-анимация только у GIF);
старый GTK-фолбэк не входит в установщик.
