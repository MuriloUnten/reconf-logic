package ui

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// Assets holds all loaded sprites and font sources used by the UI.
type Assets struct {
	Dir         string
	Board       *ebiten.Image
	Pieces      map[string]*ebiten.Image
	FontRegular *text.GoTextFaceSource
	FontBold    *text.GoTextFaceSource
	FontMono    *text.GoTextFaceSource
}

// ResolveAssetsDir locates the project's assets folder automatically if explicitDir is empty.
func ResolveAssetsDir(explicitDir string) (string, error) {
	if explicitDir != "" {
		if hasRequiredAssets(explicitDir) {
			return explicitDir, nil
		}
		return "", fmt.Errorf("assets directory %q is missing board/8_bit.png or pieces/*.png", explicitDir)
	}

	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}

	for _, root := range roots {
		cur := filepath.Clean(root)
		for depth := 0; depth < 6; depth++ {
			candidate := filepath.Join(cur, "assets")
			if hasRequiredAssets(candidate) {
				return candidate, nil
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	return "", fmt.Errorf("could not locate assets directory automatically; pass -assets=<path>")
}

func hasRequiredAssets(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "board", "8_bit.png")); err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "pieces", "wk.png")); err != nil {
		return false
	}
	return true
}

// LoadAssets reads the board texture, piece sprites, and embedded Go fonts.
func LoadAssets(assetsDir string) (*Assets, error) {
	resolved, err := ResolveAssetsDir(assetsDir)
	if err != nil {
		return nil, err
	}

	boardImg, err := loadPNGImage(filepath.Join(resolved, "board", "8_bit.png"))
	if err != nil {
		return nil, fmt.Errorf("load board sprite: %w", err)
	}

	pieceKeys := []string{
		"wp", "wn", "wb", "wr", "wq", "wk",
		"bp", "bn", "bb", "br", "bq", "bk",
	}
	pieces := make(map[string]*ebiten.Image, len(pieceKeys))
	for _, key := range pieceKeys {
		img, err := loadPNGImage(filepath.Join(resolved, "pieces", key+".png"))
		if err != nil {
			return nil, fmt.Errorf("load piece %s: %w", key, err)
		}
		pieces[key] = img
	}

	regSrc, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		return nil, fmt.Errorf("load regular font: %w", err)
	}
	boldSrc, err := text.NewGoTextFaceSource(bytes.NewReader(gobold.TTF))
	if err != nil {
		return nil, fmt.Errorf("load bold font: %w", err)
	}
	monoSrc, err := text.NewGoTextFaceSource(bytes.NewReader(gomono.TTF))
	if err != nil {
		return nil, fmt.Errorf("load mono font: %w", err)
	}

	return &Assets{
		Dir:         resolved,
		Board:       boardImg,
		Pieces:      pieces,
		FontRegular: regSrc,
		FontBold:    boldSrc,
		FontMono:    monoSrc,
	}, nil
}

func loadPNGImage(path string) (*ebiten.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	decoded, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	return ebiten.NewImageFromImage(decoded), nil
}
