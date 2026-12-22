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
	app := &App{mica: supportsMica()}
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
		Title:            "Little Taps",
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
		Windows:       windowOptions(theme, app.mica),
		OnStartup:     app.startup,
		OnDomReady:    app.domReady,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "little-taps-desktop-v1",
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

// windowOptions colours the title bar to match the canvas the command bar sits
// on. With Mica both are left to Windows, so one backdrop runs from the title
// bar through the page.
func windowOptions(theme windows.Theme, mica bool) *windows.Options {
	// Colours are 0x00BBGGRR, from --color-canvas, --color-ink, --color-muted and
	// --color-rule in frontend/src/tokens.css, in light and dark mode.
	colours := &windows.ThemeSettings{
		LightModeTitleBar:          0x00EBEDEB,
		LightModeTitleBarInactive:  0x00EBEDEB,
		LightModeTitleText:         0x001B1C1A,
		LightModeTitleTextInactive: 0x00464843,
		LightModeBorder:            0x00C5C8C3,
		LightModeBorderInactive:    0x00C5C8C3,
		DarkModeTitleBar:           0x000E0F0D,
		DarkModeTitleBarInactive:   0x000E0F0D,
		DarkModeTitleText:          0x00E1E3E1,
		DarkModeTitleTextInactive:  0x00C5C8C3,
		DarkModeBorder:             0x00464843,
		DarkModeBorderInactive:     0x00464843,
	}
	if !mica {
		return &windows.Options{Theme: theme, CustomTheme: colours}
	}
	// DWMWA_COLOR_NONE, 0xFFFFFFFE, lets the backdrop through. The default,
	// 0xFFFFFFFF, turns into the accent colour on a PC that shows it on title bars.
	const noColour = -2
	colours.LightModeTitleBar, colours.LightModeTitleBarInactive = noColour, noColour
	colours.DarkModeTitleBar, colours.DarkModeTitleBarInactive = noColour, noColour
	return &windows.Options{
		Theme:                theme,
		CustomTheme:          colours,
		WindowIsTranslucent:  true,
		WebviewIsTransparent: true,
		BackdropType:         windows.Mica,
	}
}
