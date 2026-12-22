// platypus-desktop shows the web UI in a window of its own. The pages talk
// to the servers themselves, as in a browser.
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"github.com/WangYihang/Platypus/desktop/internal/page"
)

//go:embed all:frontend/dist
var dist embed.FS

func main() {
	assets, err := fs.Sub(dist, "frontend/dist")
	if err != nil {
		log.Fatalf("assets: %v", err)
	}
	if err := wails.Run(&options.App{
		Title:            "Platypus Desktop",
		Width:            1280,
		Height:           800,
		AssetServer:      &assetserver.Options{Assets: assets, Handler: page.Fallback(assets)},
		OnStartup:        func(context.Context) { askWhereToSave() },
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
	}); err != nil {
		log.Fatalf("wails: %v", err)
	}
}
