// Applies the Theme setting, system, light or dark, to the page by setting
// data-theme on the root element. System follows Windows and keeps
// following it while the window is open. The setting is also kept in
// localStorage so the first paint uses it before the saved settings load.
const systemDark = window.matchMedia('(prefers-color-scheme: dark)');
let current = 'system';

function paint() {
  const dark = current === 'dark' || (current === 'system' && systemDark.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
}

systemDark.addEventListener('change', paint);

export function applyTheme(theme) {
  current = theme === 'light' || theme === 'dark' ? theme : 'system';
  localStorage.setItem('theme', current);
  paint();
}

export function storedTheme() {
  return localStorage.getItem('theme') || 'system';
}

// Whether the window sits on Windows' Mica backdrop, so the canvas is left clear
// for it. Kept like the theme, for the first paint; the app then says for certain.
export function applyMica(on) {
  localStorage.setItem('mica', on ? '1' : '');
  document.documentElement.toggleAttribute('data-mica', on);
}

export function storedMica() {
  return localStorage.getItem('mica') === '1';
}
