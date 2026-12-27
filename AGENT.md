# Memer for Windows 11 — Specification and technical requirements

A fast native manager for a personal meme library on Windows 11. Main input is the
keyboard. The app finds files fast by tags and names, plays media (including 4K
60 fps video and audio), edits metadata, and copies files to the clipboard for
Discord and Telegram.

This file is the Windows adaptation of `../linux/AGENT.md`. Sections §1–§14
mirror the Linux spec with Windows changes. Section §15 is a new feature that
the Linux build does not have. Section §16 covers logging.

---

## 1. Stack and key libraries

* **Language:** Go 1.26.7 or newer, cgo enabled. C compiler: MSYS2 UCRT64 gcc.
* **UI shell:** WebView2 (Microsoft Edge WebView2 Runtime, ships with Windows 11)
  through **Wails v3.1.0**, frameless window. The frontend is plain HTML/CSS/JS
  embedded into the exe (`//go:embed all:frontend`); no npm, no Vite, no dev
  server. JS bindings are generated with `wails3 generate bindings -b -noevents`.
* **Design:** square corners everywhere, flat 2-color themes (background and
  text), translucent blurred top strip; font Unbounded (bundled, SIL OFL) and
  Tabler Icons (bundled webfont, MIT).
* **Database:** SQLite 3 via `github.com/mattn/go-sqlite3` (cgo). Full text
  search is FTS5 with the `trigram` tokenizer. Build tag `sqlite_fts5` with the
  bundled amalgamation (needs SQLite 3.34 or newer for trigram).
* **DB mode:** strict WAL (`PRAGMA journal_mode = WAL; PRAGMA synchronous =
  NORMAL; PRAGMA foreign_keys = ON;`).
* **Video playback:** mp4/webm/mkv/mov play in the WebView2 `<video>` element.
  MOV is remuxed on the fly to a cached MP4 with the bundled ffmpeg (lossless
  stream copy, audio → AAC if needed, last resort H.264). Codecs WebView2
  cannot decode (HEVC without the Windows HEVC extension) fall back to a
  native GStreamer child-window player (`internal/nativeplayer`): playbin +
  `d3d11videosink` rendering into an HWND child window, no GTK. GStreamer 1.28
  from MSYS2, cgo.
* **Clipboard:** Win32 API `CF_HDROP` (user32 and kernel32), no external program.
* **Config:** file `config.toml` (`github.com/pelletier/go-toml/v2`).
* **FS watch:** `github.com/fsnotify/fsnotify` (ReadDirectoryChangesW on Windows).
* **Fast hash:** `github.com/zeebo/xxh3`.
* **Previews:** video through the bundled `ffmpeg.exe` (first frame, PNG, width
  up to 300 px); images through Go stdlib `image` + `golang.org/x/image/webp` +
  `github.com/gen2brain/avif`; audio has no preview.
* **Process type:** one `memer.exe`, Windows GUI subsystem
  (`-ldflags "-H=windowsgui"`). No console window. Logs go to a file (§16).
* **Tray and hotkey:** Wails `SystemTray` + `GlobalShortcut`. The old GTK4
  build (`internal/tray`, `internal/ui`, `cmd/memer`) stays in the tree as a
  developer fallback only and is not shipped.

## 2. System dependencies

**End user:** Windows 11 with the WebView2 runtime (built into Windows) and
`memer-setup.exe`. The installer contains the app (frontend embedded), the
GStreamer plugins for the native video fallback (`lib\gstreamer-1.0\`),
`gst-plugin-scanner.exe`, `ffmpeg.exe` and `ffprobe.exe`. No MSYS2, no GTK, no
separate ffmpeg install. Per-user install (`%LOCALAPPDATA%\Programs\memer`).

**Developer build (this machine):** MSYS2 UCRT64 at `C:\msys64` with gcc,
pkgconf, GStreamer, gst-plugins-base/good/bad/libav, dav1d, libavif, libwebp,
sqlite3, and Go (MSYS2 package). GTK4 is needed only to compile the old
fallback entry and its tests. `ffmpeg.exe` and `ffprobe.exe` for packaging
come from MSYS2. Build scripts: `scripts/env.ps1`, `scripts/build.ps1`,
`scripts/package.ps1`, `scripts/installer.ps1`. The exact package names and
commands are in `README.md`.

Runtime layout of the installed app (`dist/`):

```
memer.exe, memer.ico, ffmpeg.exe, ffprobe.exe, gst-plugin-scanner.exe, *.dll
lib\gstreamer-1.0\libgst*.dll      fallback playback plugin set
```

`memer.exe` points GStreamer and the plugin scanner at these folders on start
(`setupRuntimeEnv` in `internal/backend`), so no system variables are needed.
WebView2 and its loader come from Windows; the frontend files are embedded in
the exe. There is no Nix and no `flake.nix` in the Windows copy.

## 3. Data paths (Windows)

* **Database:** `%LOCALAPPDATA%\memer\memes.db`
* **Preview cache:** `%LOCALAPPDATA%\memer\thumbs\<hash>.png`
* **Remux cache:** `%LOCALAPPDATA%\memer\remux\<hash>.mp4` (MOV → MP4)
* **Config:** `%APPDATA%\memer\config.toml`
* **Log:** `%LOCALAPPDATA%\memer\memer.log`
* **Env overrides** for tests and portable mode: `MEMER_DATA_DIR`,
  `MEMER_CACHE_DIR`, `MEMER_CONFIG_DIR`.
* **Default media root:** `%USERPROFILE%\Pictures\memes`.

`config.toml`:

```toml
work_dirs = ["C:\\Users\\name\\Pictures\\memes"]  # media roots, see §15
auto_advance = true                               # focus moves to the next card after rating
hotkey = "Ctrl+Alt+M"                             # global show/hide hotkey, see §12.5
theme = "black-white"                             # Open Color preset id; empty = follow Windows theme
text_color = ""                                   # custom text color (#rrggbb), overrides the preset
bg_color = ""                                     # custom background color (#rrggbb)
font = "Unbounded"                                # UI font family; empty = Unbounded
columns = 5                                       # cards per row (slider 1..32)
rating_first = false                              # star toggle: rating is the first sort key
sort = 0                                          # 0 recently copied, 1 new, 2 name, 3 size
sort_reverse = false                              # true = reverse the secondary sort order
```

If `work_dirs` is missing or empty in the file, the app uses the default root
`%USERPROFILE%\Pictures\memes`. Missing or out-of-range UI values are
normalized on load (columns 1..32, sort 0..3, empty hotkey → default).

## 4. Data model (SQLite schema)

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS files (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    filepath TEXT UNIQUE NOT NULL,       -- real absolute path on disk (Windows path)
    filename TEXT NOT NULL DEFAULT '',   -- base name with extension
    file_hash TEXT UNIQUE NOT NULL,      -- fast content hash (§6)
    display_name TEXT,                   -- custom name for the UI (NULL → filename)
    media_type TEXT NOT NULL,            -- 'image', 'video', 'audio', 'animated_image'
    width INTEGER NOT NULL DEFAULT 0,    -- 0 for audio
    height INTEGER NOT NULL DEFAULT 0,   -- 0 for audio
    duration REAL NOT NULL DEFAULT 0,    -- seconds, video and audio
    file_size INTEGER NOT NULL DEFAULT 0,
    mtime INTEGER NOT NULL DEFAULT 0,
    rating INTEGER NOT NULL DEFAULT 0 CHECK(rating >= 0 AND rating <= 10),
    last_copied_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS tags (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT UNIQUE NOT NULL COLLATE NOCASE
);

CREATE TABLE IF NOT EXISTS file_tags (
    file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (file_id, tag_id)
);

CREATE TABLE IF NOT EXISTS app_state (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_files_hash ON files(file_hash);
CREATE INDEX IF NOT EXISTS idx_files_rating ON files(rating DESC);
CREATE INDEX IF NOT EXISTS idx_files_last_copied ON files(last_copied_at DESC);
CREATE INDEX IF NOT EXISTS idx_files_created ON files(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tags_name ON tags(name);

CREATE VIRTUAL TABLE IF NOT EXISTS memes_fts USING fts5(
    filename, display_name,
    content='files', content_rowid='id',
    tokenize="trigram"
);
```

FTS5 triggers (`files_ai`, `files_ad`, `files_au`) keep `memes_fts` in sync,
same as the Linux copy in `internal/db/db.go`.

**Rule for orphan tags:** when a tag loses its last file link, the tag stays in
the `tags` table. It is not deleted automatically.

## 5. Supported formats and previews

**Formats:**

* **Images:** `png`, `jpg`, `jpeg`, `gif`, `webp`, `avif`.
* **Animated images:** animated avif, animated webp, gif (animated PNG is not supported).
* **Video:** `mp4`, `mkv`, `webm`, `mov` (H.264, HEVC, AV1, VP9).
* **Audio:** `opus`, `mp3`, `ogg`.

**Preview rules:**

1. **Grid cards show a static preview.** For animated images and video the
   cache gets only the first still frame, as PNG, width up to 300 px. Only the
   selected card in the grid plays a muted looping video preview (video) or
   the animated media (animated image, GIF), see §11.
2. **Video:** `ffmpeg.exe` grabs the first frame. Deviation from Linux: on
   Windows there is no `ffmpegthumbnailer`. Command:
   `ffmpeg -y -v error -i <input> -frames:v 1 -vf "scale='min(300,iw)':-2" <out.png>`.
3. **Images:** native Go decoder, first frame, then a CatmullRom resize to
   300 px width or less. Small images are not upscaled. `ffmpeg` serves as the
   fallback when the native decoder fails, like the Linux build. Note: the
   probe classifies `.webp` as a static image; only GIF gets the
   `animated_image` type, so only GIF gets the animated grid preview.
4. **Audio:** no preview image.
5. **Lazy generation:** the window does not wait for the cache. Cards appear
   right away. Missing `<hash>.png` files are created in the background by a
   pool of 4 workers in display order. A ready preview is inserted into cards
   that are already visible. There is no full cache backfill at start.
6. **Child processes** (`ffmpeg`, `ffprobe`) must not open console windows:
   use `CREATE_NO_WINDOW` in `SysProcAttr`.

## 6. Sync and fast content hash

### 6.1 Fast content hash

`file_hash = XXH3(file_size + first 64 KB + last 64 KB)`.
A renamed or moved file keeps the hash. When the app sees a new path with an
existing `file_hash`, the row is updated (`UPDATE files SET filepath = ? WHERE
file_hash = ?`). Custom name, tags and rating stay.

Windows note: path comparison inside watched folders is case-insensitive. Always
store paths in the same form that `filepath.WalkDir` gives for the root.

### 6.2 Folder monitoring

1. **Live (`fsnotify`):**
   * `Create`: hash, preview, new row (an unsorted file, `is:unsorted`).
   * `Remove`: delete the row and the preview from the cache.
   * `Rename` / move: update the path by hash.
   * `Write` (file changed in place): refresh metadata; keep `display_name` and
     `rating`; old hash preview is removed, a new one is made.
   * New subfolders: add them to the watcher on the fly. Windows is not
     recursive, same as inotify. Moving a whole folder into a watched root must
     be picked up (verify in Phase 3).
2. **Full scan at start and on `F5`:** `filepath.WalkDir` compares the DB with
   disk. The fast path by mtime skips unchanged files without re-hashing.
3. **Root changes (§15):** adding a root indexes it; removing a root deletes the
   rows of files inside that root from the DB and deletes their previews from
   the cache. The watcher restarts with the new root list.

## 7. UI and layout

The window is frameless: the top strip is a drag area (double-click maximizes;
the Wails runtime handles the resize edges). Everything is square-cornered
(no border-radius), flat 2-color.

```text
┌────────────────────────────────────────────────────────────────────────┐
│ [🏷] [📁]        [        search, centered in window        ]  – ⚙ ✕   │
│                   [ sort drop-down  ▾ ] [★]                            │
├────────────────────────────────────────────────────────────────────────┤
│  [ card ]  [ card ]  [ card ]  [ audio ]  [ card ]  ...                │
│  [ card ]  [ card ]  [ card ]  [ card  ]  [ card ]                     │
└────────────────────────────────────────────────────────────────────────┘
```

### 7.1 Top strip

Transparent/blurred and darkened, stays over the scrolling media.

* Left: tag button (toggles the tag panel) and folder button (opens the roots
  overlay).
* Center, first row: search entry, full width, placeholder text centered in
  the window, with a line (border-bottom) under the text. It is focused on
  start and after every show from tray/hotkey (`shown` event + window focus):
  typing filters the list at once; arrow keys move the grid selection and
  `Enter` opens the viewer while the box is focused. `/` selects the search
  line for typing.
* Center, second row: sort as a text drop-down (`недавно скопированные`,
  `новые файлы`, `по имени`, `по размеру`) and the rating-first toggle `★` to
  its right. The menu slides down in 0.3 s. A second click on the current
  sort item reverses its order (`sort_reverse`); the arrow on the sort button
  flips and the current item is highlighted in the menu.
* Right, above all content: minimise `–`, settings gear, close `✕`.
* No bottom status bar. Scrollbars are hidden everywhere (wheel/keys scroll).

### 7.2 Themes and settings

Settings is an in-app centered overlay with two tabs on top: `Как пользоваться`
(left) and `Настройки` (right); switching fades the content with a 0.3 s
opacity ease-in-out transition. The help tab lists the key bindings (Ctrl+C /
Space copy + hide, arrows move, right-click edits tags/rating, `/` focuses
search, Enter viewer, etc.) and ends with "Поиск ищет и по тэгам, и по названию
файлов.".

Sections of the settings tab:

* **Цвета**: 9 Open Color presets in a 3x3 grid. Tiles are small (32 px), no
  text names: a rectangle split into 2 colors (background and text) plus a
  custom square checkbox on the left; a click applies at once. Presets: 4
  light (gray/blue/green/orange background color-0, text gray-9), 3 dark
  (gray-9/blue-9/violet-9 background, light text), 2 full black (`#000`+white,
  `#000`+yellow `#ffd43b`). Below: 2 custom color inputs (text and background),
  plain swatches; each swatch has a 1 px frame in the opposite color so it
  reads as a button and the background color stays visible.
* **Шрифт**: font picker with a list of all installed Windows fonts (GDI
  enumeration through `Api.Fonts()`), filtered while typing; default
  `Unbounded` (bundled).
* **Сетка**: custom square slider `Кол-во медиа в ширину` (cards per row,
  1–32, default 5); the visible grid re-renders at once on every step.
* **Бинд**: the hotkey field is a capture box: click it (it highlights), press
  the key combination and release the key — the pressed/released combo is
  saved (Wails accelerator names like `Ctrl+Alt+M`, physical keys via
  `KeyboardEvent.code`); `Esc` or a click outside cancels.
* **Поведение**: custom checkbox `Автопереход после оценки` (focus moves to
  the next card after rating).
* Checkboxes and the slider are custom square controls (no native inputs).
* Changing a color/theme animates for 0.3 s; opening and closing overlays
  animates for 0.3 s.
* The first start follows the Windows light/dark setting
  (`AppsUseLightTheme`). Settings are saved to `config.toml` right away
  (debounced 250 ms).

### 7.3 Masonry grid

* Cards per row come from the media size slider (`columns`), each column equal
  width, gap 16 px. Cards keep the ORIGINAL media aspect ratio (height =
  width × H/W, clamped 48–800 px). Audio cards are 96 px tall.
* Greedy balancing: a card goes into the shortest column.
* Order depends on the star toggle and the sort drop-down (`ListFiles` query,
  with `sortReverse` flipping the secondary key).
* Virtualization: only cards inside the viewport ±600 px get DOM nodes; pages
  of 50 files load on scroll (infinite scroll).
* Images are lazy-loaded through `/thumb/<hash>.png`; cards show the rating
  badge (`N ★`, 16 px font) bottom-right.
* The selected card has a 2 px outline and scales up 5% (0.1 s transition);
  selected video cards play a muted looping preview, selected animated images
  animate in place (§11).
* Cards that appear after a search/sort/reload fly in from 50 px below in
  0.1 s.

### 7.4 Audio cards

Fixed height 96 px, audio icon, custom name (or file name) in bold, duration.
No preview image.

### 7.5 Tag panel

Slides in from the left OVER the media, translucent darkened background. One
row per tag: name on the left, file count on the right. Click appends
`#tag ` to the search and closes the panel. Right-click: rename / delete
(in-app overlay dialogs). Toggle: button, `Ctrl+B` or `F9`. Empty state text
when there are no tags.

### 7.6 Media roots overlay (§15)

Opens from the folder button, in-app overlay (not a new window): list of
roots with `Удалить` per row, buttons `Добавить папку…` (native Windows
folder picker via the Wails dialog), `Перескан`, `Закрыть`. Changes are saved
to `config.toml` right away, then the app rescans and the grid reloads without
restart.

### 7.7 Exit dialog and tray

* Closing the window opens an in-app dialog: `Отмена` / `Свернуть` / `Закрыть`.
  `Свернуть` hides to tray, `Закрыть` quits.
* Tray icon (Wails `SystemTray`): menu `Показать` / `Скрыть` / `Выход`; a
  click on the icon shows the window.
* While hidden to tray the WebView2 goes on its Low memory target
  (`MemoryUsageTargetLevel`), and back to Normal when shown (R8). The watcher
  keeps running.

### 7.8 Filter window (new media)

The funnel button right of the folder button opens the filter overlay. There is
no title: the top row has only a centered `N / total` counter and the ✕ button
at the right. It walks `Api.FilterQueue`: files with rating 0, no tags and no
custom display name (new and not filtered yet), newest first. There are no
save/done buttons in the footer — only a hint line.

Layout: two independent columns. Left: `название` zone (top, compact) + media
preview (bottom, fills the rest). Right: `оценка` zone (top, compact — the
sector number, the word `Оценка` and the digits 1–10 in ONE line) + `тэги`
zone (bottom, fills the rest). Quiet grey sector numbers sit in the inner
corner of their zone; the active zone's number is bigger (30 px).

1. `название`: two fields in one row — `название для мемера` (display name)
   and `название файла` (real filename). When there is no custom name the
   display field is prefilled with the file name (same as the F2 dialog), so
   the text can be selected and overwritten at once. The checkbox `менять
   название и у файла` is ON by default: typing the display name mirrors
   `<display>.<original ext>` into the filename (the filename stays editable
   too). `Ctrl+R` toggles the checkbox; `↑`/`↓` move between the two name
   fields and select all their text. On save the backend renames the file; a
   taken name gets `1`, `2`, ... before the extension
   (`ApplyEditUnique`/`RenameOnDiskUnique`), shown in the note. The F2 dialog
   still refuses taken names.
2. `оценка`: digits 1–10; click, type `1`–`9`/`0`, or `←`/`→`; `Backspace`/
   `Delete` clears; clicking the selected digit clears it.
3. `тэги`: search/new-tag input. Typing asks `Api.SuggestTags`; `↑`/`↓` pick a
   suggestion, `Enter` attaches the picked tag or creates the typed one.
   The suggestion list scrolls with the keyboard, so the highlighted item is
   always visible (the F2 dialog's tag field does the same). Attached tags
   (draft of this window) are listed below in a smaller font; a click or
   Backspace on an empty input removes one.
4. media switching: `Tab` from the tags sector (sector 3) saves the current
   draft, loads the next queue item and lands in sector 1 with the whole name
   text selected. `Shift+Tab` from sector 1 saves and opens the previous item
   the same way. At the last/first item a note says there is no next/previous
   new media. Sector 4 (the media zone) can still be reached transiently; in
   it `←`/`→` also switch items.

`Esc` or ✕ saves the current media and closes. Every switch saves all changed
fields (display name, filename, rating, tags). In the main window `1`–`9`/`0`
rating keys do NOT fire while the search box is focused: digits there are part
of the search query.

Grid cards that appear after a search/sort/reload use the `card-in` animation:
50 px from below with an opacity fade, 0.24 s
`cubic-bezier(0.16, 1, 0.3, 1)`.

## 8. Search and filtering

* Space separates conditions, logic is AND.
* Plain words search `filename` and `display_name` AND tag names (no `#`
  needed; FTS5 substring for names, `LIKE` fallback for tokens shorter than
  3 chars, tag match by `LIKE`).
* `#token` searches tags only: `#cat #life`.
* `OR` (uppercase only) joins branches: `#cat OR #dog`.
* `-` excludes: `-#bayan`, `-screamer`.
* `is:unsorted` selects files with no tags and no custom name.
* Quoted phrases match exact substrings.
* **Tag autocomplete** lives in the edit dialog's `тэги` field: typing a prefix
  shows the top 10 matching tags with counts; `↓`/`↑` move, `Tab` or `Enter`
  insert. The search field itself has no popup; the tag panel appends `#tag `
  on click.

## 9. Rating and hotkeys

Rating is 0–10, 0 means no rating.

* `1`–`9` on a card set rating 1–9; `0` sets rating 10. The update is written to
  SQLite right away. Rating digits only work while the search box is NOT
  focused: digits typed in the search box are part of the query. In the filter
  window digits set the rating in its `оценка` sector. Modifier combos use
  physical key positions (`KeyC`, `KeyF`, `KeyB`, `Slash`), so Ctrl+C / Ctrl+F /
  Ctrl+B / `/` work on any keyboard layout.
* **No layout shift:** the card does not jump. The badge updates in place. The
  grid re-sorts only on next window show, `F5`, or search change.
* **Auto-advance:** after a rating key the focus moves to the next card (cycle).
  Toggle in settings, saved as `auto_advance` in `config.toml`.
* The `★` toggle next to the sort drop-down turns on rating-first sorting
  (`rating_first` in `config.toml`).

## 10. Edit dialog (`F2` and right-click)

In-app centered overlay with a slight dim and 0.3 s animation. Layout: static
preview on the left (first frame for video/animated, audio placeholder), form
on the right, buttons bottom center: `Отмена` (left) / `Сохранить` (right).

Fields:

1. **`имя` (display name):** empty means the file name is used.
2. **`имя на диске` (real filename):** changing it renames the file and updates
   `filepath` in the DB. An existing target is refused with the message shown in
   the dialog (`файл X уже существует`). A case-only rename goes through a
   temporary name (`.renaming`).
3. **Rating:** digits 1–10. The selected digit is filled with the text color
   (alpha 1, bold, 26 px instead of 18 px) and has a 2 px bottom border only;
   other digits alpha 0.75. Clicking the selected digit again clears the rating
   to 0.
4. **`тэги (через пробел)`:** space separated, autocomplete while typing;
   arrows/Tab/Enter pick a suggestion, a mouse click inserts too.

* `Enter` in a field saves; `Esc` or `Отмена` cancels.
* Save: rename on disk if the filename changed, then one SQLite transaction for
  display name, rating, tags and path; the dialog closes and the card updates.
  Errors keep the dialog open and show the message under the form.
* Right-click on a card opens the same dialog.

## 11. Media playback

* No local HTTP servers, no listening sockets. `/thumb/`, `/media/` and
  `/play/` are served by the in-process Wails asset handler (WebView2 scheme
  handler).
* `Enter` on a card opens a fullscreen in-app viewer.
  * Images and GIF/WebP/AVIF: `<img>` with the original file.
  * Video: `<video controls autoplay>` with `/play/<id>`. mp4, webm and mkv
    play directly in WebView2 (Chromium).
  * MOV: `/play/<id>` remuxes to `<cache>\remux\<hash>.mp4` with ffmpeg first
    (lossless stream copy; audio → AAC if incompatible; last resort H.264),
    then serves it with range support. The cache is reused on later opens.
  * If the `<video>` element reports an error (a codec WebView2 cannot decode,
    e.g. HEVC without the Windows HEVC extension), the viewer calls
    `Api.OpenNative(id)` and the file plays in a native GStreamer child window
    covering the app window: `playbin` + `d3d11videosink` rendering into a
    Win32 child HWND (WS_EX_NOACTIVATE, mouse swallowed, z-order and size kept
    in sync every 150 ms). `Esc`/viewer close calls `Api.CloseNative()`; the
    tray/hotkey hide also closes it. GStreamer is used only for this fallback.
  * Audio: `<audio controls autoplay>` with the file name above it.
  * Default volume for video and audio is 50% (HTML media `volume = 0.5` and
    the native playbin `volume = 0.5`).
* `←` and `→` switch to the previous and next file; `Enter` / `Esc` close the
  viewer; `Ctrl+C` copies the current file; a click on the image or on the
  black background closes the viewer.
* Grid focus preview: the selected video card plays a muted looping `<video>`
  over its thumb (`/play/<id>`); the selected animated image swaps its preview
  to the original file. On selection change the preview is removed. A video
  that fails to play falls back to the static thumb.

## 12. Clipboard (copy for Discord / Telegram)

`Ctrl+C` on a card or in the viewer:

1. Build a `CF_HDROP` clipboard payload with the absolute file path.
   Structure: `DROPFILES` header + UTF-16 path list, double NUL terminated.
2. `OpenClipboard` → `EmptyClipboard` → `SetClipboardData(CF_HDROP, ...)` →
   `CloseClipboard`. Optionally set `Preferred DropEffect` to copy.
3. Update the DB: `UPDATE files SET last_copied_at = CURRENT_TIMESTAMP WHERE id = ?`.
4. The window does not close.
5. Green outline on the card for 400 ms (CSS `.copied-flash`).

The Linux `text/uri-list` and `wl-copy`/`xclip` do not exist on Windows; `CF_HDROP`
is the format Explorer, Telegram Desktop and Discord paste files from.

## 12.5 Background mode and tray

* **`Esc`:** closes the open overlay, viewer or tag panel first; in the main
  window it hides the window to tray. The process keeps running: it watches
  folders, indexes new files, makes previews.
* **Tray icon:** Wails `SystemTray` with menu `Показать` / `Скрыть` / `Выход`;
  clicking the icon shows the window. The icon is `memer.ico` next to the exe.
* **Global hotkey:** Wails `GlobalShortcut`, default `Ctrl+Alt+M` (configurable
  in settings). `Win+M` is taken by Windows ("minimize all") and cannot be used.
  Saving a new hotkey unregisters the old one and registers the new one.
* While hidden the watcher (§6.2) stays alive. When the window shows again the
  grid reloads the list and the tag panel (JS `visibilitychange`), so files that
  arrived while hidden are shown.
* While hidden the WebView2 goes on its Low memory target (`internal/webviewmem`,
  ICoreWebView2_19 `MemoryUsageTargetLevel`), and back to Normal on show. R8
  measurement: process tree 415.5 MB visible → 338.4 MB hidden (renderer
  79.8 → 2.9 MB) → 373 MB shown again.
* The Linux D-Bus service `org.memer.Toggle` does not exist on Windows. The tray
  and `GlobalShortcut` replace it.

## 13. Full hotkey map (Keymap)

| Key | Context | Action |
|---|---|---|
| `Ctrl+Alt+M` (default, configurable) | Global | Show / hide the window (`GlobalShortcut`) |
| Tray icon click | Tray | Show the window; menu: Показать / Скрыть / Выход |
| Arrows / Home / End | Main window | Move selection in the grid |
| `1`–`9` | Card | Rating 1–9, focus moves to next card (auto-advance) |
| `0` | Card | Rating 10, focus moves to next card (auto-advance) |
| `Enter` | Card | Open the fullscreen viewer |
| `Enter` / `Esc` | Viewer | Close the viewer, back to the grid |
| `←` / `→` | Viewer | Previous / next file |
| `Ctrl+C` | Card / viewer (also while the search box is focused) | Copy file to clipboard (`CF_HDROP`); the app hides right after the copy |
| `Space` | Card / viewer | Copy file and hide the app; in the search box it copies when the box is empty or its text is selected, otherwise it types a space |
| `/` | Main window | Focus and select the search line |
| `Enter` | Search box / card | Open the viewer for the selected file |
| `F2` or right-click | Card | Edit dialog: names, rating, tags |
| `Enter` | Edit dialog | Save |
| `Esc` | Edit dialog / any overlay | Cancel and close |
| `Ctrl+B` or `F9` | Main window | Show / hide the tag panel |
| `Ctrl+F` | Main window | Focus the search entry |
| `F5` | Main window | Re-scan folders and re-sort the grid |
| `Esc` | Main window | Hide the window to the tray |

## 14. Non-functional requirements

1. **Scale:** the DB and the UI must stay smooth with 20 000 files. Paging: 50
   files per batch, endless scroll. The grid is virtualized: only cards in the
   viewport ±600 px hold DOM nodes. Lightweight previews instead of originals.
2. **Cgo hygiene:** no leaks between Go and C. The native GStreamer player
   releases every element and the child window on close; the WebView2 COM
   bridge borrows interfaces (QueryInterface + Release). The old GTK fallback
   still relies on gotk4 finalizers.
3. **Child processes:** no console windows (`CREATE_NO_WINDOW`). This applies to
   `ffmpeg` and `ffprobe`.
4. **Search tools:** `ffmpeg.exe` and `ffprobe.exe` are resolved next to
   `memer.exe` first, then on `PATH` (dev builds).
5. **One window process:** the app starts from `memer.exe` directly; no flags
   needed. `--ui` is accepted but not required.
6. **RAM:** WebView2 memory target Low while hidden to tray (R8); measured
   process tree 415.5 → 338.4 MB (renderer 79.8 → 2.9 MB).

## 15. Custom media roots (new feature)

Media roots are the folders the app scans for memes. The list lives in
`config.toml` as `work_dirs` (array of absolute paths).

* **Default:** if `work_dirs` is missing or empty, the app uses
  `%USERPROFILE%\Pictures\memes`. This default can be shown in the dialog.
* **Add:** folder button → in-app overlay → `Добавить папку…` → native Windows
  folder picker (Wails dialog) → the path is added to `work_dirs`, saved to
  `config.toml`. The app rescans the new root and starts watching it. Files
  appear in the grid without restarting.
* **Remove:** `Удалить` next to a root row. The path is removed from
  `work_dirs` and saved. The app stops watching that root and deletes the rows
  of files inside it from the DB, plus their previews from the cache.
* **Rescan:** `Перескан` in the same overlay (same as `F5`).
* **Duplicates:** the same folder must not be added twice (compare
  case-insensitively). Nested roots are allowed but the same file must not be
  indexed twice; if nested, the file stays in the DB once (one row per path).
* **Persistence:** the dialog writes `config.toml` and keeps the other keys
  (`auto_advance`, `hotkey`).
* There is no command line mode. All root changes happen in the dialog.

## 16. Logging

The app has no console window. Logs go to `%LOCALAPPDATA%\memer\memer.log`
(append, slog text format). On start, if the file is bigger than 5 MB, it is
renamed to `memer.log.1` and a new file starts. Log lines show what the Linux
console report shows: DB path, file count, scan stats (added, moved, removed),
watched folders, the UI start, remux results, native player start/errors and
WebView2 memory target changes. `MEMER_DEBUG=1` turns on the debug level (asset
requests, binding calls).

Noisy GLib notes (Vulkan loader messages from other software, "dbus binary not
found") are dropped. GLib errors and all app warnings stay in the log. Fatal
startup errors are also shown in a native message box.
