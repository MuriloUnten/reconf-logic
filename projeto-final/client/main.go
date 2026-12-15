package main

import (
	"flag"
	"log"
	"strconv"

	"github.com/hajimehoshi/ebiten/v2"

	"reconf-logic/projeto-final/client/internal/ui"
)

func main() {
	host := flag.String("host", "192.168.1.100", "TCP server IP address (DE2)")
	port := flag.Int("port", 5000, "TCP server port")
	tcp := flag.Bool("tcp", false, "Connect to TCP server on startup")
	assetsDir := flag.String("assets", "", "Optional path to the assets directory")
	flag.Parse()

	// Also support positional args: client <IP> <PORT>
	args := flag.Args()
	startInTCP := *tcp
	resolvedHost := *host
	resolvedPort := *port
	if len(args) >= 1 {
		resolvedHost = args[0]
		startInTCP = true
	}
	if len(args) >= 2 {
		if p, err := strconv.Atoi(args[1]); err == nil && p > 0 {
			resolvedPort = p
		}
	}

	assets, err := ui.LoadAssets(*assetsDir)
	if err != nil {
		log.Fatalf("failed to load assets: %v", err)
	}

	ebiten.SetWindowSize(ui.ScreenWidth, ui.ScreenHeight)
	ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
	ebiten.SetWindowTitle("")

	game := ui.NewGame(assets, ui.Config{
		Host:       resolvedHost,
		Port:       resolvedPort,
		StartInTCP: startInTCP,
		AssetsDir:  *assetsDir,
	})
	if err := ebiten.RunGame(game); err != nil {
		log.Fatalf("UI runtime error: %v", err)
	}
}
