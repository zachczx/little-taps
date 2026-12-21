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
