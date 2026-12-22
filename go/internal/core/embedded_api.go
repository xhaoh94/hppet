package core

// EmbeddedAndroidKernelVersion 是随主包内嵌的 EasyTier 内核版本（fork 定制版）。
const EmbeddedAndroidKernelVersion = "v2.7.1-fastp2p"

// EnsureEmbeddedAndroidKernel 把内嵌内核解压到 kernels/<版本>/<abi>/ 下；
// 通过旁路 .sha256 校验内容，避免内核改动后文件大小恰好相同时误复用旧文件。
// 返回版本与安装路径。
func EnsureEmbeddedAndroidKernel(dataDir string) (version, path string, err error) {
	version = EmbeddedAndroidKernelVersion
	path = InstalledAndroidPath(dataDir, version)
	embedded, err := embeddedAndroidKernelBytes()
	if err != nil {
		return version, path, err
	}
	if err := ensureEmbeddedFile(path, embedded, 0o555); err != nil {
		return version, path, err
	}
	return version, path, nil
}
