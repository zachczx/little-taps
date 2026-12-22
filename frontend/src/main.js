import '@fontsource-variable/google-sans-flex/wght.css';
import '@fontsource/ibm-plex-mono/latin-400.css';
import './tokens.css';
import './app.css';
import App from './App.svelte';
import { callGo } from './bridge.js';
import { applyMica, applyTheme, storedMica, storedTheme } from './theme.js';
import { mount } from 'svelte';

applyTheme(storedTheme());
applyMica(storedMica());
callGo('UsesMica').then(applyMica, () => applyMica(false));
mount(App, { target: document.getElementById('app') });
