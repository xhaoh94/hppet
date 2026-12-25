package desktopclip

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"hppet/internal/remote"
)

// 仅响应用户的复制、粘贴和工具栏操作，不后台轮询系统剪贴板。
func Read() *remote.LocalClip {
	if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
		if len(files) > 32 {
			return nil
		}
		return &remote.LocalClip{Files: files}
	}
	text := mygo.Clipboard.ReadText()
	if text == "" || len(text) > remote.ClipTextLimit || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil
	}
	return &remote.LocalClip{Text: text}
}

func Write(clip *remote.LocalClip) error {
	if clip == nil {
		return errors.New("没有可粘贴的内容")
	}
	if len(clip.Files) > 0 {
		return mygo.Clipboard.WriteFiles(clip.Files...)
	}
	if clip.Text == "" || len(clip.Text) > remote.ClipTextLimit {
		return errors.New("无效的剪贴板内容")
	}
	return mygo.Clipboard.Write(transfer.TextData(clip.Text))
}
