//go:build desktop

package desktop

import (
	"io/fs"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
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
	return wails.Run(&options.App{
		Title:            "Small Wonder Scraper",
		Width:            width,
		Height:           height,
		MinWidth:         minWindowWidth,
		MinHeight:        minWindowHeight,
		WindowStartState: startState,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 247, G: 246, B: 242, A: 1},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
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
