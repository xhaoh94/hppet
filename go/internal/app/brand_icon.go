package app

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed brand-icon.png
var brandIconPNG []byte

var brandIconState struct {
	once   sync.Once
	bitmap *ui.Bitmap
}

func sidebarBrandIcon() *ui.Bitmap {
	brandIconState.once.Do(func() {
		brandIconState.bitmap, _ = ui.DecodeBitmap(brandIconPNG)
	})
	return brandIconState.bitmap
}
