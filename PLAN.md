# Memer for Windows 11 — Development Plan

Windows 11 port of the Linux project in `../linux`.
The Linux folder is the reference and is never edited.
Specification: [AGENT.md](AGENT.md). Feature parity target: §1–§16 of `AGENT.md`.

Legend: `[x]` done · `[~]` code ready, manual check pending · `[ ]` not started.
**Current phase: R10 — owner manual checks (2026-12-16).**
Phases 1–10 (the Windows port on GTK4) are done; the new UI redesign phases
R0–R10 below are in progress (R1–R9 done). Read this file before each session.

## Environment facts (checked 2026-12-15 on this machine)

* Windows 11, Windows PowerShell 5.1. Go 1.24.2 in Program Files (not used).
* MSYS2 at `C:\msys64` with UCRT64 packages installed on 2026-12-15:
  gcc 16.2.0, pkgconf 3.0.11, GTK4 4.24.2, GStreamer 1.28.10 (base/good/bad/
  libav/rs), libavif 1.4.2, libwebpdemux 1.6.0, sqlite 3.55.0, Go 1.27.5.
* `ffmpeg.exe` and `ffprobe.exe` exist in `C:\ffmpeg\bin` and in MSYS2 UCRT64.
* MSYS2 package `mingw-w64-ucrt-x86_64-gst-plugins-rs` ships `libgstgtk4.dll`
  and `gstgtk4.pc`, so `gtk4paintablesink` works on Windows.
* gotk4 v0.4.1 builds on Windows with MSYS2 gcc (only `-Wbuiltin-declaration-mismatch`
  warnings from cgo about `free`).
* MSYS2 pacman: the default redirector (mirror.msys2.org) sent downloads to a
  stalling server; the mirrorlists were pointed to `https://mirrors.dotsrc.org/msys2/`.
* Inno Setup 6.7.3 is installed per-user (`%LOCALAPPDATA%\Programs\Inno Setup 6\ISCC.exe`).

## Port scope

Linux phases 1–8 are ported; Linux phases 9–10 are finished on Windows.
The Linux code is not changed.

## Owner answers (recorded 2026-12-15)

1. End-user install: one installer (`memer-setup.exe`) that brings all
   dependencies. Done: see Phase 10.
2. Default media root: `%USERPROFILE%\Pictures\memes`, plus custom media roots
   added/removed in the UI (§15). Done.
3. Hotkey `Ctrl+Alt+M`, `Esc` hides to tray. Implemented; manual press test pending.
4. No console: one `memer.exe` (GUI subsystem). Done.
5. Finish Linux phases 9–10 on Windows. Done, see statuses.
6. No git, no GitHub. Work directly in `windows/`.

## UI redesign — owner requirements (2026-12-15, in discussion)

The owner does not like the current GTK4 look. This is a full visual redesign.
Current UI: GTK4 via gotk4 (cgo), styles in `internal/ui/style.go`.

**Design rules (owner, discussion rounds 2–3):**
* NO rounded corners anywhere (`border-radius: 0` everywhere).
* NOT Material Design: sharp corners + translucency, flat 2-color themes.
* Frontend stack: CONFIRMED WebView2 + Wails v3 (Go backend stays).
* Icons: **Tabler Icons** (MIT) chosen by the owner; comparison sheet in
  `assets/icon-candidates.png`. Material Symbols Sharp was rejected.

### What the original project said about colors

The original `AGENT.md` has no color palette. Only functional colors were
defined there and in the Linux code:

* selected card outline: gold `#f5c518`;
* copied card flash (`Ctrl+C`, 400 ms): green `#2ecc71`;
* fullscreen viewer background: black `#000`;
* popovers (suggest, tag menu): dark `rgba(24, 24, 28, 0.96)`;
* form error text: `#ff6b6b`;
* translucent panels: `rgba(255,255,255,0.06)` (top bar), `0.08` (audio card);
* borders: `rgba(127,127,127,0.3)`.

The new "2 colors (text + background)" model and the palette presets are new
requirements.

### Layout (from the owner's mockups)

* No rounded corners anywhere: all corners are sharp (`border-radius: 0`).
* The design is NOT Material Design: flat 2-color (text + background) with
  translucent overlays and sharp corners.
* Top strip across the full window width, two rows:
  * row 1: search input full window width; the search text is always centered
    in the middle of the window (does not depend on text length);
  * row 2 (centered, slightly below the search text): sort as text (dropdown
    opens over the media; same choices as before: recently copied, new files,
    by name, by size) + ★ favorite (rating-first) toggle to the right of the
    sort text. Sort and ★ are centered together, like the search;
  * left of the strip: tag button (opens the tag panel) and folder button
    (media roots dialog);
  * right of the strip: window buttons in this order: minimize (`–`), settings
    gear (`⚙`), close (`✕`); highest z-index, above all content.
* Below: media masonry. Media keep their ORIGINAL aspect ratio — never cropped
  or stretched.
* Media size = NUMBER OF CARDS ACROSS THE WINDOW (columns): setting range
  1–32, default 6.
* The strip (both rows) is transparent over media: when media scrolls under it,
  that media is blurred and slightly darkened (glass effect).
* No bottom status bar (removed).
* Theme = 2 colors only: text color and background color.
  * Both changeable in settings.
  * 9 preset themes from the **Open Color** palette
    (https://yeun.github.io/open-color/), shown as a 3×3 grid:
    * 4 light themes and 5 dark themes;
    * 2 of the dark themes are "full black" (pure black background);
    * each preset is a rectangle split into 2 colors (text color | background
      color) with a checkbox on the left;
    * clicking/checking a preset applies it immediately;
    * below the grid: two color inputs for custom text color and background
      color (custom values are not a preset).
  * The style is NOT Material Design (no rounding, translucency allowed).
  * First start: detect the Windows app theme (light/dark) and pick the
    matching basic theme (black or white).
* Font: **Unbounded** by default (SIL OFL 1.1, Latin + Cyrillic, weights
  200–900, variable font). Changeable in settings.
* Icons (gear, close, minimize, tag, folder, star, search): **Tabler Icons**
  (MIT) — webfont / inline SVG, thin sharp lines to match the UI.

### Settings (gear button)

* Color theme: preset palettes + custom text/background color.
* App font: family (default Unbounded).
* Media size: **slider** for the number of cards in one row (1–32, default 6).
* Hotkey bind to call the app (default `Ctrl+Alt+M`).
* Everything is persisted and applied at once.

### Tag panel (left, over the media)

* Opens from the tag button (top left).
* Slides in from the left OVER the media grid; the background is translucent
  and darkened.
* Rows: tag name on the left, count of media with this tag on the right.
* Left click on a tag: APPENDS `#tag ` to the search query and closes the
  panel (owner confirmed: append, not replace).
* Right-click menu (rename / delete tag) stays inside the panel (confirmed).

### Video playback in WebView2 (checked facts)

* MKV: supported by current Chromium/Edge (`video/matroska` and
  `video/x-matroska` in `media/base/mime_util_internal.cc`; Chromium 145+ per
  caniuse issue #7347). Plays in `<video>`.
* MOV: not in Chromium's MIME list (`video/quicktime` absent). DECIDED: remux
  to MP4 with the bundled ffmpeg (`-c copy`, no re-encode) on the fly — fast.
  Owner confirmed ("про ремукс ок").
* HEVC: Edge/WebView2 supports H.265 only with the Windows HEVC Video
  Extension (Microsoft Edge docs). Full transcode HEVC → H.264 is NOT fast
  (minutes for 4K, quality loss). DECIDED: try `<video>` first; if it fails,
  native fallback player: GStreamer (already bundled, libav decoder) draws the
  video into a child window, no GTK needed. Owner confirmed ("хз что это, ок").

### RAM optimization plan (WebView2 / Wails v3, owner request)

Checked against Microsoft "Performance best practices for WebView2 apps" and
the WebView2 memory-API docs:

* **One WebView2 environment, one window.** Wails default; no extra WebView2
  windows, environments, iframes or popups (each adds Chromium processes).
* **Hidden to tray = low memory target.** When the window hides: set
  `CoreWebView2.MemoryUsageTargetLevel = Low` and call
  `TrySuspendAsync()` (renderer suspended). On show: `Resume()` and
  `MemoryUsageTargetLevel = Normal`. DECIDED: if Wails v3 does not expose
  these, add a small WebView2 COM bridge to the controller/core (owner
  confirmed: "да делай").
* **Virtualized masonry.** Keep in the DOM only visible cards + a small
  overscan (dozens of nodes, not 20k); reuse nodes; `content-visibility: auto`
  where it helps.
* **Lazy thumbnails.** Grid shows cached 300 px PNG previews (or larger
  thumbs generated on demand for big cards), never originals; load via
  IntersectionObserver; release `img.src` for far offscreen cards.
* **Small IPC payloads.** Paged results (50 per batch); no base64 images
  through IPC — media/thumbnails via the Wails asset handler or a custom
  scheme handled by Go.
* **Cheap animations.** CSS transitions instead of JS; no heavy work in
  scroll handlers; throttle/debounce.
* **Long sessions.** If memory grows, refresh/reload the webview (Microsoft
  recommendation); avoid large host objects in JS scope; dispose WebView2
  objects cleanly.
* **No reliance on production browser flags** (Microsoft warns they may
  change); `MemoryUsageTargetLevel` + `TrySuspend` are the supported APIs.
* **Measure** with Task Manager process tree (`msedgewebview2.exe`: browser /
  renderer / GPU) and Edge DevTools Memory.

### Media roots

* The folder button opens the roots dialog INSIDE the app window (modal
  overlay), not a separate window.
* Add/remove roots as before (config save, rescan, watcher restart).

### Edit dialog (F2 / right-click on a card)

* Opens INSIDE the app window, not as a separate window.
* Centered, above all content, slight darkening of the background, 0.3 s
  animation (open/close).
* Layout from the owner's mockup: left — media preview; right — fields:
  * `имя` — custom name (display_name);
  * `имя на диске` — real filename on disk;
  * rating 1–10 as numbers in one row;
  * `тэги` — tags input.
* Rating numbers (1–10, one row), FINAL look from the owner (no square/chip):
  * unselected: plain digit in the text color, alpha 0.75, normal weight;
  * selected: digit text color = theme background color (outlined number
    look), outline 1 px in the text color, size +4 px, bold, alpha 1.0;
  * 0.3 s transition of size and color; no accent/yellow color (2-color theme).
* Left preview of the dialog: static image (first frame for video/animated
  files) — default unless the owner asks for live later.
* Buttons at the bottom of the dialog, centered as a pair: `Отмена` on the
  left, `Сохранить` on the right. Enter = save, Esc = cancel as before.

### Rating badge on cards

* Badge = rating number + ★, bottom-right corner of the card; 8 px font size
  (owner's value; check on a real screen — 8 px may be tiny), sharp corners,
  2-color scheme (text on a translucent background).

### Exit dialog

* Closing the app asks: close the app or minimize to tray? Buttons: `Close`,
  `Minimize`, `Cancel`.
* All hotkeys and bindings stay as they are.

### Tray

* The tray menu has an item to open (show) the app; a click on the tray icon
  shows the window.

### Redesign decisions (owner answered)

1. Stack: WebView2 + Wails v3, Go backend stays.
2. Tag panel: right-click rename/delete stays.
3. Tag click: appends `#tag ` to the query.
4. Media size: number of cards in one row (1–32, default 6).
5. Themes: Open Color, 9 presets (4 light + 5 dark, 2 full black), 3×3 grid,
   split two-color preview tiles with checkbox on the left, apply on click;
   two custom color inputs below the grid. The proposed 9 pairs are confirmed.
6. Video: MOV → ffmpeg remux (confirmed); MKV plays in `<video>`; HEVC —
   native GStreamer fallback window if `<video>` fails (confirmed).
7. Icons: Tabler Icons (MIT).
8. Card rating badge: digit + ★, bottom-right corner, 8 px font.
9. Edit dialog: buttons at the bottom center as a pair — `Отмена` left,
   `Сохранить` right; selected rating digit = digit in the background color
   with a 1 px text-color outline, +4 px, bold; unselected alpha 0.75;
   no square/chip. Left preview: static first frame.
10. Wails v3 / WebView2 memory APIs: add a small WebView2 bridge if Wails does
    not expose `MemoryUsageTargetLevel` / `TrySuspend` — confirmed.
11. Media size control: slider (owner confirmed).
12. No redesign questions are open; implementation phases R0–R10 below.

## Redesign phases (WebView2 + Wails v3)

### R0 — Plan finalized
- [x] All redesign decisions recorded (revision 8).
- [x] Old GTK4 UI stays as the working fallback until R9 replaces it.

### R1 — Wails v3 scaffold and spike
- [x] Install Wails v3 CLI (`wails3.exe` v3.1.0 in `%GOPATH%\bin`).
- [x] Add `github.com/wailsapp/wails/v3 v3.1.0` to go.mod (go mod tidy done).
- [x] Spike: minimal Wails window with WebView2 opens on this Windows 11;
      `memer` window title; WebView2 runtime 159.0.4402.55; Go↔JS bridge works
      ("spike: Ping called from JS"); app 77 MB WS + separate WebView2
      processes; built root `main.go` + `frontend/` with plain `go build .`
      (no npm/vite: `wails3 generate bindings -b` imports `/wails/runtime.js`).
- [x] Shared backend moved to `internal/backend` (logging with 5 MB rotation
      and GLib noise filter, runtime env, config, DB, thumbs, startup scan,
      watcher, media roots; `OnChange` hook for Wails events). Old GTK entry
      `cmd/memer/main.go` now only calls `backend.Start()` + `ui.Run(...)`.
- [x] Root `main.go` uses `backend.Start()`, exposes `Api` service (Wails
      bindings), embeds `frontend/`, window "memer" 1200x760.
      Verified: log has `scan added=2`, `files=2`, WebView2 159.0.4402.55,
      `ui: ping from js` (Go↔JS bridge), 2 thumbnails generated.
- [x] Note: root build needs `-tags sqlite_fts5` (FTS5); without it
      `db.Open` fails with "no such module: fts5" (caught by startup log +
      message box). Build scripts must pass the tag for both entries.
- [x] Unused vendored `@wailsio/runtime` removed: generated bindings import
      `/wails/runtime.js` served by Wails itself (no npm/vite needed).

### R2 — Backend API for the frontend
- [x] `Api` service in `api.go` (17 methods): ListFiles (query, ratingFirst,
      sort, limit, offset → files + hasMore), FileInfo, SetRating, EditFile,
      Tags, SuggestTags, RenameTag, DeleteTag, Dirs, AddRoot, RemoveRoot,
      Rescan, CopyFile (CF_HDROP + MarkCopied), SystemTheme, AppInfo, Settings,
      SaveSettings. DTOs use camelCase JSON tags (`frontend/bindings/.../models.js`).
- [x] Backend additions: `Settings`/`SaveSettings` (config fields: theme id,
      text/bg colors, font, columns 1..32 default 6, rating_first, sort),
      `ApplyEdit` + `RenameOnDisk` moved to `internal/backend/edit.go`, new
      `internal/systemtheme` (registry `AppsUseLightTheme`), `MEMER_DEBUG=1`
      turns debug logging on. Tests: `internal/backend/backend_test.go`.
- [x] Asset handler `assets.go`: `/thumb/<hash>.png` (on-demand generation,
      immutable cache header) and `/media/<id>` (explicit Content-Type,
      range support via `http.ServeFile`, `Cache-Control: no-cache`).
- [x] Tray/hotkey in the new entry: Wails `SystemTray` (Показать / Скрыть /
      Выход, click shows window) + `GlobalShortcut` for the hotkey, re-registered
      when settings change; `backend.OnChange` emits the `changed` event.
- [x] Verified live: generated bindings (1 service, 17 methods, 6 models); JS
      calls `SystemTheme` (dark), `ListFiles` (3 DTOs with thumbUrl/mediaUrl),
      `AppInfo`; two `/thumb` requests served; tests green (`api_test.go`,
      backend tests).
- [ ] Not yet: `<video>` range requests with /media (R7), folder picker for
      AddRoot from the UI (R5).

### R3 — Frontend scaffold and theme system
- [x] `frontend/` HTML/CSS/JS, vanilla ES modules, no bundler/npm (Wails serves
      `/wails/runtime.js`; bindings import it).
- [x] Unbounded variable font bundled (`frontend/fonts/Unbounded-Variable.ttf`,
      778 KB, Latin + Cyrillic, SIL OFL) and Tabler icons webfont
      (`frontend/vendor/tabler-icons.woff2`, 541 KB) + a small CSS with only
      the 23 used icons (MIT).
- [x] 2-color CSS variables (`--bg`, `--fg`), `--font`; sharp corners everywhere
      (`border-radius: 0 !important`); no Material styling.
- [x] Open Color 9 presets (exact hex from open-color.css): light gray/blue/
      green/orange (`gray-9` text), dark gray/blue/violet + 2 full black
      (`#000` + `#fff`; `#000` + `#ffd43b`); 3×3 grid of two-color split tiles
      with checkbox on the left; click applies at once; 2 custom color inputs
      below; first start follows the Windows theme (registry via SystemTheme).
- [x] Settings overlay live: theme tiles, custom colors, font input, media size
      slider (1..32, default 6), hotkey input, auto-advance; saved through
      SaveSettings.
- [x] Header skeleton per mockup: left tag/folder, centered full-width search
      (placeholder "текст поиска", Unbounded 800 centered), row 2 centered
      sort text + ★ to the right, right minimize/settings/close above content;
      translucent blurred strip (backdrop-filter).
- [x] Grid: greedy masonry with original aspect ratio, audio cards, rating
      badge (digit + ★, bottom-right, 8 px), selection outline; search, sort
      menu, ★ rating-first toggle wired; `changed` event reloads the list.
- [x] Verified live + screenshot (`assets/ui-screenshot-r3.png`): window
      renders the new header/grid on Win11 with WebView2; tests green.
- [ ] Known left for R4: window is still framed (native title bar shows);
      make it frameless with our own strip + drag + resize; real virtualization
      and infinite scroll; keyboard map; focus previews.

### R4 — Layout and grid
- [x] Top strip done (R3) + **frameless window**: `Frameless: true`,
      `DisableFramelessWindowDecorations: true` (no rounded corners, no native
      title bar); strip is the drag zone via `--wails-draggable: drag`,
      interactive children `no-drag`, double-click strip = toggle maximize;
      resize by Wails runtime edges. Verified by screenshot
      (`assets/ui-screenshot-r4.png`).
- [x] Media masonry: original aspect ratio; cards in one row from the slider
      setting (1..32, default 6); virtualized DOM (only cards in viewport
      ±600 px overscan are real nodes, reused/removed on scroll); lazy
      thumbnails (`loading=lazy`).
- [x] Infinite scroll: next page of 50 when near the bottom; `hasMore` from API.
- [x] Rating badge: digit + ★, bottom-right, 8 px.
- [x] Keyboard: arrows (masonry columns), Home/End, digits 1–9/0 + auto-advance,
      Ctrl+C (copy + flash), Esc (blur input / hide to tray), F5 (rescan),
      Ctrl+F (focus search). Hooks ready for R5 (Ctrl+B/F9 tag panel), R6 (F2 /
      right-click editor), R7 (Enter viewer).
- [x] Perf fix found while testing 120 images: scan took 8.4 s because every
      png/jpg/gif spawned ffprobe. New fast path in `internal/probe` reads
      png/jpg/gif sizes with Go decoders; 120 images now scan in 0.16 s.
      Test `TestProbeImageFastPath` added; probe/syncer/api tests green.
- [~] Manual checks by owner: window drag/resize, scrolling pagination,
      keyboard navigation live.

### R5 — Overlays
- [x] Tag panel (`#tag-panel`): slides from the left over the media (fixed,
      translucent + backdrop blur, sharp border), tag on the left, count on
      the right; click appends `#tag ` to the search and closes the panel;
      right-click = floating context menu with Переименовать… / Удалить;
      rename opens an overlay dialog; panel refreshes on `changed`.
      Verified with seeded tags (#кот 2, #видео 1, #жиза 1, #мем 1) and
      screenshot `assets/ui-screenshot-r5-tags.png`.
- [x] Folder dialog: in-window overlay (not a separate window): list of roots
      with Удалить, Добавить папку… (native Windows folder picker via Wails
      DialogManager.OpenFile with CanChooseDirectories, `Api.PickFolder`),
      Перескан, Закрыть. Screenshot `assets/ui-screenshot-r5-roots.png`.
- [x] Settings overlay (from R3): theme grid + custom colors, font input,
      media size slider, hotkey, auto-advance. Screenshot
      `assets/ui-screenshot-r5-settings.png`.
- [x] Exit dialog: X button opens a centered overlay "Закрыть приложение?"
      with Отмена / Свернуть (hide to tray) / Закрыть (quit).
- [x] Tray (from R2): Wails SystemTray with Показать / Скрыть / Выход; click
      shows the window; global hotkey registered/re-registered.
- [x] Dev helper: `MEMER_UI_HASH=tags|roots|settings|exit` opens a panel on
      start (used for the screenshots; harmless).
- [~] Manual checks by owner: native folder picker, tag click appending and
      closing, rename/delete tag, exit dialog buttons.

### R6 — Edit dialog overlay
- [x] Centered in-app overlay, slight dim, 0.3 s animation; left static
      preview; right: имя, имя на диске, rating 1–10 (final digit style),
      тэги (autocomplete); bottom center buttons Отмена / Сохранить;
      Enter = save, Esc = cancel. Verified live via WebView2 CDP: save
      (display name, rating 8, tags), disk rename pic9.png → pic9-renamed.png,
      error "файл pic1.png уже существует" keeps the dialog open, F2 opens the
      editor, suggestion list `#кот (1)` `#котики (0)`. Screenshot
      assets/ui-screenshot-r6.png. Also fixed CSS icon selectors (`.ti` →
      `[class^="ti-"]`) and the dead `onTagKey` handler.

### R7 — Viewer and playback
- [x] Fullscreen in-app viewer: images and GIF/WebP/AVIF in `<img>`;
      `<video>` for mp4/webm/mkv; ←/→, Enter/Esc, Ctrl+C. Verified live:
      mp4, mkv and hevc mp4 played in WebView2 (readyState 4, 640x360);
      image opened in `<img>` (960 px) and closed on click.
- [x] MOV: ffmpeg lossless remux to a temp MP4 on the fly and play.
      `/play/<id>` remuxes `.mov` into `<cache>/remux/<hash>.mp4` (stream
      copy; audio → AAC if needed; last resort H.264), then serves it with
      ranges. Verified: clip-h264.mov → remux ok attempt 1, played to end
      (currentTime 2.0 s).
- [x] HEVC without the Windows codec: native GStreamer child-window fallback
      (d3d11videosink via HWND; no GTK needed); package stays with GStreamer
      only for this fallback. `internal/nativeplayer` creates a no-focus
      WS_CHILD window on the Wails main thread, plays with playbin +
      d3d11videosink (GstVideoOverlay HWND), re-fits it every 150 ms, and
      logs bus errors. JS `<video>` error → `Api.OpenNative(id)`; Esc calls
      `Api.CloseNative()`; tray/hotkey hide also closes it. Verified live:
      OpenNative created `MemerNativeVideo` (1200x761) + `GSTD3D11` child,
      PrintWindow captured the HEVC test pattern; CloseNative destroyed the
      child. Note: on this machine WebView2 decoded HEVC itself, so the
      fallback path was exercised by dispatching an error event on `<video>`
      and by calling OpenNative from CDP.
- [x] Grid focus preview for video/animated cards. Selected video card gets
      a muted looping `<video class="card-preview">` over the thumb (error →
      revert); selected animated image swaps the `img` to `/media/<id>`.
      Verified: card 14 preview currentTime 1.53 s, gif card img src changed
      to `/media/17` and restored on deselect. Screenshots
      assets/ui-screenshot-r7-viewer.png and ui-screenshot-r7-grid.png.

### R8 — RAM optimizations
- [x] WebView2 COM bridge if Wails lacks it: `MemoryUsageTargetLevel = Low`
      + `TrySuspendAsync()` on hide to tray; `Resume()` + `Normal` on show.
      Wails v3.1.0 has no public API, so `internal/webviewmem` walks the
      unexported Wails objects (Window.impl → chromium → webview, tied to
      the pinned wails v3.1.0) and calls ICoreWebView2_19 slot 120 through
      the COM vtable. Low on WindowHide (and navigation-completed while
      hidden), Normal on WindowShow. TrySuspend was implemented and
      measured too: it reported success but the process tree fell only
      ~4 MB (414 → 410 MB) and the page stops running, so the memory target
      is used alone, as Microsoft advises ("do not mix").
- [x] Virtualized grid, lazy images, paging, asset handler, CSS animations
      done earlier (R3/R4); added JS visibilitychange refresh after the
      window returns from the tray (reload + tag panel refresh).
- [x] Memory measurement run: process tree (memer-next.exe + its
      msedgewebview2.exe children), WorkingSetSize sum: visible 415.5 MB →
      hidden to tray 338.4 MB (renderer process 79.8 → 2.9 MB) → shown
      again 373 MB (renderer 28.9 MB); page stayed alive (18 cards after
      resume). Test helpers: MEMER_TEST_HIDE_MS / MEMER_TEST_SHOW_MS.

### R9 — Packaging and docs
- [x] Update `scripts/package.ps1`: drop GTK/GTK4-paintable packages; keep
      WebView2 (system runtime), ffmpeg/ffprobe, minimal GStreamer fallback,
      fonts, frontend. Rebuild installer. `scripts/build.ps1` now builds the
      Wails exe (`go build -tags sqlite_fts5 -ldflags "-H=windowsgui" -o
      bin\memer.exe .` + `rsrc.syso` icon). `package.ps1` ships only the exe,
      icon, ffmpeg/ffprobe, `gst-plugin-scanner.exe` and 25 GStreamer plugins
      (with `libgstd3d11.dll`, without `libgstgtk4.dll`, no gdk-pixbuf loaders,
      no GLib schemas). dist: 164 DLLs, 233.3 MB; installer
      `installer-out/memer-setup.exe` 67.4 MB. Verified from `dist\memer.exe`
      with a minimal PATH (System32 only): window opens, 18 files listed,
      `/play` + OpenNative(HEVC) worked, native child window 1200x761 captured
      by PrintWindow with the HEVC test pattern.
- [x] Update AGENT.md, README.md, PLAN statuses; manual checks by owner.
      README: user guide (WebView2, settings, themes, exit dialog, hotkeys),
      dev build, bindings regen, dev env vars, new layout. AGENT: §1–§3, §5,
      §7–§16 rewritten for the WebView2/Wails UI, playback, edit dialog,
      memory bridge, packaging.

### R10 — Owner manual checks
- [ ] Look and feel, themes, font, slider, icons, overlays, video, RAM.
- [ ] Run `installer-out\memer-setup.exe`, start memer from the Start menu;
      icon on the exe and tray, no console window.
- [ ] Frameless window: drag by the strip, resize edges, double-click maximize.
- [ ] Infinite scroll with many files; arrows/Home/End live; rating digits and
      auto-advance.
- [ ] Folder button overlay: native folder picker, add and remove a root,
      rescan. Tag panel: click appends `#tag ` and closes; right-click
      rename/delete.
- [ ] Close window: Отмена / Свернуть / Закрыть; tray menu and icon click;
      `Ctrl+Alt+M`. While hidden to tray the WebView2 memory drops.
- [ ] Settings: 9 themes, custom colors, font, media size slider, hotkey,
      auto-advance; first start follows Windows light/dark.
- [ ] Edit dialog (`F2`/right-click): Enter saves, Esc cancels, selected rating
      digit style, tag autocomplete, rename on disk, existing-name error.
- [ ] Viewer (`Enter`): images, GIF/WebP/AVIF, mp4/mkv/mov, arrows, Esc, Ctrl+C;
      HEVC native fallback if WebView2 cannot decode it here.

## Key decisions

1. **Copy layout.** `windows/` next to `linux/`, same Go module path
   (`github.com/fosio/memer`). No git repo. `bin/memer`, `flake.*`, `linux/.git`
   not copied.
2. **UI: GTK4 via gotk4 v0.4.1 and MSYS2 UCRT64.** Works. Build with
   `-ldflags "-H=windowsgui"` (no console).
3. **Player: GStreamer 1.28 (`playbin` + `gtk4paintablesink`) from MSYS2.**
   Verified: `TestNew`, `TestPlayToEndWithWindow` (real video reaches EOS),
   grid preview video starts and loops (seen in app log).
4. **Video thumbnails: bundled `ffmpeg.exe`** instead of `ffmpegthumbnailer`.
5. **Clipboard: Win32 `CF_HDROP`** via small cgo wrappers in
   `internal/clipboard` (plus optional `Preferred DropEffect = copy`).
6. **Paths.** DB and log in `%LOCALAPPDATA%\memer`, thumbs in
   `%LOCALAPPDATA%\memer\thumbs`, config in `%APPDATA%\memer\config.toml`.
   Env overrides `MEMER_DATA_DIR`, `MEMER_CACHE_DIR`, `MEMER_CONFIG_DIR`.
7. **Watcher: fsnotify (ReadDirectoryChangesW).** Windows fix: a new subfolder
   arrives as a `Create` event for a directory; `processBatch` now adds it to
   the watcher recursively and indexes files already inside it
   (`TestWatchReactiveNewSubfolder`). Path compares are case-insensitive.
8. **SQLite: bundled amalgamation with build tag `sqlite_fts5`.** FTS5 + trigram
   verified by `TestFTS5TrigramSubstring` (Cyrillic text included). DSN is
   `path + "?_busy_timeout=5000"` (Windows paths have no `?`).
9. **Toolchain: MSYS2 UCRT64 + MSYS2 Go 1.27.5** (needs `GOROOT` set, done in
   `scripts/env.ps1`).
10. **Tray and hotkey: Win32 `Shell_NotifyIcon` + `RegisterHotKey`**
    (`internal/tray`, hidden window + message loop, pure Go syscalls).
    `TestStructSizes` and `TestStartStop` green.
11. **Tests:** `go test -tags sqlite_fts5 ./...` and `go vet` clean (with env).
12. **One GUI exe, no console.** Log file `%LOCALAPPDATA%\memer\memer.log`,
    rotation at 5 MB. Fatal startup errors show a Win32 message box
    (`internal/winmsg`). Noisy GLib notes (Vulkan loader, dbus) are filtered.
13. **Installer.** `installer.iss` + `scripts/installer.ps1` build
    `installer-out/memer-setup.exe` (71 MB). Per-user install
    (`%LOCALAPPDATA%\Programs\memer`), Start Menu shortcut, optional desktop
    shortcut, uninstaller, Add/Remove Programs entry. Tested: silent install to
    a temp dir, installed exe runs with PATH without MSYS2, uninstall cleans up.
14. **Custom media roots (§15).** `config.toml` `work_dirs`, default
    `%USERPROFILE%\Pictures\memes`. `📁` button opens a dialog: root list,
    `Добавить папку…` (native Windows folder picker `GtkFileChooserNative`),
    `Удалить`. Changes save config, rescan, restart the watcher; removing a root
    deletes its rows and previews (`TestSetDirsAddAndRemoveRoot`).
    Interactive click check pending.

## Deviations from the Linux AGENT.md (deliberate)

1. Build: MSYS2 UCRT64 instead of a Nix dev shell (§1, §2).
2. Paths: `%LOCALAPPDATA%\memer` and `%APPDATA%\memer` instead of XDG (§3).
3. Video thumbnails: `ffmpeg.exe` instead of `ffmpegthumbnailer` (§5).
4. Clipboard: `CF_HDROP` instead of `text/uri-list` via wl-copy/xclip (§12).
5. Background mode: Win32 tray and `RegisterHotKey` instead of tray and D-Bus (§12.5, §13).
6. Child processes run with `CREATE_NO_WINDOW` (`internal/executil`).
7. SQLite build tag `sqlite_fts5` instead of `libsqlite3`.
8. No console mode at all: single GUI exe, log file only (§16).
9. Installer with bundled dependencies (new).
10. Custom media roots dialog and cleanup on remove (new, §15).
11. Docs and new code comments are in simple English. Old Russian comments in
    copied files stay until the file is touched.
12. Default `work_dirs` is `%USERPROFILE%\Pictures\memes` instead of the Linux
    author path.
13. `debug` GLib notes are dropped from the log (filter in `cmd/memer/main.go`).
14. Windows-only helpers added: `internal/executil`, `internal/tray`,
    `internal/winmsg`, `scripts/*`, `assets/memer.ico`, `cmd/memer/memer.rc`.

## Open questions / known gaps

1. Manual UI checks by the owner (see `[~]` items): Emoji labels (★ 🏷️ 🎵 📁),
   DPI scaling, roots dialog clicks, tag sidebar mouse menu, F2 dialog,
   viewer animation/audio, Ctrl+C paste in Telegram/Discord, tray menu,
   `Ctrl+Alt+M` press, `Esc` to tray, F5, Russian layout hotkeys.
2. Performance run on ~20k files was not done. Note: `probe.Probe` spawns
   `ffprobe` per new file, which is the main cost on a big first scan.
3. License check for bundled binaries (ffmpeg, GTK, GStreamer, MSVC runtime
   DLLs from MSYS2) was not done.
4. The app icon is built from `logo.svg` (the committed logo). `logo2.svg` is
   available if the owner prefers it.

## Phases

### Phase 0 — Copy and spec
- [x] Write `windows/PLAN.md`.
- [x] Record owner answers.
- [x] Copy `cmd/`, `internal/`, `go.mod`, `go.sum`, `logo.svg`, `logo2.svg`,
      `.gitignore` from `../linux/`.
- [x] Write `windows/AGENT.md` (§1–§16).
- [x] Write `windows/README.md`.
- [ ] Owner review of `AGENT.md` and `README.md`.

### Phase 1 — Build environment and skeleton
- [x] MSYS2 UCRT64 packages installed (gcc, pkgconf, gtk4, gobject-introspection,
      gstreamer, gst-plugins-base/good/bad/libav/rs, dav1d, libavif, libwebp,
      sqlite, go).
- [x] Go 1.27.5 available (`GOROOT=C:\msys64\ucrt64\lib\go`).
- [x] `scripts/env.ps1` (PATH, PKG_CONFIG_PATH, CGO_ENABLED, CC, GOROOT,
      GOTOOLCHAIN=local, GStreamer/GDK/GSettings paths).
- [x] Versions checked: gcc 16.2.0, pkg-config 3.0.11, gtk4 4.24.2,
      gstreamer 1.28.10, libavif 1.4.2, libwebpdemux 1.6.0, sqlite3 3.55.0.
- [x] Plugins checked: `gtk4paintablesink`, `playbin`, `wasapi2sink`, `wasapisink`.
- [x] gotk4 GTK4 window builds and opens on Windows 11 (real app run).
- [x] `go-sqlite3` cgo build with `-tags sqlite_fts5`; FTS5 + trigram verified.
- [x] Build and tests of the copy: `go build -tags sqlite_fts5 -ldflags
      "-H=windowsgui" -o bin/memer.exe ./cmd/memer`, `go test ./...`.
- [x] Logging to `%LOCALAPPDATA%\memer\memer.log`; no stdout.
- [x] `go vet ./...` clean.

### Phase 2 — Database layer
- [x] SQLite path: bundled amalgamation + `sqlite_fts5`.
- [x] `internal/db` DSN fixed for Windows (`path + "?_busy_timeout=5000"`).
- [x] `go test ./internal/db/` green (roundtrip, FTS5 trigram, triggers,
      MovePathByHash, orphans, tag merge, rating CHECK, last_copied_at,
      app_state, cascade, order/paging, ApplyFileEdit).
- [x] FTS5 search with Cyrillic text verified (`TestFTS5TrigramSubstring`,
      `TestSearchFTSSubstring`).

### Phase 3 — Hash, probe, sync
- [x] `internal/hash` unchanged, tests green.
- [x] `internal/probe`: ffprobe resolved next to exe then PATH; `CREATE_NO_WINDOW`.
- [x] `internal/syncer` Windows changes:
  - [x] `inWatchedDirs` / `pathUnderRoot` case-insensitive (tests).
  - [x] New subfolder added to watcher + its files indexed
        (`TestWatchReactiveNewSubfolder`).
  - [x] Rename/move resolved by hash (FullScan test).
  - [x] In-place change: meta refresh + new preview (same code as Linux).
  - [ ] Long path (>260 chars) check: not done.
- [x] Custom roots backend: `SetDirs`, `Dirs`, removal deletes rows + previews
      (`TestSetDirsAddAndRemoveRoot`, `TestSetDirsSameRootDifferentCase`).
- [x] `go test ./internal/syncer/` green.
- [x] Real run: scan stats and file count in the log; previews made by ffmpeg.

### Phase 4 — Thumbnails
- [x] `internal/thumbs`: `ffmpeg -y -v error -i <in> -frames:v 1 -vf
      "scale='min(300,iw)':-2" <out.png>`; verified on mp4 (real run).
- [x] Animated image fallback uses the same ffmpeg call.
- [x] ffmpeg resolved next to exe then PATH; child hidden.
- [x] Native decoders unchanged (png/jpg/gif/webp/avif).
- [x] Lazy generator, cache path, atomic write unchanged.
- [x] `go test ./internal/thumbs/` green; real run made 5 previews for 6 files
      (audio has none).

### Phase 5 — UI: window, masonry grid, roots dialog
- [x] `internal/layout` unchanged, tests green.
- [x] `internal/ui` copied.
- [x] Window opens on Windows 11 ("memer" title seen), focus in search entry
      (code unchanged from Linux).
- [x] Window/exe icon: `rsrc.syso` from `memer.rc` + `assets/memer.ico`
      (from `logo.svg`); `memer.ico` also next to the exe for the tray.
- [~] Fonts and emoji (★, 🏷️, 🎵, 📁): visual check by owner.
- [~] DPI scaling at 100% / 150%: check by owner.
- [~] CSS classes (.selected, .badge, .copied-flash, .audio, .suggest): visual check.
- [x] Run `memer.exe` without flags: window opens, no console, log written.
- [x] Media roots dialog (§15) implemented (`internal/ui/roots.go`), builds;
      [~] click check by owner.
- [x] `go test ./internal/ui/...` green (grid, anim, rename tests).

### Phase 6 — Search and tags
- [x] `internal/db/search.go`, autocomplete, sidebar copied.
- [x] Search parser tests green; FTS5 trigram + LIKE fallback on Windows.
- [~] Autocomplete popover, ↑/↓, Tab/Enter: check by owner.
- [~] Sidebar tag counts, click, right-click rename/delete: check by owner.
- [~] Russian layout (`Ctrl+F`, `Ctrl+B`): check by owner.

### Phase 7 — Rating and edit dialog
- [x] Rating hotkeys (1–9, 0), auto-advance, F2 dialog copied.
- [x] `renameOnDisk`: existing target refused, case-only rename via temp name
      (`TestRenameOnDisk`, `TestRenameOnDiskTargetExists`,
      `TestRenameOnDiskCaseOnly` green).
- [x] `TestApplyFileEdit` green.
- [~] Live check by keyboard: rating saved, F2 renames file on disk: owner.

### Phase 8 — Player and clipboard
- [x] `internal/player` copied; `TestNew` green (playbin + gtk4paintablesink).
- [x] Playback to EOS of a real mp4 with the sink attached to a GTK picture:
      `TestPlayToEndWithWindow` green (dev env and dist runtime).
- [x] Grid preview video starts and loops (seen in app log).
- [x] `Play` / `Stop` / `Close` work; no leak check on long runs ([ ] perf phase).
- [~] mkv/webm VP9, AV1, HEVC, audio output: check by owner with real files.
- [~] Viewer GIF/WebP/AVIF animation and static images: check by owner.
- [x] `internal/clipboard` rewritten with Win32 `CF_HDROP` (cgo wrappers),
      `Preferred DropEffect = copy`.
- [x] Clipboard tests green: payload layout (ASCII, Unicode, two files) and real
      round trip (`CopyFile` → `ReadPaths`).
- [~] Paste in Telegram Desktop and Discord: owner.
- [~] `last_copied_at` + `.copied-flash` on Ctrl+C: check by owner.

### Phase 9 — Persistence, full keymap, tray, hotkey
- [x] `app_state` persistence already in `window.go`: rating toggle, secondary
      sort, sidebar visibility (the sidebar has no drag resize, so width is
      not saved).
- [x] `F5` rescan + re-sort (`internal/ui/window.go` + `roots.Rescan`).
- [x] `Esc` hides the window to the tray (`hideWindow`).
- [x] Tray icon and menu Show/Hide/Quit implemented (`internal/tray`);
      `TestStartStop` green (real `Shell_NotifyIcon` + message loop).
- [x] Global hotkey `Ctrl+Alt+M` registered at start (no warning in the log).
- [~] Live press of `Ctrl+Alt+M`, tray menu clicks, `Esc` hide/show, new file
      appears while hidden: owner.
- [x] `Ctrl+B` / `F9`, `Ctrl+F`, `F2`, `Enter`, digits, `Ctrl+C` code same as Linux.

### Phase 10 — Performance, packaging, installer, docs
- [ ] Perf run on ~20k files (not done; see Open questions 2).
- [x] `scripts/build.ps1`: env + windres + `go build`.
- [x] `scripts/package.ps1`: `dist/` with exe, 183 DLLs, GStreamer plugins,
      gdk-pixbuf loaders + cache, GLib schemas, ffmpeg/ffprobe (265 MB).
      Tested `dist\memer.exe` with PATH without MSYS2: window, scan, previews,
      tray ok. Player test binary against dist runtime: green.
- [x] `installer.iss` + `scripts/installer.ps1`: `installer-out\memer-setup.exe`
      (71 MB). Tested: silent per-user install to a temp dir, installed exe runs
      with clean PATH, uninstall removes everything.
- [x] `windows/README.md` final notes.
- [ ] License check for bundled binaries.
- [ ] Final checklist fully marked.

### Final checklist
- [x] §1 stack: Go, GTK4 (gotk4), SQLite FTS5, GStreamer player, Win32
      clipboard, TOML config, fsnotify, xxh3, ffmpeg previews, GUI-subsystem exe.
- [x] §2 dependencies: installer ships everything; developer env documented.
- [x] §3 paths implemented and documented.
- [x] §4 schema: files, tags, file_tags, app_state, indexes (unchanged).
- [x] §5 formats and previews: still frame up to 300 px PNG via ffmpeg; audio has
      no preview; lazy generator (tests + real run).
- [x] §6 hash, watcher, full scan (tests + real run).
- [~] §7 UI: header, sidebar, masonry, rating badge, audio cards, status bar,
      roots dialog — visual check by owner.
- [x] §8 search: parser and SQL tests green.
- [~] §9 rating hotkeys and auto-advance: live check by owner.
- [~] §10 F2 dialog: live check by owner (rename logic tested).
- [~] §11 player: core playback tested; viewer formats and audio by owner.
- [~] §12 Ctrl+C: clipboard format tested; paste in apps by owner.
- [~] §12.5 Esc to tray, tray menu, hotkey: code and unit tests in place, live
      check by owner.
- [~] §13 full keymap: implemented, live check by owner.
- [ ] §14 performance on 20k files not run; cgo hygiene verified only by tests.
- [~] §15 custom media roots: backend tested, dialog click by owner.
- [x] §16 logging to file, 5 MB rotation, GLib noise filter.
- [x] Installer: download, run, app works with no extra dependencies.

## Change log
- 2026-12-15: initial Windows plan written.
- 2026-12-15 (revision 2): owner answers recorded. Phase 0 done: code copied,
  `AGENT.md` and `README.md` written.
- 2026-12-15 (revision 3, development):
  * MSYS2 UCRT64 toolchain + Go 1.27.5 installed; pacman mirrorlist switched to
    `mirrors.dotsrc.org` because the default redirector stalled; stale `db.lck`
    removed after a killed pacman.
  * Windows changes: paths, config (hotkey, Save, roots helpers), db DSN,
    probe/thumbs (ffmpeg + `CREATE_NO_WINDOW`), syncer (case-insensitive,
    subfolder watch fix, `SetDirs`), clipboard (Win32 CF_HDROP via cgo),
    `executil`, `tray` (tray icon + hotkey), `winmsg`, main (log file, filter,
    runtime env for dist, roots manager), ui (roots dialog, F5, Esc-to-tray,
    tray wiring, case-only rename), tests for all of it.
  * First Windows `go build` with gotk4 + GTK4 + GStreamer succeeded.
  * App run on Windows 11: scan 6 test files, 5 previews, window "memer", tray
    and hotkey started. `go test ./...` and `go vet ./...` green.
  * Real bug found and fixed: new subfolder events on Windows were never added
    to the watcher (`TestWatchReactiveNewSubfolder`).
  * Packaging: `dist/` (183 DLLs, 265 MB) + `memer-setup.exe` (71 MB, Inno
    Setup 6.7.3). Dist and installed copies verified with MSYS2 removed from
    PATH; installer silent install/uninstall tested.
  * Still pending: manual UI checks by owner, 20k perf run, license check.
- 2026-12-15 (revision 4, UI redesign discussion): owner rejected the GTK4 look.
  Recorded the redesign requirements: new layout (centered full-width search,
  tag/folder left, minimize/settings/close right above all, media in original
  aspect ratio, blurred+darkened strip over scrolling media), 2-color theme
  (text + background) with Material presets, Windows light/dark detection,
  Unbounded font, settings dialog (colors, font, media size, hotkey), left tag
  overlay panel with counts, in-window folder dialog, close/minimize/cancel
  exit dialog, tray open item. Frontend stack and open questions listed above;
  no code changes yet.
- 2026-12-15 (revision 5, redesign round 2): owner adds: no rounded corners
  anywhere; design is NOT Material Design (sharp + translucent); icon font in
  Unbounded style (candidate Material Symbols Sharp); second header row
  centered: sort text dropdown + ★ favorite to its right; bottom status bar
  removed; card rating badge to be redesigned; edit dialog as an in-app
  centered overlay (dim background, 0.3 s animation) with mockup layout
  (media preview left; имя, имя на диске, rating digits 1–10, тэги right);
  rating digits: selected = bold + 4 px, alpha 1.0, others alpha 0.75, 0.3 s
  transition; MKV actually works in current Chromium (owner challenged the
  chat claim; verified `media/base/mime_util_internal.cc` has
  `video/matroska`/`video/x-matroska`, Chromium 145+ per caniuse issue #7347);
  MOV is still not in Chromium MIME list (plan: ffmpeg remux to MP4);
  HEVC needs the Windows HEVC extension (native fallback/transcode).
- 2026-12-15 (revision 6, redesign round 3): owner confirms WebView2 + Wails v3
  and asks for a RAM optimization plan (recorded: one environment/window,
  MemoryUsageTargetLevel=Low + TrySuspend when hidden to tray, virtualized
  masonry, lazy 300px thumbnails, paged small IPC payloads, CSS animations,
  asset handler instead of base64, measure with Task Manager/DevTools).
  Decisions: tag panel keeps right-click menu; tag click appends `#tag `;
  media size = columns count 1–32 default 6; themes from Open Color: 9 presets
  (4 light + 5 dark, 2 full black) in a 3×3 grid of two-color split tiles with
  a checkbox on the left, applied on click, plus 2 custom color inputs below.
  Icons: Material Symbols Sharp rejected; candidates rendered to
  `assets/icon-candidates.png` (Phosphor Bold, Remix Icon, Tabler Icons,
  Segoe Fluent Icons); pick pending. Video: MKV works in `<video>`; MOV —
  ffmpeg remux; HEVC — native GStreamer fallback (transcode is slow, not
  recommended). Open questions updated above.
- 2026-12-15 (revision 7, redesign round 4): icons = Tabler Icons; MOV remux
  confirmed; HEVC GStreamer child-window fallback confirmed; Open Color 9-pair
  proposal confirmed; rating badge = digit + ★ bottom-right, 8 px; edit dialog
  buttons at the bottom center (Отмена left, Сохранить right); selected rating
  digit = inverted chip with border, +4 px, unselected alpha 0.75; WebView2 COM
  memory bridge approved. Remaining: media-size control type, edit-dialog left
  preview static/live, double-check of the inverted digit look. No code
  changes yet.
- 2026-12-15 (revision 8): final answers — media size = slider; selected
  rating digit = NO square: digit color = background color, 1 px outline in
  the text color, +4 px, bold; unselected alpha 0.75; preview static. All
  redesign questions closed; phases R0–R10 added; implementation started at R1.
- 2026-12-16 (goal round 1, R1): Wails v3.1.0 CLI installed; go.mod gains
  wails v3.1.0 + deps; root `main.go` (Wails app, `frontend/` embedded, bindings
  via `wails3 generate bindings -b`, no npm); shared startup moved to
  `internal/backend` (logging, config, DB, scan, watcher, roots, runtime env);
  `cmd/memer` GTK fallback now uses the shared backend; verified real run:
  scan 2 files, 2 thumbnails, WebView2 159.0.4402.55, JS ping ok. Root build
  needs `-tags sqlite_fts5`. Removed unused vendored runtime.
- 2026-12-16 (goal round 2, R2): API service + assets + tray/hotkey done.
  Config gains UI fields (theme, colors, font, columns, rating_first, sort);
  backend gains Settings/SaveSettings and ApplyEdit/RenameOnDisk; new
  internal/systemtheme; Api with 17 bound methods; assets.go serves
  /thumb and /media; Wails SystemTray + GlobalShortcut replace internal/tray
  in the new entry; backend.OnChange emits "changed". Verified live from JS
  (SystemTheme/ListFiles/AppInfo + /thumb requests) and all tests green.
  Found: an orphaned GTK fallback process kept the Ctrl+Alt+M hotkey bound
  (killed; registration then succeeded).
- 2026-12-16 (goal round 3, R3): frontend scaffold done. Bundled Unbounded
  variable font and Tabler icons webfont (+23-icon CSS); themes.js with 9
  Open Color presets; style.css rebuilt around --bg/--fg/--font with sharp
  corners, blurred translucent strip; index.html header per mockup; app.js:
  theme resolution (preset/custom/system), settings overlay (3×3 theme tiles
  with checkbox + split swatch, custom colors, font, media-size slider,
  hotkey, auto-advance), masonry grid by columns with original aspect ratio,
  audio cards, rating badge 8 px, sort menu, ★ toggle, search, window
  minimize/hide. Verified by running and screenshot (assets/ui-screenshot-r3.png).
- 2026-12-16 (goal round 4, R4): frameless window (no native title bar;
  strip drags via --wails-draggable; double-click maximize; runtime resize
  edges); virtualized masonry (only viewport ±600 px in DOM), infinite scroll
  page 50, lazy images, keyboard map wired (arrows/Home/End/digits/Ctrl+C/
  Esc/F5/Ctrl+F; hooks for R5–R7); probe fast path for png/jpg/gif (120-image
  scan 8.4 s → 0.16 s) + test. Verified on 120 generated images; screenshot
  assets/ui-screenshot-r4.png.
- 2026-12-16 (goal round 5, R5): overlays done. `Api.PickFolder` (Wails native
  folder dialog, returns [dir, ok]); tag panel with counts, click appends
  `#tag `, right-click rename/delete, rename dialog; roots overlay with
  Удалить/Добавить папку…/Перескан/Закрыть; exit dialog Отмена/Свернуть/Закрыть;
  tray already did Показать/Скрыть/Выход. Dev hash helper MEMER_UI_HASH.
  Verified panels by screenshots (assets/ui-screenshot-r5-*.png); tests green.
- 2026-12-16 (goal round 6, R6): edit dialog overlay done. CSS for the edit
  panel (preview, fields, rate digits, suggestions, error line, actions);
  selected rating digit: transparent fill = bg, 1 px stroke = fg, +4 px,
  bold, 0.3 s transition; unselected opacity 0.75. Autocomplete dropdown
  (debounce 100 ms, ArrowUp/Down/Tab/Enter, mouse insert). Enter saves,
  Esc closes (global key handler), click on selected digit clears to 0.
  Dev helpers: `MEMER_UI_HASH=edit|editsuggest` and `MEMER_CDP_PORT=9222`
  (Wails `AdditionalBrowserArgs --remote-debugging-port`), so tests can run
  JS in the real window via `Runtime.evaluate`. Verified in a real run with
  seeded DB (12 png): save display name/rating 8/tags → DB updated, card
  badge "8 ★"; rename on disk; existing target error; suggestion list.
  Note: PowerShell `Set-Content -Encoding UTF8` adds a BOM — TOML parser
  rejects it (config.toml must be written without BOM). go test green.
- 2026-12-16 (goal round 7, R7): viewer and playback done. Backend:
  `RemuxMP4` (ffmpeg stream copy → AAC audio → H.264 fallback, single-flight,
  cache `<cache>/remux/<hash>.mp4`), `/play/<id>` asset route (MOV remux,
  others as-is); `internal/nativeplayer` (cgo, GStreamer playbin +
  d3d11videosink with GstVideoOverlay HWND, Win32 child window with
  WS_EX_NOACTIVATE, swallows mouse, 150 ms fit/z-order tick, bus error log);
  `Api.OpenNative`/`Api.CloseNative` run on the Wails main thread via
  `application.InvokeSyncWithError`; tray/hotkey hide closes the native
  player. Frontend: fullscreen viewer (img/video/audio, controls, error →
  native fallback, ←/→, Enter/Esc, Ctrl+C, click closes), `#viewer` dev
  hash, grid preview for selected video/animated cards. Verified with
  generated clips (mp4/mkv/mov/hevc, gif/webp): all played, remux cache
  file 199817 B, native child window captured by PrintWindow showing the
  HEVC test pattern, gif grid preview; go test and vet green.
- 2026-12-16 (goal round 8, R8): RAM optimizations done.
  `internal/webviewmem`: reflection walk WebviewWindow.impl → chromium →
  webview, QueryInterface for ICoreWebView2_19 ({6921f954-79b0-437f-a9-97-
  c85811897c68}), slot 120 put_MemoryUsageTargetLevel; Low on WindowHide
  (and on navigation completed while hidden), Normal on WindowShow.
  TrySuspend/Resume (ICoreWebView2_3, slots 68/69, COM completion handler)
  was built, verified ("webview suspended" / "webview resumed
  suspended=0") and then dropped: the process tree fell only 4 MB (414 →
  410 MB) and the page stops running; docs advise not to mix the two.
  Dev helpers MEMER_TEST_HIDE_MS/MEMER_TEST_SHOW_MS added to main.go.
  Measured process tree (WorkingSetSize sum, memer-next + msedgewebview2
  children): visible 415.5 MB → hidden 338.4 MB (renderer 79.8 → 2.9) →
  shown 373 MB (renderer 28.9); JS alive after resume (18 cards). JS
  visibilitychange now reloads the list. go test + vet green.
- 2026-12-16 (goal round 9, R9): packaging and docs done. `scripts/build.ps1`
  builds the Wails exe as `bin\memer.exe` with `rsrc.syso` icon and
  `-H=windowsgui`; `scripts/package.ps1` rebuilt for the WebView2 app: no GTK,
  no gdk-pixbuf loaders, no GLib schemas; GStreamer fallback set is 25 plugins
  with `libgstd3d11.dll` (no `libgstgtk4.dll`) + scanner; DLL closure via
  objdump. dist: 164 DLLs, 233.3 MB; `installer-out/memer-setup.exe` 67.4 MB
  (old 74.5 MB). Verified `dist\memer.exe` with PATH=System32 only: window,
  18 files, /play, OpenNative(HEVC) → `MemerNativeVideo` 1200x761 with the
  HEVC test pattern (PrintWindow), no log errors. README.md and AGENT.md
  updated for the WebView2/Wails UI, themes, viewer, edit dialog, memory
  bridge, new layout and dev helpers. Deleted stale bin/memer-next.exe.
  Installer not run here (owner check in R10).
- 2026-12-16 (owner feedback, UI polish): search is focused at start and
  arrows move the grid selection also while the search box is focused; Ctrl+C
  copies the selected file even in the search box and hides the app right
  after the copy; Space copies too (types a space in a non-empty search box;
  copies when the search box is empty) and hides the app; rating badge 16 px
  (was 8); selected card grows 5% in 0.1 s in addition to the outline; cards
  fly in from 50 px below in 0.1 s after a reload/search; sort menu slides
  down in 0.3 s; scrollbars hidden everywhere; settings rebuilt: sections
  Цвета/Шрифт/Сетка/Бинд/Поведение, 32 px preset tiles without text names,
  custom square checkboxes and slider, plain color swatches without a frame,
  font list of all installed fonts (new `Api.Fonts`, GDI enumeration, 554
  families here), hotkey capture field (click, press+release keys, Esc
  cancels; Wails accelerator names via e.code), auto-advance relabelled
  `Автопереход после оценки`, default columns 5, visible grid re-renders at
  once on every column step (paintNow re-applies positions to existing
  cards), 0.3 s color-change animation (html.theme-anim), 0.3 s overlay close
  animation. Verified via WebView2 CDP and screenshots: activeElement=search,
  arrows select 1→12→10, Ctrl+C copied pic6 + window hidden, Space copied and
  hid, badge 16 px, transform matrix(1.05) + 0.1 s, card-in animation,
  overlay closing class → hidden after 450 ms, config saved columns=9/theme,
  hotkey Ctrl+B capture saved, color input border 0, 554 fonts listed.
  go test/vet green; dist and memer-setup.exe rebuilt (67.4 MB).
- 2026-12-16 (owner feedback 2): search keeps focus after every show from
  tray/hotkey (Go `shown` event on showWindow + JS window focus + `focusSearch`
  helper; closing an overlay also returns focus); the selected card is always
  kept valid after reload (index 0 / clamp) so copy never silently does
  nothing; Enter now opens the viewer while the search box is focused; `/`
  focuses and selects the search line; Space copies also when the search text
  is selected (otherwise a normal space); Ctrl+C still copies while focused.
  Search: plain words (no `#`) match tag names too (FTS/LIKE names OR tag LIKE);
  new test TestSearchPlainWordMatchesTags, short-token test updated. Settings:
  two tabs `Как пользоваться` (left) / `Настройки` (right) with 0.3 s opacity
  ease-in-out switch; help tab lists bindings and the search note. Custom
  color swatches get a 1 px border in the opposite color. `★` star is now an
  inline SVG: outline off, filled currentColor on. Search line has an
  underline. Selected rating digit: filled text color, 26 px, bold, 2 px
  bottom border only (was hollow bg fill). Edit label `тэги (через пробел)`.
  Media volume 50% (HTML video/audio + native playbin). Verified via CDP:
  focus restored after timer hide/show, Space copy with selected search text,
  Ctrl+C focused, tag search returns card without `#`, star fill none→white,
  rating digit 26px/bottom border, video volume 0.5, tabs/help rows/footer,
  swatch borders opposite colors, `/` selects text. go test/vet green; dist
  and installer rebuilt.
- 2026-12-16 (owner feedback 3): sort menu second click on the current item
  reverses the order — `Order.Reverse` in db (flips the secondary key
  direction), `sort_reverse` in config.toml, `sortReverse` in SettingsDTO,
  `Api.ListFiles` gains a `sortReverse` argument (bindings regenerated), the
  sort button arrow flips (`#sort-btn.reverse`), current menu item is
  highlighted; new db test checks name reverse (b.png, a.png). Rating digits
  1–9/0 now run before the typing guard, so they rate the selected card and
  auto-advance even while the search box is focused (digit not typed into the
  search); `ratingDigit` accepts e.key digits and e.code Digit/Numpad. All
  letter shortcuts use the physical key (`e.code === "KeyC|KeyF|KeyB"`, `/`
  via `Slash`), so Ctrl+C / Ctrl+F / Ctrl+B / `/` work on a Russian layout.
  Verified via CDP on .tmp4 (6 png): Digit3 while search focused rated id1=3
  and advanced selection 1→2 with search value empty; Russian layout
  Ctrl+B (key "и", code KeyB) opened the tag panel, Esc closed it; Russian
  Ctrl+C (key "с", code KeyC) copied pic4.png, hid the window, updated
  last_copied_at; sort by name → first card id1, second click → reverse
  class + first card id6, config sort=2 sort_reverse=true. go test/vet
  green; dist and installer rebuilt.
- 2026-12-27 (owner feedback 4, filter window): digits pressed in the search
  box are typed into the query again (rating keys moved below the typing
  guard; applyRating still works when the search box is not focused). New
  funnel button right of the folder button opens the `Фильтрация новых`
  overlay: `Api.FilterQueue` lists files with rating 0, no tags and no display
  name (newest first). Layout per the owner's mockup: `название` top-left,
  `оценка` top-right, `медиа` bottom-left, `тэги` bottom-right; grey sector
  numbers 1–4 sit in the inner corner of each zone and grow for the active
  one. Tab/Shift+Tab cycle sectors 1 names, 2 rating, 3 tags, 4 media
  switching (←/→). Names: display name input + filename input + checkbox
  `менять название и у файла` (Ctrl+R); filename is read-only until the
  checkbox is on and mirrors `<display>.<ext>`; `Api.EditFileUnique` renames
  with auto suffix 1,2,… before the extension (`RenameOnDiskUnique`; old
  `EditFile` still refuses taken names); note shows the used name. Tags:
  `SuggestTags` with ↑↓, Enter attaches the picked suggestion or creates the
  typed tag; attached draft tags listed below in a smaller font; click or
  Backspace on empty input removes. Rating zone: click, digits 1–9/0, ←/→,
  Backspace clears. Media zone previews img/video/audio; ←/→ switch after
  saving the current draft. Esc / ✕ / `Готово` save and close; `Сохранить`
  saves in place. `FileDTO` gains `customName` (real display_name, no
  fallback) so untouched files keep an empty name field. New tests:
  `TestFilterQueueOnlyUntouched`, `TestRenameOnDiskUnique`,
  `TestApplyEditUniqueName` — green. CDP run on .tmp5: queue 5 of 7 (rated and
  tagged excluded), Tab → rating → digit 5, tags `кот`/`новый` attached,
  switching saved rating 5 + 2 tags, collision rename display `taken` →
  taken2.png with note, Esc closed and reloaded, digit in focused search not
  prevented (typed into the query). Docs and the help tab updated; dist and
  installer rebuilt.
- 2026-12-27 (owner feedback 5, filter window polish): head has no title text
  — only the centered `N / total` counter and the ✕ at the right. Layout
  rebuilt into two independent flex columns: left = names (compact, two fields
  in one row) + media preview (fills), right = rating (one line: sector
  number, the word `Оценка` and digits 1–10 beside it) + tags (fills). Sector
  numbers grey 20 px, active 30 px; the tags title is shifted right of number
  3 (no overlap). Rename checkbox is ON by default; filename input is
  editable; when there is no custom display name the display field is
  prefilled with the filename so its text is fully selected (initial open and
  after every switch); ↑/↓ in sector 1 move between display name and filename
  and select all text. Tab order: 1 → 2 → 3 → switch to next media → back to
  sector 1 with the name fully selected; Shift+Tab from sector 1 goes to the
  previous media. Every switch saves all fields via EditFileUnique (verified:
  display `мем`, filename мем.png, rating 7, tag `тест` persisted after Tab).
  The save/done buttons were removed; Esc / ✕ save and close. Grid card entry
  animation is now 0.24 s cubic-bezier(0.16, 1, 0.3, 1) with opacity fade
  (was 0.1 s ease). fwGo failure returns to sector 1 (error note);
  end-of-queue shows a note. Verified via CDP on .tmp6 (5 png): active display
  two.png selected [0,7,7], cbx on, fn readOnly false, ArrowDown focused
  filename selected [0,7,7], typed display `мем` → fn `мем.png`, Tab →
  rating digit 7, Tab → tags, Enter tag, Tab → count 2/5, zone names active
  with three.png selected [0,9,9], DB row updated (мем.png, 7, tag тест);
  Shift+Tab → back 1/5 display `мем` selected; Esc closed; card-in timing
  cubic-bezier(0.16, 1, 0.3, 1) 0.24 s. go test/vet green; dist and installer
  rebuilt; pushed.
- 2026-12-27 (owner feedback 6): tag suggestion list did not scroll when
  arrowing below the visible part. New helper `scrollSuggestIntoView(sel, box)`
  is called at the end of `fwRenderSuggest` and of the F2 dialog's
  `renderSuggest`; it adjusts `box.scrollTop` so the `.suggest-item.sel` row is
  inside the box (the list is rebuilt on every arrow, so the position has to be
  restored each time). Verified via CDP on .tmp7 (20 tags tag01..tag20, 15
  suggestions, list 420 px in a 188 px box): 12 × ArrowDown → scrollTop 147,
  selected #tag12 visible at the bottom; F2 dialog (10 suggestions, 280 px in
  178 px): 8 × ArrowDown → scrollTop 45, selected #tag08 visible. go test/vet
  green; dist and installer rebuilt; pushed.
