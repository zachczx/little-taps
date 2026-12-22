import '@fontsource-variable/google-sans-flex/wght.css';
import '@fontsource/ibm-plex-mono/latin-400.css';
import './tokens.css';
import './app.css';
import App from './App.svelte';
import { applyTheme, storedTheme } from './theme.js';
import { mount } from 'svelte';

applyTheme(storedTheme());
mount(App, { target: document.getElementById('app') });
