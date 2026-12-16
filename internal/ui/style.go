package ui

import (
	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
	gtk "github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// style — стилизация сетки и карточек (§7.3–7.5).
// Бейдж рейтинга скрыт по умолчанию (opacity:0), виден при :hover / .selected;
// у аудиокарточек всегда видим (§7.4).
const style = `
button.card {
	background: transparent;
	box-shadow: none;
	border-radius: 10px;
	padding: 0;
	min-height: 0;
}

/* Верхняя панель (§7.1): контент-виджет (не titlebar) — не пропадает в fullscreen.
   По умолчанию у окна остаётся стандартный заголовок с кнопкой закрытия. */
.topbar {
	background-color: rgba(255, 255, 255, 0.06);
	padding: 8px 12px;
}

/* Выделение карточки (§7.3): золотой контур (в тему ★) + бейдж рейтинга.
   Без него навигация стрелками не видна: .selected раньше влиял только на бейдж. */
button.card:hover {
	outline: 2px solid rgba(245, 197, 24, 0.55);
}

button.card.selected {
	outline: 3px solid #f5c518;
}

/* §12: файл скопирован в буфер — зелёный контур на 400 мс (Grid.FlashSelected). */
button.card.copied-flash {
	outline: 3px solid #2ecc71;
}

/* Изображение: превью кэшируется ≤300px (Фаза 4), карточка — 240px.
   Масштабирование под размер слота делает GtkPicture через content-fit=contain
   (см. buildCard в card.go); CSS здесь только класс .thumb. */
.badge {
	opacity: 0;
	margin: 6px;
	font-weight: bold;
}

button.card:hover .badge,
button.card.selected .badge,
button.audio .badge {
	opacity: 1;
}

.audio-card {
	background-color: rgba(255, 255, 255, 0.08);
	border-radius: 10px;
	padding: 10px;
}

.audio-name {
	font-size: x-large;
}

.sidebar {
	border-right: 1px solid rgba(127, 127, 127, 0.3);
	padding: 8px;
	min-width: 180px;
}

.sidebar-title {
	font-weight: bold;
	margin-bottom: 6px;
}

button.tagrow {
	background: transparent;
	box-shadow: none;
	border-radius: 6px;
}

.statusbar {
	padding: 4px 12px;
	border-top: 1px solid rgba(127, 127, 127, 0.3);
}

/* ★-тумблер (§7.1): активный вариант подсвечиваем золотым. */
button.star-toggle {
	background: transparent;
	box-shadow: none;
	border-radius: 6px;
	font-size: large;
}

button.star-toggle.active {
	color: #f5c518;
}

/* Автокомплит тегов (§8): popover со списком #tag (count). */
.suggest {
	padding: 4px;
	background-color: rgba(24, 24, 28, 0.96);
	border-radius: 8px;
}

button.suggest-row {
	background: transparent;
	box-shadow: none;
	border-radius: 6px;
	padding: 4px 8px;
}

button.suggest-row.selected {
	background-color: rgba(245, 197, 24, 0.28);
}

/* Диалог редактирования (§10): подписи полей и строка ошибки. */
.editdialog {
	padding: 8px;
}

.edit-label {
	margin-top: 4px;
}

/* Место под строку ошибки зарезервировано (min-height) — диалог не дёргается, когда ошибка появляется. */
.edit-error {
	color: #ff6b6b;
	min-height: 1em;
}

/* Контекстное меню тега по ПКМ (§7.6). */
.tagmenu {
	padding: 4px;
	background-color: rgba(24, 24, 28, 0.96);
	border-radius: 8px;
}

button.menu-item {
	background: transparent;
	box-shadow: none;
	border-radius: 6px;
	padding: 4px 10px;
}

/* §11: просмотрщик — чёрный фон под картинкой/видео (окно отдельное, класс у слота). */
.viewer-slot {
	background-color: #000;
}
`

// applyCSS — глобальный провайдер приложения (приоритет = GTK_STYLE_PROVIDER_PRIORITY_APPLICATION).
func applyCSS() {
	provider := gtk.NewCSSProvider()
	provider.LoadFromString(style)
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), provider, 800)
}
