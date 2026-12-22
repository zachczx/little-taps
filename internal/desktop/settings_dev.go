//go:build (desktop || bindings) && dev

package desktop

// settingsFile keeps `wails dev`, which builds with the dev tag, from changing
// the settings of the installed app. The rest of the data folder is shared, so
// both still take the same device lock.
const settingsFile = "settings-dev.json"
