package platform

// OpenURL 用系统默认浏览器打开链接。
func OpenURL(url string) error {
	return ShellOpen(url, "")
}
