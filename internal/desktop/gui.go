//go:build desktop

package desktop

import (
	"io/fs"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Run opens the desktop window and serves the built frontend from assets.
func Run(assets fs.FS) error {
	app := &App{}
	saved := app.LoadSettings()
	width := saved.WindowWidth
	if width < minWindowWidth {
		width = defaultWindowWidth
	}
	height := saved.WindowHeight
	if height < minWindowHeight {
		height = defaultWindowHeight
	}
	startState := options.Normal
	if saved.WindowMaximized {
		startState = options.Maximised
	}
	// The page paints its own theme; the window background shows before it
	// loads, so match the saved theme to avoid a flash.
	r, g, b := windowBackground(usesDark(saved.Theme))
	background := &options.RGBA{R: r, G: g, B: b, A: 255}
	theme := windows.SystemDefault
	switch saved.Theme {
	case themeLight:
		theme = windows.Light
	case themeDark:
		theme = windows.Dark
	}
	return wails.Run(&options.App{
		Title:            "Small Wonder Scraper",
		Width:            width,
		Height:           height,
		MinWidth:         minWindowWidth,
		MinHeight:        minWindowHeight,
		WindowStartState: startState,
		// A window with a saved position starts hidden; domReady moves it,
		// then shows it.
		StartHidden:      saved.WindowHasPos && !saved.WindowMaximized,
		AssetServer:      &assetserver.Options{Assets: assets, Handler: app.photoHandler()},
		BackgroundColour: background,
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: true,
			CSSDropProperty:    "--wails-drop-target",
			CSSDropValue:       "drop",
		},
		Windows: &windows.Options{
			Theme: theme,
			// Title bar colours match the command bar rail in light and dark mode.
			// Colours are 0x00BBGGRR.
			CustomTheme: &windows.ThemeSettings{
				LightModeTitleBar:          0x00EAF0F1,
				LightModeTitleBarInactive:  0x00EAF0F1,
				LightModeTitleText:         0x002B301D,
				LightModeTitleTextInactive: 0x005F6753,
				LightModeBorder:            0x00CFD8CD,
				LightModeBorderInactive:    0x00CFD8CD,
				DarkModeTitleBar:           0x00151711,
				DarkModeTitleBarInactive:   0x00151711,
				DarkModeTitleText:          0x00E7EBE4,
				DarkModeTitleTextInactive:  0x00A8B09F,
				DarkModeBorder:             0x003C4233,
				DarkModeBorderInactive:     0x003C4233,
			},
		},
		OnStartup:     app.startup,
		OnDomReady:    app.domReady,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "small-wonder-scraper-desktop-v1",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					wailsruntime.WindowUnminimise(app.ctx)
					wailsruntime.Show(app.ctx)
				}
			},
		},
		Bind: []interface{}{app},
	})
}
