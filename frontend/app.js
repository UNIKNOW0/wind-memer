import { Api } from "./bindings/github.com/fosio/memer/index.js";
import { Events, Window } from "/wails/runtime.js";
import { THEMES, themeByID, DEFAULT_LIGHT_ID, DEFAULT_DARK_ID } from "./themes.js";

const SORT_LABELS = ["недавно скопированные", "новые файлы", "по имени", "по размеру"];
const GAP = 16;
const PAGE = 50;
const OVERSCAN = 600; // px above/below the viewport kept in the DOM

const state = {
  settings: null,
  system: "dark",
  files: [],
  hasMore: false,
  loading: false,
  selectedIndex: -1,
  positions: [],
  cols: 1,
  colW: 100,
  indexById: new Map(),
  elements: new Map(),
  paintQueued: false,
  enterUntil: 0,
};

const $ = (id) => document.getElementById(id);
const els = {
  strip: $("strip"),
  search: $("search"),
  sortBtn: $("sort-btn"),
  sortLabel: $("sort-label"),
  sortMenu: $("sort-menu"),
  fav: $("btn-fav"),
  overlay: $("overlay"),
  grid: $("grid"),
  btnMin: $("btn-min"),
  btnSettings: $("btn-settings"),
  btnClose: $("btn-close"),
  btnTags: $("btn-tags"),
  btnRoots: $("btn-roots"),
  btnFilter: $("btn-filter"),
  tagPanel: $("tag-panel"),
};

// ---------- theme ----------

function resolveColors() {
  const s = state.settings;
  if (s.themeId) {
    const t = themeByID(s.themeId);
    if (t) return { bg: s.bgColor || t.bg, fg: s.textColor || t.fg, theme: t };
  }
  if (s.bgColor && s.textColor) {
    return { bg: s.bgColor, fg: s.textColor, theme: null };
  }
  const id = state.system === "light" ? DEFAULT_LIGHT_ID : DEFAULT_DARK_ID;
  const t = themeByID(id) || THEMES[0];
  return { bg: t.bg, fg: t.fg, theme: t };
}

let themeAnimTimer = 0;
function applyTheme() {
  const c = resolveColors();
  const html = document.documentElement;
  const root = html.style;
  // Smooth 0.3 s color change on every theme switch (CSS .theme-anim).
  html.classList.add("theme-anim");
  clearTimeout(themeAnimTimer);
  themeAnimTimer = setTimeout(() => html.classList.remove("theme-anim"), 350);
  root.setProperty("--bg", c.bg);
  root.setProperty("--fg", c.fg);
  const font = (state.settings.font || "Unbounded").trim() || "Unbounded";
  root.setProperty("--font", `"${font}"`);
}

let saveTimer = 0;
function saveSoon() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(saveSettings, 250);
}

async function saveSettings() {
  try {
    state.settings = await Api.SaveSettings({ ...state.settings });
    applyTheme();
    markThemes();
  } catch (err) {
    console.error("save settings:", err);
  }
}

// ---------- list, layout, virtualization ----------

let reloadTimer = 0;
function reloadSoon() {
  clearTimeout(reloadTimer);
  reloadTimer = setTimeout(reload, 150);
}

function searchQuery() {
  return els.search.value.trim();
}

async function reload() {
  const s = state.settings;
  try {
    const res = await Api.ListFiles(searchQuery(), s.ratingFirst, s.sort, !!s.sortReverse, PAGE, 0);
    state.files = res.files || [];
    state.hasMore = !!res.hasMore;
    if (state.files.length === 0) state.selectedIndex = -1;
    else if (state.selectedIndex < 0) state.selectedIndex = 0;
    else if (state.selectedIndex >= state.files.length) state.selectedIndex = state.files.length - 1;
    state.elements.clear();
    els.grid.innerHTML = "";
    state.enterUntil = performance.now() + 200;
    computeLayout();
    paint();
    maybeLoadMore();
  } catch (err) {
    console.error("list files:", err);
  }
}

async function loadMore() {
  if (state.loading || !state.hasMore) return;
  state.loading = true;
  try {
    const s = state.settings;
    const res = await Api.ListFiles(searchQuery(), s.ratingFirst, s.sort, !!s.sortReverse, PAGE, state.files.length);
    const more = res.files || [];
    if (more.length > 0) {
      state.files.push(...more);
      computeLayout();
      paint();
    }
    state.hasMore = !!res.hasMore;
  } catch (err) {
    console.error("load more:", err);
  } finally {
    state.loading = false;
  }
}

function maybeLoadMore() {
  if (state.loading || !state.hasMore) return;
  const doc = document.documentElement;
  if (window.innerHeight + window.scrollY > doc.scrollHeight - 900) {
    loadMore();
  }
}

function cardHeight(f, colW) {
  if (f.mediaType === "audio") return 96;
  if (f.width > 0 && f.height > 0) {
    const h = (colW * f.height) / f.width;
    return Math.max(48, Math.min(800, h));
  }
  return (colW * 9) / 16;
}

function fmtDuration(sec) {
  if (!sec || sec <= 0) return "";
  const s = Math.round(sec);
  const m = Math.floor(s / 60);
  return `${m}:${String(s % 60).padStart(2, "0")}`;
}

// Greedy masonry positions for all loaded files; only visible cards get DOM nodes.
function computeLayout() {
  const W = els.grid.clientWidth || window.innerWidth - 32;
  const cols = Math.min(32, Math.max(1, state.settings.columns || 5));
  const colW = (W - GAP * (cols - 1)) / cols;
  const heights = new Array(cols).fill(0);
  const positions = new Array(state.files.length);
  state.indexById.clear();

  for (let i = 0; i < state.files.length; i++) {
    const f = state.files[i];
    const h = cardHeight(f, colW);
    let col = 0;
    for (let c = 1; c < cols; c++) {
      if (heights[c] < heights[col]) col = c;
    }
    positions[i] = {
      x: Math.round(col * (colW + GAP)),
      y: Math.round(heights[col]),
      w: Math.round(colW),
      h: Math.round(h),
      col,
    };
    heights[col] += h + GAP;
    state.indexById.set(f.id, i);
  }

  state.cols = cols;
  state.colW = colW;
  state.positions = positions;
  els.grid.style.height = Math.round(positions.length ? Math.max(...heights) : 0) + "px";
}

function buildCard(f) {
  const card = document.createElement("div");
  card.className = "card" + (f.mediaType === "audio" ? " audio" : "");
  card.dataset.id = f.id;

  if (f.mediaType === "audio") {
    const name = document.createElement("div");
    name.className = "audio-name";
    name.textContent = f.name;
    const meta = document.createElement("div");
    meta.className = "audio-meta";
    const icon = document.createElement("i");
    icon.className = "ti-music";
    const dur = document.createElement("span");
    dur.textContent = fmtDuration(f.duration);
    meta.append(icon, dur);
    card.append(name, meta);
  } else {
    const img = document.createElement("img");
    img.src = f.thumbUrl || f.mediaUrl;
    img.loading = "lazy";
    img.decoding = "async";
    img.draggable = false;
    img.alt = "";
    card.appendChild(img);
  }

  if (f.rating > 0) {
    card.appendChild(makeBadge(f.rating));
  }

  card.addEventListener("click", () => {
    selectIndex(state.indexById.get(f.id));
  });
  card.addEventListener("contextmenu", (e) => {
    e.preventDefault();
    selectIndex(state.indexById.get(f.id));
    openEditorSelected();
  });
  if (performance.now() < state.enterUntil) {
    card.classList.add("card-enter");
  }
  return card;
}

function makeBadge(rating) {
  const badge = document.createElement("span");
  badge.className = "badge";
  badge.textContent = String(rating) + " ";
  const star = document.createElement("i");
  star.className = "ti-star";
  badge.appendChild(star);
  return badge;
}

function paint() {
  if (state.paintQueued) return;
  state.paintQueued = true;
  requestAnimationFrame(() => {
    state.paintQueued = false;
    paintNow();
  });
}

function paintNow() {
  const scrollY = window.scrollY;
  const gridTop = els.grid.getBoundingClientRect().top + scrollY;
  const viewTop = scrollY - OVERSCAN - gridTop;
  const viewBot = scrollY + window.innerHeight + OVERSCAN - gridTop;
  const seen = new Set();

  for (let i = 0; i < state.positions.length; i++) {
    const p = state.positions[i];
    if (p.y + p.h < viewTop || p.y > viewBot) continue;
    const f = state.files[i];
    seen.add(f.id);
    let el = state.elements.get(f.id);
    if (!el) {
      el = buildCard(f);
      state.elements.set(f.id, el);
      els.grid.appendChild(el);
    }
    // Always apply the current layout, so a column/size change re-renders
    // the visible cards at once instead of waiting for a scroll.
    el.style.left = p.x + "px";
    el.style.top = p.y + "px";
    el.style.width = p.w + "px";
    el.style.height = p.h + "px";
    el.classList.toggle("selected", i === state.selectedIndex);
    syncCardPreview(el, f, i === state.selectedIndex);
  }

  for (const [id, el] of state.elements) {
    if (!seen.has(id)) {
      el.remove();
      state.elements.delete(id);
    }
  }
}

function refreshBadge(index) {
  const f = state.files[index];
  if (!f) return;
  const el = state.elements.get(f.id);
  if (!el) return;
  const old = el.querySelector(".badge");
  if (old) old.remove();
  if (f.rating > 0) el.appendChild(makeBadge(f.rating));
}

// ---------- selection and keyboard ----------

function selectIndex(i, opts = {}) {
  if (i < 0 || i >= state.files.length) return;
  state.selectedIndex = i;
  for (const [id, el] of state.elements) {
    const idx = state.indexById.get(id);
    const on = idx === i;
    el.classList.toggle("selected", on);
    syncCardPreview(el, state.files[idx], on);
  }
  if (opts.scroll !== false) scrollCardIntoView(i);
  paint();
  if (i >= state.files.length - 6) maybeLoadMore();
}

function scrollCardIntoView(i) {
  const p = state.positions[i];
  if (!p) return;
  const gridTop = els.grid.getBoundingClientRect().top + window.scrollY;
  const top = gridTop + p.y;
  const bottom = top + p.h;
  const topLimit = window.scrollY + 132;
  const bottomLimit = window.scrollY + window.innerHeight - 20;
  if (top < topLimit) {
    window.scrollTo(0, Math.max(0, top - 150));
  } else if (bottom > bottomLimit) {
    window.scrollTo(0, bottom - window.innerHeight + 30);
  }
}

function moveSelection(dx, dy) {
  const n = state.files.length;
  if (n === 0) return;
  if (state.selectedIndex < 0) {
    selectIndex(0);
    return;
  }
  const cur = state.positions[state.selectedIndex];
  if (!cur) return;
  let best = -1;
  let bestScore = Infinity;

  for (let i = 0; i < n; i++) {
    if (i === state.selectedIndex) continue;
    const p = state.positions[i];
    if (dx !== 0) {
      if (p.col !== cur.col + dx) continue;
      const score = Math.abs(p.y - cur.y);
      if (score < bestScore) {
        best = i;
        bestScore = score;
      }
    } else {
      if (p.col !== cur.col) continue;
      const diff = p.y - cur.y;
      if (dy > 0 ? diff > 0 : diff < 0) {
        const score = Math.abs(diff);
        if (score < bestScore) {
          best = i;
          bestScore = score;
        }
      }
    }
  }
  if (best >= 0) selectIndex(best);
}

async function applyRating(rating) {
  const i = state.selectedIndex;
  if (i < 0 || i >= state.files.length) return;
  const f = state.files[i];
  try {
    await Api.SetRating(f.id, rating);
    f.rating = rating;
    refreshBadge(i);
    if (state.settings.autoAdvance && state.files.length > 1) {
      selectIndex((i + 1) % state.files.length);
    }
  } catch (err) {
    console.error("set rating:", err);
  }
}

async function copySelected() {
  const i = state.selectedIndex;
  if (i < 0) return;
  const f = state.files[i];
  try {
    await Api.CopyFile(f.id);
    const el = state.elements.get(f.id);
    if (el) {
      el.classList.add("copied-flash");
      setTimeout(() => el.classList.remove("copied-flash"), 400);
    }
    // Copied: hide the app at once (back to the tray).
    Window.Hide();
  } catch (err) {
    console.error("copy:", err);
  }
}

// ---------- R7: viewer ----------

let viewerEl = null;
const viewer = { open: false, index: -1, native: false };

function playUrl(f) {
  return `/play/${f.id}`;
}

function ensureViewer() {
  if (viewerEl) return viewerEl;
  viewerEl = document.createElement("div");
  viewerEl.id = "viewer";
  viewerEl.className = "viewer";
  viewerEl.hidden = true;
  viewerEl.addEventListener("click", (e) => {
    if (e.target === viewerEl || e.target.tagName === "IMG") closeViewer();
  });
  document.body.appendChild(viewerEl);
  return viewerEl;
}

function openViewerSelected() {
  if (viewer.open) {
    closeViewer();
    return;
  }
  if (state.selectedIndex >= 0) openViewer(state.selectedIndex);
}

function openViewer(index) {
  const f = state.files[index];
  if (!f) return;
  ensureViewer();
  viewer.open = true;
  viewer.index = index;
  viewer.native = false;
  viewerEl.hidden = false;
  renderViewer(f);
}

function renderViewer(f) {
  viewerEl.innerHTML = "";
  viewerEl._media = null;
  if (f.mediaType === "audio") {
    const box = document.createElement("div");
    box.className = "viewer-audio";
    const nm = document.createElement("div");
    nm.className = "viewer-name";
    nm.textContent = f.name;
    const a = document.createElement("audio");
    a.controls = true;
    a.autoplay = true;
    a.volume = 0.5;
    a.src = f.mediaUrl;
    box.append(nm, a);
    viewerEl.appendChild(box);
    viewerEl._media = a;
    return;
  }
  if (f.mediaType === "video") {
    const v = document.createElement("video");
    v.controls = true;
    v.autoplay = true;
    v.playsInline = true;
    v.preload = "auto";
    v.poster = f.thumbUrl || "";
    v.volume = 0.5;
    v.src = playUrl(f);
    v.addEventListener("error", () => startNativeVideo(f));
    viewerEl.appendChild(v);
    viewerEl._media = v;
    return;
  }
  const img = document.createElement("img");
  img.src = f.mediaUrl;
  img.alt = "";
  img.draggable = false;
  viewerEl.appendChild(img);
  viewerEl._media = img;
}

function stopViewerMedia() {
  const m = viewerEl && viewerEl._media;
  if (m && m.tagName !== "IMG") {
    m.pause();
    m.removeAttribute("src");
    m.load();
  }
  if (viewerEl) viewerEl._media = null;
}

async function startNativeVideo(f) {
  viewerEl.innerHTML = "";
  viewerEl._media = null;
  const ph = document.createElement("div");
  ph.className = "viewer-native";
  const nm = document.createElement("div");
  nm.className = "viewer-name";
  nm.textContent = f.name;
  ph.appendChild(nm);
  viewerEl.appendChild(ph);
  try {
    await Api.OpenNative(f.id);
    viewer.native = true;
  } catch (err) {
    console.error("native video:", err);
    nm.textContent = "Не удалось воспроизвести: " + String(err).replace(/^\w*Error:\s*/, "");
  }
}

async function stopNativeVideo() {
  if (!viewer.native) return;
  viewer.native = false;
  try {
    await Api.CloseNative();
  } catch (err) {
    console.error("close native:", err);
  }
}

function closeViewer() {
  if (!viewer.open) return;
  viewer.open = false;
  stopViewerMedia();
  if (viewerEl) {
    viewerEl.hidden = true;
    viewerEl.innerHTML = "";
  }
  stopNativeVideo();
}

function viewerMove(dx) {
  if (!viewer.open) return;
  const i = viewer.index + dx;
  if (i < 0 || i >= state.files.length) return;
  viewer.index = i;
  selectIndex(i, { scroll: false });
  stopViewerMedia();
  if (viewer.native) stopNativeVideo();
  renderViewer(state.files[i]);
}

// Selected video/animated cards play a small preview in the grid.
function syncCardPreview(el, f, on) {
  if (!el || !f) return;
  if (f.mediaType !== "video" && f.mediaType !== "animated_image") return;
  const existing = el.querySelector(".card-preview");
  const img = el.querySelector("img");
  if (!on) {
    if (existing) existing.remove();
    if (img && img.dataset.thumb) {
      img.src = img.dataset.thumb;
      delete img.dataset.thumb;
    }
    return;
  }
  if (f.previewFailed) return;
  if (f.mediaType === "animated_image") {
    if (img) {
      if (!img.dataset.thumb) img.dataset.thumb = img.getAttribute("src") || "";
      if (img.getAttribute("src") !== f.mediaUrl) img.src = f.mediaUrl;
    }
    return;
  }
  if (existing) return;
  const v = document.createElement("video");
  v.className = "card-preview";
  v.muted = true;
  v.loop = true;
  v.autoplay = true;
  v.playsInline = true;
  v.preload = "metadata";
  v.poster = f.thumbUrl || "";
  v.src = playUrl(f);
  v.addEventListener("error", () => {
    f.previewFailed = true;
    v.remove();
  });
  el.appendChild(v);
}

// ---------- R6: edit dialog overlay ----------

function openEditorSelected() {
  const f = state.files[state.selectedIndex];
  if (!f) return;
  openEditor(f.id);
}

function applyEditedFile(updated) {
  const i = state.indexById.get(updated.id);
  if (i === undefined) {
    reload();
    return;
  }
  state.files[i] = updated;
  const old = state.elements.get(updated.id);
  if (old && old.parentNode) {
    const fresh = buildCard(updated);
    fresh.style.left = old.style.left;
    fresh.style.top = old.style.top;
    fresh.style.width = old.style.width;
    fresh.style.height = old.style.height;
    fresh.classList.toggle("selected", i === state.selectedIndex);
    old.replaceWith(fresh);
    state.elements.set(updated.id, fresh);
  }
  if (!els.tagPanel.hidden) refreshTags();
}

async function openEditor(id) {
  let info;
  try {
    info = await Api.FileInfo(id);
  } catch (err) {
    console.error("file info:", err);
    return;
  }
  showEditDialog(info.file, info.tags || []);
}

function showEditDialog(file, tags) {
  const panel = document.createElement("div");
  panel.className = "panel edit-panel";

  // Left: static preview (first frame for video/animated files).
  const preview = document.createElement("div");
  preview.className = "edit-preview";
  if (file.mediaType === "audio") {
    const ph = document.createElement("div");
    ph.className = "edit-audio-ph";
    const ic = document.createElement("i");
    ic.className = "ti-music";
    const nm = document.createElement("div");
    nm.textContent = file.name;
    ph.append(ic, nm);
    preview.appendChild(ph);
  } else {
    const img = document.createElement("img");
    img.src = file.mediaType === "image" ? file.mediaUrl : file.thumbUrl;
    img.alt = "";
    img.draggable = false;
    preview.appendChild(img);
  }

  // Right: form.
  const form = document.createElement("div");
  form.className = "edit-form";

  const field = (labelText, value) => {
    const wrap = document.createElement("div");
    wrap.className = "edit-field";
    const l = document.createElement("label");
    l.textContent = labelText;
    const inp = document.createElement("input");
    inp.type = "text";
    inp.value = value;
    inp.spellcheck = false;
    inp.autocomplete = "off";
    wrap.append(l, inp);
    form.appendChild(wrap);
    return inp;
  };

  const displayIn = field("имя", file.displayName || "");
  const filenameIn = field("имя на диске", file.filename || "");

  // Rating digits 1..10.
  const ratingWrap = document.createElement("div");
  ratingWrap.className = "edit-field";
  const ratingRow = document.createElement("div");
  ratingRow.className = "rate-row";
  let rating = file.rating || 0;
  const rateButtons = [];

  function updateRateRow() {
    rateButtons.forEach((btn, idx) => {
      btn.classList.toggle("sel", idx + 1 === rating);
    });
  }

  for (let n = 1; n <= 10; n++) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "rate-num";
    btn.textContent = String(n);
    btn.addEventListener("click", () => {
      rating = rating === n ? 0 : n; // click the selected digit again to clear
      updateRateRow();
    });
    rateButtons.push(btn);
    ratingRow.appendChild(btn);
  }
  updateRateRow();
  ratingWrap.appendChild(ratingRow);
  form.appendChild(ratingWrap);

  // Tags field with autocomplete.
  const tagsWrap = document.createElement("div");
  tagsWrap.className = "edit-field";
  const tl = document.createElement("label");
  tl.textContent = "тэги (через пробел)";
  const tagsIn = document.createElement("input");
  tagsIn.type = "text";
  tagsIn.value = tags.join(" ");
  tagsIn.spellcheck = false;
  tagsIn.autocomplete = "off";
  const suggestBox = document.createElement("div");
  suggestBox.className = "suggest-list";
  suggestBox.hidden = true;
  tagsWrap.append(tl, tagsIn, suggestBox);
  form.appendChild(tagsWrap);

  const suggestion = { items: [], index: -1 };

  function hideSuggest() {
    suggestBox.hidden = true;
    suggestBox.innerHTML = "";
    suggestion.items = [];
    suggestion.index = -1;
  }

  function renderSuggest() {
    suggestBox.innerHTML = "";
    if (suggestion.items.length === 0) {
      suggestBox.hidden = true;
      return;
    }
    suggestion.items.forEach((t, i) => {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "suggest-item" + (i === suggestion.index ? " sel" : "");
      b.textContent = "#" + t.name + " (" + t.count + ")";
      b.addEventListener("mousedown", (e) => {
        e.preventDefault();
        insertSuggestion(i);
      });
      suggestBox.appendChild(b);
    });
    suggestBox.hidden = false;
    scrollSuggestIntoView(suggestBox.querySelector(".suggest-item.sel"), suggestBox);
  }

  function currentToken() {
    const text = tagsIn.value;
    const pos = tagsIn.selectionStart ?? text.length;
    const before = text.slice(0, pos);
    const m = before.match(/(\S*)$/);
    return { token: m ? m[1] : "", start: pos - (m ? m[1].length : 0), end: pos };
  }

  function insertSuggestion(i) {
    const t = suggestion.items[i];
    if (!t) return;
    const text = tagsIn.value;
    const pos = tagsIn.selectionStart ?? text.length;
    const start = suggestion.start ?? pos;
    const before = text.slice(0, start);
    const after = text.slice(pos);
    const inserted = t.name + " ";
    tagsIn.value = before + inserted + after;
    const newPos = before.length + inserted.length;
    tagsIn.setSelectionRange(newPos, newPos);
    hideSuggest();
    tagsIn.focus();
  }

  let suggestTimer = 0;
  tagsIn.addEventListener("input", () => {
    const { token } = currentToken();
    clearTimeout(suggestTimer);
    suggestTimer = setTimeout(async () => {
      if (!token) {
        hideSuggest();
        return;
      }
      try {
        const items = (await Api.SuggestTags(token, 10)) || [];
        suggestion.items = items;
        suggestion.index = -1;
        const cur = currentToken();
        suggestion.start = cur.start;
        suggestion.end = cur.end;
        renderSuggest();
      } catch (err) {
        console.error("suggest:", err);
      }
    }, 100);
  });
  tagsIn.addEventListener("blur", () => setTimeout(hideSuggest, 120));

  const errEl = document.createElement("div");
  errEl.className = "edit-error";
  form.appendChild(errEl);

  const onTagKey = (e) => {
    if (!suggestBox.hidden && suggestion.items.length > 0) {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        suggestion.index = (suggestion.index + 1) % suggestion.items.length;
        renderSuggest();
        return true;
      }
      if (e.key === "ArrowUp") {
        e.preventDefault();
        suggestion.index = (suggestion.index - 1 + suggestion.items.length) % suggestion.items.length;
        renderSuggest();
        return true;
      }
      if ((e.key === "Tab" || e.key === "Enter") && suggestion.index >= 0) {
        e.preventDefault();
        insertSuggestion(suggestion.index);
        return true;
      }
    }
    return false;
  };

  const submit = async () => {
    const displayName = displayIn.value.trim();
    const filename = filenameIn.value.trim();
    const tagList = [];
    for (const tok of tagsIn.value.split(/\s+/)) {
      if (tok && !tagList.includes(tok)) tagList.push(tok);
    }
    try {
      const updated = await Api.EditFile(file.id, displayName, filename, rating, tagList);
      closeOverlay();
      applyEditedFile(updated);
    } catch (err) {
      errEl.textContent = String(err).replace(/^\w*Error:\s*/, "");
    }
  };

  const onFieldKey = (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      submit();
    }
  };
  displayIn.addEventListener("keydown", onFieldKey);
  filenameIn.addEventListener("keydown", onFieldKey);
  tagsIn.addEventListener("keydown", (e) => {
    if (onTagKey(e)) return;
    if (e.key === "Enter") {
      e.preventDefault();
      submit();
    }
  });

  // Bottom center buttons: Отмена (left), Сохранить (right).
  const actions = document.createElement("div");
  actions.className = "panel-actions edit-actions";
  const cancel = document.createElement("button");
  cancel.className = "btn";
  cancel.textContent = "Отмена";
  cancel.addEventListener("click", closeOverlay);
  const save = document.createElement("button");
  save.className = "btn primary";
  save.textContent = "Сохранить";
  save.addEventListener("click", submit);
  actions.append(cancel, save);

  const right = document.createElement("div");
  right.className = "edit-right";
  right.append(form, actions);

  panel.append(preview, right);
  openOverlay(panel);
  displayIn.focus();
}

// ---------- R5 overlays: tag panel, roots, exit dialog ----------

function removeExisting(selector) {
  document.querySelectorAll(selector).forEach((el) => el.remove());
}

function toggleTags() {
  if (els.tagPanel.hidden) openTagPanel();
  else closeTagPanel();
}

function closeTagPanel() {
  els.tagPanel.hidden = true;
  els.tagPanel.innerHTML = "";
}

async function openTagPanel() {
  els.tagPanel.hidden = false;
  await refreshTags();
}

async function refreshTags() {
  let tags = [];
  try {
    tags = (await Api.Tags()) || [];
  } catch (err) {
    console.error("tags:", err);
  }
  els.tagPanel.innerHTML = "";
  if (tags.length === 0) {
    const d = document.createElement("div");
    d.className = "side-empty";
    d.textContent = "тегов пока нет";
    els.tagPanel.appendChild(d);
    return;
  }
  for (const t of tags) {
    const row = document.createElement("button");
    row.className = "tag-row";
    const nm = document.createElement("span");
    nm.textContent = "#" + t.name;
    const cnt = document.createElement("span");
    cnt.className = "count";
    cnt.textContent = String(t.count);
    row.append(nm, cnt);
    row.addEventListener("click", () => {
      const q = els.search.value.trim();
      const token = "#" + t.name + " ";
      els.search.value = q ? q + " " + token : token;
      closeTagPanel();
      reload();
    });
    row.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      showTagMenu(e.clientX, e.clientY, t);
    });
    els.tagPanel.appendChild(row);
  }
}

function showTagMenu(x, y, tag) {
  removeExisting(".ctx-menu");
  const menu = document.createElement("div");
  menu.className = "ctx-menu";
  menu.style.left = x + "px";
  menu.style.top = y + "px";

  const ren = document.createElement("button");
  ren.textContent = "Переименовать…";
  ren.addEventListener("click", () => {
    menu.remove();
    openTagRename(tag);
  });

  const del = document.createElement("button");
  del.textContent = "Удалить";
  del.addEventListener("click", async () => {
    menu.remove();
    try {
      await Api.DeleteTag(tag.id);
    } catch (err) {
      console.error("delete tag:", err);
    }
    await refreshTags();
    reload();
  });

  menu.append(ren, del);
  document.body.appendChild(menu);

  const off = (ev) => {
    if (!menu.contains(ev.target)) {
      menu.remove();
      document.removeEventListener("mousedown", off, true);
    }
  };
  setTimeout(() => document.addEventListener("mousedown", off, true), 0);
}

function openTagRename(tag) {
  const panel = document.createElement("div");
  panel.className = "panel";
  panel.style.width = "min(420px, 92vw)";

  const h = document.createElement("h2");
  h.textContent = "Переименовать тег";
  panel.appendChild(h);

  const input = document.createElement("input");
  input.type = "text";
  input.value = tag.name;
  input.style.width = "100%";
  panel.appendChild(input);

  const actions = document.createElement("div");
  actions.className = "panel-actions";

  const submit = async () => {
    const name = input.value.trim();
    closeOverlay();
    if (!name || name === tag.name) return;
    try {
      await Api.RenameTag(tag.name, name);
    } catch (err) {
      console.error("rename tag:", err);
    }
    await refreshTags();
    reload();
  };

  const cancel = document.createElement("button");
  cancel.className = "btn";
  cancel.textContent = "Отмена";
  cancel.addEventListener("click", closeOverlay);

  const ok = document.createElement("button");
  ok.className = "btn primary";
  ok.textContent = "Переименовать";
  ok.addEventListener("click", submit);

  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      submit();
    }
  });

  actions.append(cancel, ok);
  panel.appendChild(actions);
  openOverlay(panel);
  input.focus();
  input.select();
}

async function openRootsOverlay() {
  const panel = document.createElement("div");
  panel.className = "panel";

  const h = document.createElement("h2");
  h.textContent = "Папки с мемами";
  panel.appendChild(h);

  const list = document.createElement("div");
  panel.appendChild(list);

  const status = document.createElement("div");
  status.className = "hint";
  panel.appendChild(status);

  async function refresh() {
    let dirs = [];
    try {
      dirs = (await Api.Dirs()) || [];
    } catch (err) {
      console.error("dirs:", err);
    }
    list.innerHTML = "";
    if (dirs.length === 0) {
      const d = document.createElement("div");
      d.className = "side-empty";
      d.textContent = "папок нет";
      list.appendChild(d);
      return;
    }
    for (const dir of dirs) {
      const row = document.createElement("div");
      row.className = "root-row";
      const p = document.createElement("span");
      p.className = "path";
      p.textContent = dir;
      const del = document.createElement("button");
      del.className = "btn";
      del.textContent = "Удалить";
      del.addEventListener("click", async () => {
        status.textContent = "удаление…";
        try {
          await Api.RemoveRoot(dir);
        } catch (err) {
          console.error("remove root:", err);
        }
        await refresh();
        status.textContent = "";
      });
      row.append(p, del);
      list.appendChild(row);
    }
  }
  await refresh();

  const actions = document.createElement("div");
  actions.className = "panel-actions";

  const add = document.createElement("button");
  add.className = "btn primary";
  add.textContent = "Добавить папку…";
  add.addEventListener("click", async () => {
    try {
      const picked = await Api.PickFolder();
      const dir = Array.isArray(picked) ? picked[0] : picked;
      if (!dir) return;
      status.textContent = "сканирование…";
      await Api.AddRoot(dir);
      await refresh();
      status.textContent = "";
    } catch (err) {
      console.error("add root:", err);
      status.textContent = "ошибка: " + err;
    }
  });

  const rescan = document.createElement("button");
  rescan.className = "btn";
  rescan.textContent = "Перескан";
  rescan.addEventListener("click", async () => {
    status.textContent = "сканирование…";
    try {
      await Api.Rescan();
    } catch (err) {
      console.error("rescan:", err);
    }
    status.textContent = "";
  });

  const close = document.createElement("button");
  close.className = "btn";
  close.textContent = "Закрыть";
  close.addEventListener("click", closeOverlay);

  actions.append(add, rescan, close);
  panel.appendChild(actions);
  openOverlay(panel);
}

function openExitDialog() {
  const panel = document.createElement("div");
  panel.className = "panel";
  panel.style.width = "min(440px, 92vw)";

  const h = document.createElement("h2");
  h.textContent = "Закрыть приложение?";
  panel.appendChild(h);

  const actions = document.createElement("div");
  actions.className = "panel-actions";

  const cancel = document.createElement("button");
  cancel.className = "btn";
  cancel.textContent = "Отмена";
  cancel.addEventListener("click", closeOverlay);

  const minimise = document.createElement("button");
  minimise.className = "btn";
  minimise.textContent = "Свернуть";
  minimise.addEventListener("click", () => {
    closeOverlay();
    Window.Hide();
  });

  const close = document.createElement("button");
  close.className = "btn primary";
  close.textContent = "Закрыть";
  close.addEventListener("click", () => {
    closeOverlay();
    Window.Close();
  });

  actions.append(cancel, minimise, close);
  panel.appendChild(actions);
  openOverlay(panel);
}

function focusSearch() {
  if (viewer.open) return;
  if (!els.overlay.hidden) return;
  if (!els.tagPanel.hidden) return;
  els.search.focus();
}

// Layout-independent shortcuts: the physical key position matters (e.code),
// so Ctrl+C works on a Russian layout too ("с" on KeyC).
function isModLetter(e, letter) {
  const up = letter.toUpperCase();
  return e.code === "Key" + up || (e.key && e.key.toLowerCase() === letter.toLowerCase());
}

function ctrlCombo(e, letter) {
  return (e.ctrlKey || e.metaKey) && isModLetter(e, letter);
}

function ratingDigit(e) {
  const k = e.key || "";
  if (/^[0-9]$/.test(k)) return k === "0" ? 10 : Number(k);
  const m = /^(?:Digit|Numpad)([0-9])$/.exec(e.code || "");
  if (m) return m[1] === "0" ? 10 : Number(m[1]);
  return 0;
}

function isSlashKey(e) {
  return e.key === "/" || e.code === "Slash";
}

function onKeyDown(e) {
  if (filterWin.open) {
    onFilterKeyDown(e);
    return;
  }
  if (viewer.open) {
    if (e.key === "Escape" || e.key === "Enter") {
      e.preventDefault();
      closeViewer();
    } else if (e.key === "ArrowLeft") {
      e.preventDefault();
      viewerMove(-1);
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      viewerMove(1);
    } else if (ctrlCombo(e, "c")) {
      e.preventDefault();
      copySelected();
    } else if (e.key === " ") {
      e.preventDefault();
      copySelected();
    }
    return;
  }

  const overlayOpen = !els.overlay.hidden;

  if (overlayOpen) {
    if (e.key === "Escape") {
      e.preventDefault();
      closeOverlay();
    }
    return;
  }

  if (!els.tagPanel.hidden && e.key === "Escape") {
    e.preventDefault();
    closeTagPanel();
    return;
  }

  const ae = document.activeElement;
  const typing = ae && (ae.tagName === "INPUT" || ae.tagName === "TEXTAREA" || ae.isContentEditable);

  if (e.key === "Escape") {
    e.preventDefault();
    if (typing) {
      ae.blur();
    } else {
      Window.Hide();
    }
    return;
  }
  if (ctrlCombo(e, "f")) {
    e.preventDefault();
    els.search.focus();
    els.search.select();
    return;
  }

  // Copy works even while the search box is focused (before the typing guard).
  if (ctrlCombo(e, "c")) {
    e.preventDefault();
    copySelected();
    return;
  }
  if (ctrlCombo(e, "b")) {
    e.preventDefault();
    toggleTags();
    return;
  }
  if (e.key === "F2") {
    e.preventDefault();
    openEditorSelected();
    return;
  }
  if (e.key === "F5") {
    e.preventDefault();
    Api.Rescan();
    return;
  }
  if (e.key === "F9") {
    e.preventDefault();
    toggleTags();
    return;
  }

  // Arrows always move the grid selection, also while the search box is
  // focused: typing filters the list, arrows pick a card.
  switch (e.key) {
    case "ArrowLeft":
      e.preventDefault();
      moveSelection(-1, 0);
      return;
    case "ArrowRight":
      e.preventDefault();
      moveSelection(1, 0);
      return;
    case "ArrowUp":
      e.preventDefault();
      moveSelection(0, -1);
      return;
    case "ArrowDown":
      e.preventDefault();
      moveSelection(0, 1);
      return;
  }

  if (e.key === "Enter") {
    e.preventDefault();
    openViewerSelected();
    return;
  }

  if (typing) {
    // Space copies the selected media while the search box is empty or its
    // text is selected; otherwise it is a normal space in the query.
    if (e.key === " " && ae === els.search) {
      const selected = els.search.selectionStart !== els.search.selectionEnd;
      if (els.search.value.trim() === "" || selected) {
        e.preventDefault();
        copySelected();
      }
    }
    return;
  }

  if (isSlashKey(e)) {
    e.preventDefault();
    els.search.focus();
    els.search.select();
    return;
  }

  // Rating digits work when the search box is not focused (digits typed into
  // the search box stay part of the query). Auto-advance moves the selection.
  if (!e.ctrlKey && !e.metaKey && !e.altKey) {
    const digit = ratingDigit(e);
    if (digit > 0) {
      e.preventDefault();
      applyRating(digit);
      return;
    }
  }

  switch (e.key) {
    case "Home":
      e.preventDefault();
      selectIndex(0);
      return;
    case "End":
      e.preventDefault();
      selectIndex(state.files.length - 1);
      return;
    case " ":
      e.preventDefault();
      copySelected();
      return;
  }
}

// ---------- sort menu ----------

function syncSortUI() {
  els.sortLabel.textContent = SORT_LABELS[state.settings.sort] || SORT_LABELS[0];
  els.sortBtn.classList.toggle("reverse", !!state.settings.sortReverse);
  for (const b of els.sortMenu.children) {
    b.classList.toggle("current", Number(b.dataset.sort) === state.settings.sort);
  }
}

function buildSortMenu() {
  els.sortMenu.innerHTML = "";
  SORT_LABELS.forEach((label, i) => {
    const b = document.createElement("button");
    b.type = "button";
    b.dataset.sort = String(i);
    b.textContent = label;
    b.addEventListener("click", async () => {
      els.sortMenu.hidden = true;
      // Second click on the same sort item reverses the order.
      if (state.settings.sort === i) {
        state.settings.sortReverse = !state.settings.sortReverse;
      } else {
        state.settings.sort = i;
        state.settings.sortReverse = false;
      }
      syncSortUI();
      await saveSettings();
      reload();
    });
    els.sortMenu.appendChild(b);
  });
  syncSortUI();
}

// ---------- overlays / settings ----------

let overlayCloseTimer = 0;
function openOverlay(content) {
  clearTimeout(overlayCloseTimer);
  els.overlay.classList.remove("closing");
  els.overlay.innerHTML = "";
  els.overlay.appendChild(content);
  els.overlay.hidden = false;
}

function closeOverlay() {
  if (els.overlay.hidden) return;
  els.overlay.classList.add("closing");
  clearTimeout(overlayCloseTimer);
  overlayCloseTimer = setTimeout(() => {
    els.overlay.hidden = true;
    els.overlay.classList.remove("closing");
    els.overlay.innerHTML = "";
    focusSearch();
  }, 300);
}

function markThemes() {
  const active = resolveColors().theme;
  const activeID = active ? active.id : null;
  for (const el of els.overlay.querySelectorAll(".theme-tile")) {
    el.classList.toggle("selected", el.dataset.theme === activeID);
  }
}

// ---------- settings: hotkey capture helpers (Wails accelerator names) ----------

function hkMods(e) {
  const parts = [];
  if (e.ctrlKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  if (e.metaKey) parts.push("Super");
  return parts;
}

// Maps a KeyboardEvent to a Wails accelerator key name (layout independent:
// physical keys through e.code). Modifiers are not returned here.
function hkToken(e) {
  const c = e.code || "";
  if (/^Key[A-Z]$/.test(c)) return c.slice(3);
  if (/^Digit[0-9]$/.test(c)) return c.slice(5);
  if (/^F([1-9]|1[0-9]|2[0-4])$/.test(c)) return c;
  const map = {
    Space: "Space", Backspace: "Backspace", Tab: "Tab", Enter: "Enter",
    NumpadEnter: "Enter", ArrowLeft: "Left", ArrowRight: "Right", ArrowUp: "Up",
    ArrowDown: "Down", Delete: "Delete", Home: "Home", End: "End",
    PageUp: "Page Up", PageDown: "Page Down", NumLock: "NumLock",
    Semicolon: ";", Equal: "=", Comma: ",", Minus: "-", Period: ".",
    Slash: "/", Backquote: "`", BracketLeft: "[", Backslash: "\\",
    BracketRight: "]", Quote: "'", NumpadAdd: "Plus",
  };
  return map[c] || null;
}

function isModifierKey(e) {
  return e.key === "Control" || e.key === "Alt" || e.key === "Shift" ||
    e.key === "Meta" || e.key === "OS";
}

function openSettings() {
  const panel = document.createElement("div");
  panel.className = "panel settings-panel";

  const tabs = document.createElement("div");
  tabs.className = "settings-tabs";
  const helpTab = document.createElement("button");
  helpTab.type = "button";
  helpTab.className = "tab-btn";
  helpTab.textContent = "Как пользоваться";
  const settingsTab = document.createElement("button");
  settingsTab.type = "button";
  settingsTab.className = "tab-btn active";
  settingsTab.textContent = "Настройки";
  tabs.append(helpTab, settingsTab);
  panel.appendChild(tabs);

  const content = document.createElement("div");
  content.className = "settings-content";
  panel.appendChild(content);

  const settingsView = document.createElement("div");
  settingsView.className = "settings-view";
  const helpView = document.createElement("div");
  helpView.className = "settings-view";
  helpView.hidden = true;
  content.append(settingsView, helpView);

  const section = (title) => {
    const sec = document.createElement("section");
    sec.className = "settings-section";
    const sh = document.createElement("h3");
    sh.textContent = title;
    sec.appendChild(sh);
    settingsView.appendChild(sec);
    return sec;
  };

  // ----- Цвета -----
  const colorsSec = section("Цвета");

  const grid = document.createElement("div");
  grid.className = "theme-grid";
  for (const t of THEMES) {
    const tile = document.createElement("div");
    tile.className = "theme-tile";
    tile.dataset.theme = t.id;
    const cbx = document.createElement("span");
    cbx.className = "cbx";
    const sw = document.createElement("div");
    sw.className = "theme-swatch";
    const a = document.createElement("div");
    a.className = "half";
    a.style.background = t.bg;
    const b = document.createElement("div");
    b.className = "half";
    b.style.background = t.fg;
    sw.append(a, b);
    tile.append(cbx, sw);
    tile.addEventListener("click", async () => {
      state.settings.themeId = t.id;
      state.settings.textColor = "";
      state.settings.bgColor = "";
      applyTheme();
      markThemes();
      syncColorInputs();
      await saveSettings();
    });
    grid.appendChild(tile);
  }
  colorsSec.appendChild(grid);

  const colorRow = document.createElement("div");
  colorRow.className = "row colors-row";
  const cl = document.createElement("label");
  cl.textContent = "Свои цвета";
  const fgIn = document.createElement("input");
  fgIn.type = "color";
  fgIn.className = "color-input";
  fgIn.title = "Цвет текста";
  const bgIn = document.createElement("input");
  bgIn.type = "color";
  bgIn.className = "color-input";
  bgIn.title = "Цвет фона";
  const fgTxt = document.createElement("span");
  fgTxt.className = "hex";
  const bgTxt = document.createElement("span");
  bgTxt.className = "hex";
  colorRow.append(cl, fgIn, fgTxt, bgIn, bgTxt);
  colorsSec.appendChild(colorRow);

  function syncColorInputs() {
    const c = resolveColors();
    fgIn.value = c.fg;
    bgIn.value = c.bg;
    fgTxt.textContent = c.fg;
    bgTxt.textContent = c.bg;
    // Each swatch gets a 1 px frame in the opposite color, so it reads as a
    // button and the background color stays visible on the panel.
    fgIn.style.borderColor = c.bg;
    bgIn.style.borderColor = c.fg;
  }
  syncColorInputs();

  const onCustom = async () => {
    state.settings.themeId = "";
    state.settings.textColor = fgIn.value;
    state.settings.bgColor = bgIn.value;
    syncColorInputs();
    applyTheme();
    markThemes();
    await saveSettings();
  };
  fgIn.addEventListener("input", onCustom);
  bgIn.addEventListener("input", onCustom);

  // ----- Шрифт -----
  const fontSec = section("Шрифт");
  const fontRow = document.createElement("div");
  fontRow.className = "row";
  const fl = document.createElement("label");
  fl.textContent = "Шрифт";
  const fontPicker = document.createElement("div");
  fontPicker.className = "font-picker";
  const fontIn = document.createElement("input");
  fontIn.type = "text";
  fontIn.className = "font-input";
  fontIn.value = state.settings.font || "Unbounded";
  fontIn.autocomplete = "off";
  fontIn.spellcheck = false;
  const fontList = document.createElement("div");
  fontList.className = "font-list";
  fontList.hidden = true;
  fontPicker.append(fontIn, fontList);
  fontRow.append(fl, fontPicker);
  fontSec.appendChild(fontRow);

  let allFonts = ["Unbounded"];
  async function selectFont(name) {
    state.settings.font = (name || "Unbounded").trim() || "Unbounded";
    fontIn.value = state.settings.font;
    fontList.hidden = true;
    applyTheme();
    await saveSettings();
  }
  function renderFontList(filter) {
    const q = (filter || "").trim().toLowerCase();
    fontList.innerHTML = "";
    const items = allFonts.filter((f) => !q || f.toLowerCase().includes(q)).slice(0, 500);
    if (items.length === 0) {
      fontList.hidden = true;
      return;
    }
    for (const name of items) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "font-item" + (name.toLowerCase() === fontIn.value.trim().toLowerCase() ? " sel" : "");
      b.textContent = name;
      b.style.fontFamily = `"${name}"`;
      b.addEventListener("mousedown", (ev) => {
        ev.preventDefault();
        selectFont(name);
      });
      fontList.appendChild(b);
    }
    fontList.hidden = false;
  }
  fontIn.addEventListener("focus", () => renderFontList(""));
  fontIn.addEventListener("input", () => renderFontList(fontIn.value));
  fontIn.addEventListener("blur", () => setTimeout(() => { fontList.hidden = true; }, 120));
  fontIn.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      selectFont(fontIn.value);
    } else if (e.key === "Escape") {
      e.preventDefault();
      fontList.hidden = true;
      fontIn.blur();
    }
  });
  Api.Fonts().then((list) => {
    if (Array.isArray(list) && list.length > 0) allFonts = list;
    if (!fontList.hidden) renderFontList(fontIn.value);
  }).catch((err) => console.error("fonts:", err));

  // ----- Сетка -----
  const gridSec = section("Сетка");
  const sizeRow = document.createElement("div");
  sizeRow.className = "row";
  const sl = document.createElement("label");
  sl.textContent = "Кол-во медиа в ширину";
  const range = document.createElement("input");
  range.type = "range";
  range.className = "slider";
  range.min = "1";
  range.max = "32";
  range.step = "1";
  const initCols = state.settings.columns || 5;
  range.value = String(initCols);
  const setRangeFill = () => {
    const pct = ((Number(range.value) - 1) / 31) * 100;
    range.style.setProperty("--pct", pct + "%");
  };
  setRangeFill();
  const num = document.createElement("span");
  num.className = "mono-num";
  num.textContent = String(initCols);
  sizeRow.append(sl, range, num);
  gridSec.appendChild(sizeRow);
  range.addEventListener("input", () => {
    state.settings.columns = Number(range.value);
    num.textContent = range.value;
    setRangeFill();
    computeLayout();
    paint();
    saveSoon();
  });

  // ----- Бинд -----
  const hkSec = section("Бинд");
  const hkRow = document.createElement("div");
  hkRow.className = "row";
  const hkl = document.createElement("label");
  hkl.textContent = "Хоткей вызова";
  const hkBtn = document.createElement("button");
  hkBtn.type = "button";
  hkBtn.className = "hotkey-field";
  hkBtn.textContent = state.settings.hotkey || "—";
  hkRow.append(hkl, hkBtn);
  hkSec.appendChild(hkRow);
  const hkHint = document.createElement("div");
  hkHint.className = "hint";
  hkSec.appendChild(hkHint);

  let capturing = false;
  let mainCode = "";
  let lastCombo = "";
  const showHk = (text, hot) => {
    hkBtn.textContent = text;
    hkBtn.classList.toggle("capturing", !!hot);
  };
  const onCaptureClickAway = (e) => {
    if (!hkBtn.contains(e.target)) stopCapture(false);
  };
  const onCaptureCancel = () => stopCapture(false);
  function onCaptureKeyDown(e) {
    if (!capturing) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (e.key === "Escape") {
      stopCapture(false);
      return;
    }
    if (isModifierKey(e)) {
      showHk(hkMods(e).join("+") || "…", true);
      return;
    }
    const tok = hkToken(e);
    if (!tok) return;
    lastCombo = hkMods(e).concat([tok]).join("+");
    mainCode = e.code;
    showHk(lastCombo, true);
    hkHint.textContent = "Отпустите клавишу, чтобы сохранить";
  }
  function onCaptureKeyUp(e) {
    if (!capturing) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    if (mainCode && e.code === mainCode) stopCapture(true);
  }
  function stopCapture(save) {
    if (!capturing) return;
    capturing = false;
    mainCode = "";
    window.removeEventListener("keydown", onCaptureKeyDown, true);
    window.removeEventListener("keyup", onCaptureKeyUp, true);
    window.removeEventListener("blur", onCaptureCancel);
    document.removeEventListener("mousedown", onCaptureClickAway, true);
    hkHint.textContent = "";
    if (save) {
      state.settings.hotkey = lastCombo;
      showHk(lastCombo, false);
      saveSettings();
    } else {
      showHk(state.settings.hotkey || "—", false);
    }
  }
  hkBtn.addEventListener("click", () => {
    if (capturing) return;
    capturing = true;
    mainCode = "";
    lastCombo = "";
    showHk("…", true);
    hkHint.textContent = "Зажмите сочетание клавиш и отпустите";
    window.addEventListener("keydown", onCaptureKeyDown, true);
    window.addEventListener("keyup", onCaptureKeyUp, true);
    window.addEventListener("blur", onCaptureCancel);
    document.addEventListener("mousedown", onCaptureClickAway, true);
  });

  // ----- Поведение -----
  const behSec = section("Поведение");
  const aaRow = document.createElement("div");
  aaRow.className = "row check-row";
  const aaCbx = document.createElement("span");
  aaCbx.className = "cbx" + (state.settings.autoAdvance ? " on" : "");
  const aal = document.createElement("span");
  aal.className = "check-label";
  aal.textContent = "Автопереход после оценки";
  aaRow.append(aaCbx, aal);
  aaRow.addEventListener("click", async () => {
    state.settings.autoAdvance = !state.settings.autoAdvance;
    aaCbx.classList.toggle("on", state.settings.autoAdvance);
    await saveSettings();
  });
  behSec.appendChild(aaRow);

  const actions = document.createElement("div");
  actions.className = "panel-actions";
  const close = document.createElement("button");
  close.className = "btn primary";
  close.textContent = "Закрыть";
  close.addEventListener("click", closeOverlay);
  actions.appendChild(close);
  panel.appendChild(actions);

  // ----- Как пользоваться (help tab) -----
  const helpRows = [
    ["Ctrl + C или пробел", "копирует медиа и скрывает приложение"],
    ["Стрелки", "перемещение по медиа"],
    ["ПКМ", "настройка тэгов и рейтинга медиа"],
    ["/", "выделение строки поиска"],
    ["Ctrl + F", "перейти к строке поиска"],
    ["Enter", "открыть просмотрщик; Enter или Esc — закрыть"],
    ["← / → в просмотрщике", "предыдущее / следующее медиа"],
    ["1–9, 0", "оценка 1–10, когда поиск не в фокусе (автопереход — в настройках)"],
    ["F2", "редактирование медиа"],
    ["Ctrl + B или F9", "панель тэгов"],
    ["F5", "пересканировать папки"],
    ["Esc", "закрыть окно или панель; иначе скрыть в трей"],
    ["Ctrl + Alt + M", "показать / скрыть окно (бинду меняется в настройках)"],
    ["Кнопка-воронка", "фильтрация новых медиа: Tab — сектора 1–4 (название, оценка, тэги, медиа)"],
  ];
  for (const [key, desc] of helpRows) {
    const row = document.createElement("div");
    row.className = "help-row";
    const k = document.createElement("span");
    k.className = "help-key";
    k.textContent = key;
    const d = document.createElement("span");
    d.className = "help-desc";
    d.textContent = desc;
    row.append(k, d);
    helpView.appendChild(row);
  }
  const helpFooter = document.createElement("div");
  helpFooter.className = "help-footer";
  helpFooter.textContent = "Поиск ищет и по тэгам, и по названию файлов.";
  helpView.appendChild(helpFooter);

  // Tab switch: 0.3 s opacity (ease-in-out) fade out, then fade in.
  let activeView = settingsView;
  function switchView(view, button) {
    if (view === activeView) return;
    const old = activeView;
    activeView = view;
    helpTab.classList.toggle("active", button === helpTab);
    settingsTab.classList.toggle("active", button === settingsTab);
    content.classList.add("switching");
    old.style.opacity = "0";
    setTimeout(() => {
      old.hidden = true;
      old.style.opacity = "";
      view.hidden = false;
      view.style.opacity = "0";
      requestAnimationFrame(() => {
        requestAnimationFrame(() => {
          view.style.opacity = "";
          content.classList.remove("switching");
        });
      });
    }, 300);
  }
  helpTab.addEventListener("click", () => switchView(helpView, helpTab));
  settingsTab.addEventListener("click", () => switchView(settingsView, settingsTab));

  openOverlay(panel);
  markThemes();
}

// ---------- filter window: new media that is not filtered yet ----------
//
// Layout follows the owner's mockup: left column = names (top) + media
// (bottom); right column = rating (top) + tags (bottom). Tab cycles the four
// sectors: 1 names, 2 rating, 3 tags, 4 media switching. The sector number is
// drawn in the inner corner of its zone; the active one is bigger.

const filterWin = {
  open: false,
  queue: [],
  index: 0,
  sector: 1,
  item: null,
  tags: [],
  displayName: "",
  filename: "",
  origFilename: "",
  renameFile: false,
  rating: 0,
  suggestions: [],
  suggIndex: -1,
  busy: false,
  rendered: false,
  refs: {},
};
let fwSuggestTimer = 0;
let fwSuggestSeq = 0;

function fwEl(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

function fwExt() {
  const m = /\.[^.]+$/.exec(filterWin.origFilename || "");
  return m ? m[0] : "";
}

function fwSanitizeBase(name) {
  return String(name || "")
    .replace(/[<>:"/\\|?*\u0000-\u001f]/g, " ")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[. ]+$/, "");
}

function fwFilenameFromDisplay() {
  const ext = fwExt();
  const base = fwSanitizeBase(filterWin.displayName);
  if (!base) return filterWin.origFilename;
  if (ext && base.toLowerCase().endsWith(ext.toLowerCase())) return base;
  return base + ext;
}

function fwNote(text) {
  if (filterWin.refs.note) filterWin.refs.note.textContent = text || "";
}

function fwUpdateHint() {
  const r = filterWin.refs;
  if (!r || !r.hint) return;
  const s = filterWin.sector;
  r.hint.textContent =
    s === 1 ? "↑ ↓ — выбрать поле · Ctrl+R — менять название и у файла · Tab → оценка"
    : s === 2 ? "1–9, 0 — оценка · ← → — изменить · Tab → тэги"
    : s === 3 ? "↑ ↓ — из списка · Enter — добавить тэг · Tab → следующее медиа"
    : "← → — переключить медиа";
}

async function openFilterWindow() {
  let queue = [];
  try {
    queue = (await Api.FilterQueue(500)) || [];
  } catch (err) {
    console.error("filter queue:", err);
  }
  filterWin.queue = queue;
  filterWin.index = 0;
  filterWin.sector = 1;
  filterWin.item = null;
  filterWin.busy = false;
  filterWin.rendered = false;
  filterWin.refs = {};
  filterWin.open = true;
  if (queue.length === 0) {
    fwShowEmpty();
    return;
  }
  await fwLoadCurrent();
  // Sector 1 is active and the whole name text is selected.
  fwSetSector(1, { viaTab: true });
}

function fwShowEmpty() {
  const panel = fwEl("div", "panel filter-panel fw-empty");
  const head = fwEl("div", "fw-head");
  const closeBtn = fwEl("button", "fw-close");
  closeBtn.type = "button";
  closeBtn.title = "Закрыть (Esc)";
  closeBtn.appendChild(fwEl("i", "ti-x"));
  closeBtn.addEventListener("click", fwClose);
  head.appendChild(closeBtn);
  panel.appendChild(head);
  panel.appendChild(fwEl("div", "fw-empty-text", "Новых медиа нет — всё разобрано."));
  openOverlay(panel);
  filterWin.refs = { panel };
}

async function fwLoadCurrent() {
  const entry = filterWin.queue[filterWin.index];
  if (!entry) {
    fwShowEmpty();
    return;
  }
  let info;
  try {
    info = await Api.FileInfo(entry.id);
  } catch (err) {
    console.error("filter info:", err);
    return;
  }
  filterWin.item = info.file;
  filterWin.tags = (info.tags || []).slice();
  // No custom name yet: prefill with the file name (like the F2 dialog), so
  // the field has text that can be fully selected and overwritten at once.
  filterWin.displayName = info.file.customName || info.file.filename;
  filterWin.filename = info.file.filename;
  filterWin.origFilename = info.file.filename;
  // Rename the real file by default: the file name follows the meme name.
  filterWin.renameFile = true;
  filterWin.rating = info.file.rating || 0;
  filterWin.suggestions = [];
  filterWin.suggIndex = -1;
  fwBuild();
}

function fwToggleRename() {
  const r = filterWin.refs;
  filterWin.renameFile = !filterWin.renameFile;
  if (filterWin.renameFile) {
    filterWin.filename = fwFilenameFromDisplay();
  } else {
    filterWin.filename = filterWin.origFilename;
  }
  if (r.filename) {
    r.filename.value = filterWin.filename;
    r.filename.readOnly = !filterWin.renameFile;
  }
  if (r.renameCbx) r.renameCbx.classList.toggle("on", filterWin.renameFile);
  fwNote("");
}

function fwSetRating(n) {
  n = Math.max(0, Math.min(10, n));
  filterWin.rating = n;
  const r = filterWin.refs;
  if (r.rateBtns) r.rateBtns.forEach((b, i) => b.classList.toggle("sel", i + 1 === n));
}

function fwSetSector(n, opts = {}) {
  const r = filterWin.refs;
  if (!filterWin.open || !r || !r.zones) return;
  filterWin.sector = n;
  for (let i = 1; i <= 4; i++) {
    const z = r.zones[i];
    if (z) z.classList.toggle("active", i === n);
  }
  if (opts.keepFocus) {
    fwUpdateHint();
    return;
  }
  if (n === 1) {
    r.display.focus();
    if (opts.viaTab) r.display.select();
  } else if (n === 3) {
    r.tagInput.focus();
    if (opts.viaTab) r.tagInput.select();
    fwFetchSuggest(r.tagInput.value.trim());
  } else {
    const ae = document.activeElement;
    if (ae && ae !== document.body) ae.blur();
  }
  fwUpdateHint();
}

function fwRenderAttached() {
  const r = filterWin.refs;
  if (!r || !r.attached) return;
  r.attached.innerHTML = "";
  for (const name of filterWin.tags) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "fw-tag";
    b.title = "Убрать тэг";
    b.textContent = "#" + name + " ×";
    b.addEventListener("click", (e) => {
      e.stopPropagation();
      fwRemoveTag(name);
    });
    r.attached.appendChild(b);
  }
}

function fwAddTag(name) {
  const t = String(name || "").trim().replace(/\s+/g, " ");
  if (!t) return;
  const has = filterWin.tags.some((x) => x.toLowerCase() === t.toLowerCase());
  if (!has) filterWin.tags.push(t);
  const r = filterWin.refs;
  if (r.tagInput) r.tagInput.value = "";
  filterWin.suggestions = [];
  filterWin.suggIndex = -1;
  fwRenderAttached();
  fwHideSuggest();
  fwNote("");
}

function fwRemoveTag(name) {
  filterWin.tags = filterWin.tags.filter((x) => x !== name);
  fwRenderAttached();
}

function fwHideSuggest() {
  const r = filterWin.refs;
  if (r && r.suggBox) {
    r.suggBox.hidden = true;
    r.suggBox.innerHTML = "";
  }
  filterWin.suggIndex = -1;
}

// Keep the highlighted suggestion visible inside its scrollable list.
function scrollSuggestIntoView(sel, box) {
  if (!sel || !box) return;
  const br = box.getBoundingClientRect();
  const sr = sel.getBoundingClientRect();
  if (sr.top < br.top) box.scrollTop -= br.top - sr.top;
  else if (sr.bottom > br.bottom) box.scrollTop += sr.bottom - br.bottom;
}

function fwRenderSuggest() {
  const r = filterWin.refs;
  if (!r || !r.suggBox) return;
  const box = r.suggBox;
  box.innerHTML = "";
  if (!filterWin.open || filterWin.sector !== 3 || filterWin.suggestions.length === 0) {
    box.hidden = true;
    return;
  }
  filterWin.suggestions.forEach((t, i) => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "suggest-item" + (i === filterWin.suggIndex ? " sel" : "");
    b.textContent = "#" + t.name + " (" + t.count + ")";
    b.addEventListener("mousedown", (e) => {
      e.preventDefault();
      fwAddTag(t.name);
    });
    box.appendChild(b);
  });
  box.hidden = false;
  scrollSuggestIntoView(box.querySelector(".suggest-item.sel"), box);
}

function fwFetchSuggest(prefix) {
  clearTimeout(fwSuggestTimer);
  fwSuggestTimer = setTimeout(async () => {
    const seq = ++fwSuggestSeq;
    let items = [];
    try {
      items = (await Api.SuggestTags(prefix, 15)) || [];
    } catch (err) {
      console.error("filter suggest:", err);
    }
    if (seq !== fwSuggestSeq || !filterWin.open || filterWin.sector !== 3) return;
    filterWin.suggestions = items;
    if (filterWin.suggIndex >= items.length) filterWin.suggIndex = -1;
    fwRenderSuggest();
  }, 100);
}

function fwBuild() {
  const f = filterWin.item;
  const animate = !filterWin.rendered;
  filterWin.rendered = true;

  const panel = document.createElement("div");
  panel.className = "panel filter-panel";
  if (!animate) panel.style.animation = "none";

  const head = fwEl("div", "fw-head");
  head.appendChild(fwEl("div", "fw-count", (filterWin.index + 1) + " / " + filterWin.queue.length));
  const closeBtn = fwEl("button", "fw-close");
  closeBtn.type = "button";
  closeBtn.title = "Закрыть (Esc)";
  closeBtn.appendChild(fwEl("i", "ti-x"));
  closeBtn.addEventListener("click", fwClose);
  head.appendChild(closeBtn);
  panel.appendChild(head);

  const grid = fwEl("div", "fw-grid");
  const colLeft = fwEl("div", "fw-col fw-col-left");
  const colRight = fwEl("div", "fw-col fw-col-right");
  grid.append(colLeft, colRight);
  panel.appendChild(grid);

  // ----- 1: names (top-left zone) -----
  const names = fwEl("section", "fw-zone fw-names");
  names.appendChild(fwEl("span", "fw-num", "1"));
  names.appendChild(fwEl("div", "fw-zone-title", "Название"));

  const field1 = fwEl("label", "fw-field");
  field1.appendChild(fwEl("span", "fw-label", "название для мемера"));
  const display = document.createElement("input");
  display.type = "text";
  display.className = "fw-input";
  display.value = filterWin.displayName;
  display.placeholder = filterWin.origFilename;
  display.autocomplete = "off";
  display.spellcheck = false;
  field1.appendChild(display);

  const field2 = fwEl("label", "fw-field");
  field2.appendChild(fwEl("span", "fw-label", "название файла"));
  const filename = document.createElement("input");
  filename.type = "text";
  filename.className = "fw-input";
  filename.value = filterWin.filename;
  filename.autocomplete = "off";
  filename.spellcheck = false;
  filename.readOnly = !filterWin.renameFile;
  field2.appendChild(filename);
  const fieldsRow = fwEl("div", "fw-fields-row");
  fieldsRow.append(field1, field2);
  names.appendChild(fieldsRow);

  const checkBtn = fwEl("button", "fw-check");
  checkBtn.type = "button";
  const cbx = fwEl("span", "cbx" + (filterWin.renameFile ? " on" : ""));
  checkBtn.append(cbx, fwEl("span", "", "менять название и у файла"));
  names.appendChild(checkBtn);

  const note = fwEl("div", "fw-note");
  names.appendChild(note);
  colLeft.appendChild(names);

  // ----- 2: rating (top-right zone) -----
  const rating = fwEl("section", "fw-zone fw-rating");
  rating.appendChild(fwEl("span", "fw-num", "2"));
  const rateLine = fwEl("div", "fw-rate-line");
  rateLine.appendChild(fwEl("span", "fw-zone-title", "Оценка"));
  const rateRow = fwEl("div", "rate-row fw-rate");
  const rateBtns = [];
  for (let n = 1; n <= 10; n++) {
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "rate-num" + (filterWin.rating === n ? " sel" : "");
    btn.textContent = String(n);
    btn.addEventListener("click", () => {
      fwSetSector(2);
      fwSetRating(filterWin.rating === n ? 0 : n);
    });
    rateBtns.push(btn);
    rateRow.appendChild(btn);
  }
  rateLine.appendChild(rateRow);
  rating.appendChild(rateLine);
  colRight.appendChild(rating);

  // ----- 4: media (bottom-left zone) -----
  const media = fwEl("section", "fw-zone fw-media");
  media.appendChild(fwEl("span", "fw-num", "4"));
  const holder = fwEl("div", "fw-media-inner");
  if (f.mediaType === "video") {
    const v = document.createElement("video");
    v.src = playUrl(f);
    v.poster = f.thumbUrl || "";
    v.controls = true;
    v.preload = "metadata";
    v.playsInline = true;
    v.addEventListener("error", () => {
      const im = document.createElement("img");
      im.src = f.thumbUrl || "";
      im.alt = "";
      v.replaceWith(im);
    });
    holder.appendChild(v);
  } else if (f.mediaType === "audio") {
    holder.classList.add("fw-audio");
    holder.appendChild(fwEl("i", "ti-music"));
    holder.appendChild(fwEl("div", "fw-audio-name", f.name || f.filename));
    const a = document.createElement("audio");
    a.src = f.mediaUrl;
    a.controls = true;
    a.preload = "metadata";
    holder.appendChild(a);
  } else {
    const im = document.createElement("img");
    im.src = f.mediaUrl;
    im.alt = "";
    im.draggable = false;
    holder.appendChild(im);
  }
  media.appendChild(holder);
  colLeft.appendChild(media);

  // ----- 3: tags (bottom-right zone) -----
  const tagsZone = fwEl("section", "fw-zone fw-tags");
  tagsZone.appendChild(fwEl("span", "fw-num", "3"));
  tagsZone.appendChild(fwEl("div", "fw-zone-title fw-tags-title", "Тэги"));
  const tagSearch = fwEl("div", "fw-tag-search");
  const tagInput = document.createElement("input");
  tagInput.type = "text";
  tagInput.className = "fw-input fw-tag-input";
  tagInput.placeholder = "поиск или новый тэг";
  tagInput.autocomplete = "off";
  tagInput.spellcheck = false;
  const suggBox = fwEl("div", "suggest-list fw-suggest");
  suggBox.hidden = true;
  tagSearch.append(tagInput, suggBox);
  tagsZone.appendChild(tagSearch);
  const attached = fwEl("div", "fw-attached");
  tagsZone.appendChild(attached);
  tagsZone.appendChild(fwEl("div", "fw-tags-help", "стрелки — из списка · Enter — добавить · клик по тэгу — убрать"));
  colRight.appendChild(tagsZone);

  // ----- footer (a hint only: Esc / ✕ close, changes are saved on switch) -----
  const foot = fwEl("div", "fw-foot");
  const hint = fwEl("div", "fw-hint", "");
  foot.appendChild(hint);
  panel.appendChild(foot);

  filterWin.refs = {
    panel, display, filename, renameCbx: cbx, rateBtns,
    tagInput, suggBox, attached, note, hint, media, tagsZone,
    namesZone: names, ratingZone: rating,
    zones: { 1: names, 2: rating, 3: tagsZone, 4: media },
  };
  filterWin.suggestions = [];
  filterWin.suggIndex = -1;

  // ----- events -----
  display.addEventListener("input", () => {
    filterWin.displayName = display.value;
    fwNote("");
    if (filterWin.renameFile) {
      filterWin.filename = fwFilenameFromDisplay();
      filename.value = filterWin.filename;
    }
  });
  filename.addEventListener("input", () => {
    filterWin.filename = filename.value;
    fwNote("");
  });
  checkBtn.addEventListener("click", fwToggleRename);
  display.addEventListener("focus", () => fwSetSector(1, { keepFocus: true }));
  filename.addEventListener("focus", () => fwSetSector(1, { keepFocus: true }));
  display.addEventListener("click", () => fwSetSector(1, { keepFocus: true }));
  filename.addEventListener("click", () => fwSetSector(1, { keepFocus: true }));
  tagInput.addEventListener("click", () => fwSetSector(3, { keepFocus: true }));
  tagInput.addEventListener("input", () => {
    filterWin.suggIndex = -1;
    fwFetchSuggest(tagInput.value.trim());
  });
  tagInput.addEventListener("focus", () => fwSetSector(3, { keepFocus: true }));
  tagInput.addEventListener("blur", () => setTimeout(() => {
    if (filterWin.refs.suggBox && document.activeElement !== filterWin.refs.tagInput) fwHideSuggest();
  }, 120));
  for (const [z, n] of [[names, 1], [rating, 2], [tagsZone, 3], [media, 4]]) {
    z.addEventListener("click", (e) => {
      if (e.target.closest("input, button, video, audio")) return;
      fwSetSector(n);
    });
  }

  fwRenderAttached();
  fwHideSuggest();
  openOverlay(panel);
  fwSetSector(filterWin.sector, { viaTab: false });
}

function onFilterKeyDown(e) {
  if (!filterWin.open) return;
  const key = e.key;
  if (key === "Tab") {
    e.preventDefault();
    if (!filterWin.item || filterWin.busy) return;
    const s = filterWin.sector;
    // Sector 4 is the "switch media" step: Tab out of the tags sector goes
    // straight to the next media (Shift+Tab from names goes to the previous
    // one). The switch saves the current draft first. After it we land in
    // sector 1 with the whole name selected.
    if (!e.shiftKey && (s === 3 || s === 4)) {
      if (filterWin.index + 1 >= filterWin.queue.length) {
        fwNote("Это последнее новое медиа — Esc, чтобы закрыть");
        return;
      }
      fwSetSector(4, { keepFocus: true });
      fwGo(1);
      return;
    }
    if (e.shiftKey && (s === 1 || s === 4)) {
      if (filterWin.index - 1 < 0) {
        fwNote("Это первое новое медиа");
        return;
      }
      fwSetSector(4, { keepFocus: true });
      fwGo(-1);
      return;
    }
    let n = s + (e.shiftKey ? -1 : 1);
    if (n > 3) n = 1;
    if (n < 1) n = 3;
    fwSetSector(n, { viaTab: true });
    return;
  }
  if (key === "Escape") {
    e.preventDefault();
    fwClose();
    return;
  }
  if (!filterWin.item) return;
  const s = filterWin.sector;
  if (s === 1) {
    if ((e.ctrlKey || e.metaKey) && isModLetter(e, "r")) {
      e.preventDefault();
      fwToggleRename();
      return;
    }
    // Up / Down move between the two name fields and select all their text.
    if (key === "ArrowDown" && document.activeElement === filterWin.refs.display) {
      e.preventDefault();
      filterWin.refs.filename.focus();
      filterWin.refs.filename.select();
      return;
    }
    if (key === "ArrowUp" && document.activeElement === filterWin.refs.filename) {
      e.preventDefault();
      filterWin.refs.display.focus();
      filterWin.refs.display.select();
      return;
    }
    if (key === "Enter") {
      e.preventDefault();
      fwSetSector(2, { viaTab: true });
      return;
    }
    return; // normal typing in the name inputs
  }
  if (s === 2) {
    if (!e.ctrlKey && !e.metaKey && !e.altKey) {
      const d = ratingDigit(e);
      if (d > 0) {
        e.preventDefault();
        fwSetRating(d);
        return;
      }
    }
    if (key === "Backspace" || key === "Delete") {
      e.preventDefault();
      fwSetRating(0);
      return;
    }
    if (key === "ArrowLeft") {
      e.preventDefault();
      fwSetRating(filterWin.rating - 1);
      return;
    }
    if (key === "ArrowRight") {
      e.preventDefault();
      fwSetRating(filterWin.rating + 1);
      return;
    }
    return;
  }
  if (s === 3) {
    if (key === "ArrowDown" || key === "ArrowUp") {
      e.preventDefault();
      const len = filterWin.suggestions.length;
      if (len === 0) {
        fwFetchSuggest(filterWin.refs.tagInput.value.trim());
        return;
      }
      filterWin.suggIndex = key === "ArrowDown"
        ? (filterWin.suggIndex + 1) % len
        : (filterWin.suggIndex - 1 + len) % len;
      fwRenderSuggest();
      return;
    }
    if (key === "Enter") {
      e.preventDefault();
      const picked = filterWin.suggIndex >= 0 ? filterWin.suggestions[filterWin.suggIndex] : null;
      fwAddTag(picked ? picked.name : filterWin.refs.tagInput.value);
      return;
    }
    if (key === "Backspace" && filterWin.refs.tagInput.value === "" && filterWin.tags.length > 0) {
      e.preventDefault();
      fwRemoveTag(filterWin.tags[filterWin.tags.length - 1]);
      return;
    }
    return; // normal typing in the tag input
  }
  if (s === 4) {
    if (key === "ArrowLeft" || key === "ArrowUp") {
      e.preventDefault();
      fwGo(-1);
      return;
    }
    if (key === "ArrowRight" || key === "ArrowDown") {
      e.preventDefault();
      fwGo(1);
      return;
    }
    return;
  }
}

async function fwSaveCurrent() {
  const f = filterWin.item;
  if (!f) return true;
  let filename = filterWin.origFilename;
  if (filterWin.renameFile) {
    filename = (filterWin.filename || "").trim() || filterWin.origFilename;
    const ext = fwExt();
    if (ext && !/\.[^.]+$/.test(filename)) filename += ext;
    if (filename === "." || filename === ".." || /[\\/:*?"<>|]/.test(filename)) {
      fwNote("Недопустимое имя файла");
      return false;
    }
  }
  const requested = filename;
  try {
    const updated = await Api.EditFileUnique(f.id, filterWin.displayName.trim(), filename, filterWin.rating, filterWin.tags.slice());
    filterWin.item = updated;
    filterWin.queue[filterWin.index] = updated;
    filterWin.origFilename = updated.filename;
    filterWin.filename = updated.filename;
    filterWin.displayName = updated.customName || "";
    if (filterWin.refs.filename) filterWin.refs.filename.value = updated.filename;
    if (filterWin.refs.display) filterWin.refs.display.value = filterWin.displayName;
    fwSetRating(updated.rating || 0);
    if (filterWin.renameFile && updated.filename !== requested) {
      fwNote("Имя занято — файл сохранён как " + updated.filename);
    }
    return true;
  } catch (err) {
    console.error("filter save:", err);
    fwNote(String(err).replace(/^\w*Error:\s*/, ""));
    return false;
  }
}

async function fwGo(delta) {
  if (filterWin.busy) return;
  const next = filterWin.index + delta;
  if (next < 0 || next >= filterWin.queue.length) return;
  filterWin.busy = true;
  let ok = false;
  try {
    ok = await fwSaveCurrent();
    if (ok) {
      filterWin.index = next;
      await fwLoadCurrent();
    }
  } finally {
    filterWin.busy = false;
  }
  if (ok) {
    // After a switch we are in sector 1 with the whole name text selected.
    fwSetSector(1, { viaTab: true });
  } else if (filterWin.item) {
    // Save failed (for example a bad file name): back to the names sector
    // with the error note visible.
    fwSetSector(1, { viaTab: false });
  }
}

async function fwClose() {
  if (!filterWin.open || filterWin.busy) return;
  filterWin.busy = true;
  let ok = true;
  try {
    ok = await fwSaveCurrent();
  } finally {
    filterWin.busy = false;
  }
  if (!ok) return;
  filterWin.open = false;
  filterWin.item = null;
  filterWin.queue = [];
  filterWin.refs = {};
  closeOverlay();
  reload();
}

// ---------- wiring ----------

function bindUI() {
  els.search.addEventListener("input", reloadSoon);

  els.sortBtn.addEventListener("click", () => {
    els.sortMenu.hidden = !els.sortMenu.hidden;
  });

  els.fav.addEventListener("click", async () => {
    state.settings.ratingFirst = !state.settings.ratingFirst;
    els.fav.classList.toggle("active", state.settings.ratingFirst);
    await saveSettings();
    reload();
  });

  els.btnSettings.addEventListener("click", openSettings);
  els.btnMin.addEventListener("click", () => Window.Minimise());
  els.btnClose.addEventListener("click", openExitDialog);
  els.btnTags.addEventListener("click", () => toggleTags());
  els.btnRoots.addEventListener("click", () => openRootsOverlay());
  els.btnFilter.addEventListener("click", openFilterWindow);

  els.overlay.addEventListener("click", (e) => {
    if (e.target !== els.overlay) return;
    // The filter window is closed only on purpose (Esc / Готово / ✕): a
    // stray click on the dimmed background must not drop unsaved edits.
    if (filterWin.open) return;
    closeOverlay();
  });

  document.addEventListener("mousedown", (e) => {
    if (els.tagPanel.hidden) return;
    if (els.tagPanel.contains(e.target) || els.btnTags.contains(e.target)) return;
    closeTagPanel();
  });

  els.strip.addEventListener("dblclick", (e) => {
    if (e.target.closest("button, input, .menu")) return;
    Window.ToggleMaximise();
  });

  window.addEventListener("keydown", onKeyDown);
  // Showing the window from the tray/hotkey can drop DOM focus to body:
  // put it back into the search box.
  window.addEventListener("focus", () => {
    if (!document.activeElement || document.activeElement === document.body) {
      focusSearch();
    }
  });
  window.addEventListener("scroll", () => {
    paint();
    maybeLoadMore();
  }, { passive: true });

  window.addEventListener("resize", () => {
    computeLayout();
    paint();
  });
}

async function init() {
  state.system = await Api.SystemTheme();
  state.settings = await Api.Settings();
  applyTheme();
  els.sortLabel.textContent = SORT_LABELS[state.settings.sort] || SORT_LABELS[0];
  els.fav.classList.toggle("active", !!state.settings.ratingFirst);
  buildSortMenu();
  bindUI();
  await reload();
  // Typing filters the grid right after start; arrows still move the selection.
  els.search.focus();
  Events.On("changed", () => {
    reload();
    if (!els.tagPanel.hidden) refreshTags();
  });
  // Go emits "shown" on every show from the tray / hotkey: focus the search box.
  Events.On("shown", () => {
    focusSearch();
  });
  // After the window returns from the tray the WebView2 was suspended (R8):
  // refresh the list in case watcher events arrived while it slept.
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      reload();
      if (!els.tagPanel.hidden) refreshTags();
      focusSearch();
    }
  });

  // Dev/verification helper: /#tags, /#roots, /#settings, /#exit, /#edit open a panel.
  const h = location.hash.replace("#", "");
  if (h === "tags") openTagPanel();
  else if (h === "roots") openRootsOverlay();
  else if (h === "settings") openSettings();
  else if (h === "exit") openExitDialog();
  else if (h === "viewer") openViewer(0);
  else if (h === "filter") openFilterWindow();
  else if (h === "edit" || h === "editsuggest") {
    const first = state.files[0];
    if (first) {
      openEditor(first.id).then(() => {
        if (h !== "editsuggest") return;
        setTimeout(() => {
          const inputs = els.overlay.querySelectorAll(".edit-field input[type='text']");
          const tagsIn = inputs[2];
          if (tagsIn) {
            tagsIn.focus();
            tagsIn.value = "ко";
            tagsIn.dispatchEvent(new Event("input"));
          }
        }, 900);
      });
    }
  }
}

init().catch((err) => {
  console.error("init:", err);
  document.body.innerHTML = `<pre style="padding:20px">init error: ${err}</pre>`;
});
