import '@fontsource/ibm-plex-sans/latin-400.css';
import '@fontsource/ibm-plex-sans/latin-500.css';
import '@fontsource/ibm-plex-sans/latin-600.css';
import '@fontsource/ibm-plex-sans/latin-700.css';
import '@fontsource/ibm-plex-mono/latin-400.css';
import '@fontsource/ibm-plex-mono/latin-500.css';
import '@fontsource/ibm-plex-mono/latin-600.css';
import '@fontsource/ibm-plex-mono/latin-700.css';
import './tokens.css';
import './app.css';
import App from './App.svelte';
import { applyTheme, storedTheme } from './theme.js';
import { mount } from 'svelte';

applyTheme(storedTheme());
mount(App, { target: document.getElementById('app') });
