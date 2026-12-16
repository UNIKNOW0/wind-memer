// 9 preset themes from Open Color (https://yeun.github.io/open-color/).
// 4 light + 5 dark; 2 of the dark themes are full black.
// Each theme has exactly 2 colors: background and text.

export const THEMES = [
  { id: "gray-light",   label: "Gray",     bg: "#f8f9fa", fg: "#212529", light: true },
  { id: "blue-light",   label: "Blue",     bg: "#e7f5ff", fg: "#212529", light: true },
  { id: "green-light",  label: "Green",    bg: "#ebfbee", fg: "#212529", light: true },
  { id: "orange-light", label: "Orange",   bg: "#fff4e6", fg: "#212529", light: true },
  { id: "gray-dark",    label: "Gray",     bg: "#212529", fg: "#f8f9fa", light: false },
  { id: "blue-dark",    label: "Blue",     bg: "#1864ab", fg: "#e7f5ff", light: false },
  { id: "violet-dark",  label: "Violet",   bg: "#5f3dc4", fg: "#f3f0ff", light: false },
  { id: "black-white",  label: "Black",    bg: "#000000", fg: "#ffffff", light: false },
  { id: "black-yellow", label: "Black+",   bg: "#000000", fg: "#ffd43b", light: false },
];

export const DEFAULT_LIGHT_ID = "gray-light";
export const DEFAULT_DARK_ID = "black-white";

export function themeByID(id) {
  return THEMES.find((t) => t.id === id) || null;
}
