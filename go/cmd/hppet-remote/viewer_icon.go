//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed icon.png
var viewerIcon []byte

var viewerIconBitmap struct {
	once   sync.Once
	bitmap *ui.Bitmap
}

func viewerBrandIcon() *ui.Bitmap {
	viewerIconBitmap.once.Do(func() {
		viewerIconBitmap.bitmap, _ = ui.DecodeBitmap(viewerIcon)
	})
	return viewerIconBitmap.bitmap
}
