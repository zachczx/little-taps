//go:build desktop

package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var guiAssets embed.FS

func runGUI() error {
	app := &App{}
	return wails.Run(&options.App{
		Title:            "Small Wonder Scraper",
		Width:            1120,
		Height:           760,
		MinWidth:         780,
		MinHeight:        560,
		AssetServer:      &assetserver.Options{Assets: guiAssets},
		BackgroundColour: &options.RGBA{R: 247, G: 246, B: 242, A: 1},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
	})
}
