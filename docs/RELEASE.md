# hppet 发布流程

本文说明如何通过 GitHub Actions 构建 **Windows / Linux / Android** 三个平台的发布产物，以及如何手动创建 GitHub Release。

## 0. 发布原则

- GitHub Actions 的 `Build All Platforms` workflow **只构建并上传 artifact**，不会自动创建 Release。
- 只有维护者明确确认后才能执行本文第 5 步创建 Release。
- 不通过 `push` 或 tag 自动发布；所有发布从 `workflow_dispatch` 手动开始。
- 项目版本号、Android `versionCode` 和签名密钥必须一次性确认，避免覆盖安装失败。

## 1. 发布前准备

### 1.1 同步版本号

发布版本使用 `x.y.z`（例如 `0.1.3`），以下文件必须一致：

- `package.json`
- `package-lock.json`（顶层 `version` 字段）
- `src-tauri/Cargo.toml`
- `src-tauri/Cargo.lock`（`hppet` 包版本）
- `src-tauri/tauri.conf.json`

修改后运行一次：

```bash
cargo check --manifest-path src-tauri/Cargo.toml
npm run build
```

`src-tauri/gen/android/app/tauri.properties` 由 Tauri CLI 生成，不需要手工修改；Android 的 `versionCode` 会随应用版本递增。

### 1.2 配置 GitHub Actions Secrets

进入 GitHub 仓库：

```text
Settings → Secrets and variables → Actions → New repository secret
```

#### 桌面端 Tauri updater 签名

| Secret | 内容 |
|---|---|
| `TAURI_SIGNING_PRIVATE_KEY` | `~/.tauri/hppet-updater.key` 的完整内容 |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | 生成密钥时设置的密码；没有密码则留空 |

如果还没有密钥，先生成并妥善备份；生成后需要把公钥同步到 `src-tauri/tauri.conf.json` 的 `plugins.updater.pubkey`：

```bash
npx tauri signer generate -w ~/.tauri/hppet-updater.key
```

私钥绝不能提交到仓库。

#### Android release keystore

| Secret | 内容 |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | release keystore 的 Base64 字符串 |
| `ANDROID_STORE_PASSWORD` | keystore 密码 |
| `ANDROID_KEY_ALIAS` | key alias |
| `ANDROID_KEY_PASSWORD` | key 密码 |

keystore 只保存在本地或密码管理器，不要提交。还没有 release keystore 时，可以先生成一个并备份：

```bash
keytool -genkeypair -v \
  -keystore hppet-release.keystore \
  -alias hppet -keyalg RSA -keysize 2048 -validity 10000
```

Base64 可用以下方式生成（Git Bash / Linux）：

```bash
base64 -w0 hppet-release.keystore
```

Windows PowerShell：

```powershell
[Convert]::ToBase64String([IO.File]::ReadAllBytes("hppet-release.keystore")) |
  Set-Clipboard
```

正式发布必须始终使用同一个 Android keystore；更换签名后，旧版本无法覆盖安装。

## 2. 触发构建

打开：

```text
Actions → Build All Platforms → Run workflow
```

参数：

- `signed`：正式发布必须选择 **true**
- `version`：可选，填写本次版本号用于校验；留空则使用仓库当前版本

也可以使用 `gh`：

```bash
gh workflow run build-all.yml -f signed=true -f version=0.1.3
gh run list --workflow=build-all.yml
gh run watch <run-id>
```

构建任务：

| Job | 内容 |
|---|---|
| `validate` | 检查各文件版本一致 |
| `windows` | Windows x64 NSIS 安装包 |
| `linux` | Linux x64 `.deb` + `.AppImage` |
| `android` | Android arm64-v8a + x86_64 APK |
| `summary` | 汇总提示，不创建 Release |

`artifact` 默认保留 14 天，正式发布前请及时下载。

## 3. 下载并整理产物

```bash
mkdir -p releases/app-v0.1.3
gh run download <run-id> -D releases/app-v0.1.3
```

`gh run download` 会按 artifact 名创建子目录：

```text
releases/app-v0.1.3/
  hppet-windows-x64/
  hppet-linux-x64/
  hppet-android/
```

先把子目录中的文件展平到发布目录：

```bash
find releases/app-v0.1.3 -mindepth 2 -type f \
  -exec cp {} releases/app-v0.1.3/ \;
rm -rf releases/app-v0.1.3/hppet-windows-x64 \
       releases/app-v0.1.3/hppet-linux-x64 \
       releases/app-v0.1.3/hppet-android
```

按客户端约定的文件名重命名：

| 平台 | 目标文件名 |
|---|---|
| Windows | `hppet-windows-x64-setup.exe` + `hppet-windows-x64-setup.exe.sig` |
| Linux | `hppet-linux-x86_64.AppImage` + `.sig`（如有）；同时保留 `.deb` |
| Android | `hppet-android-arm64-release.apk`、`hppet-android-x86_64-release.apk` |

`.sig` 必须和对应安装包一起上传，不能修改内容或文件名后缀。

生成校验文件：

```bash
cd releases/app-v0.1.3
sha256sum hppet-* > SHA256SUMS.txt
```

## 4. 发布前检查

- [ ] `signed=true` 构建成功，Windows / Linux 均有 `.sig`
- [ ] APK 使用正式 release keystore 签名，且与上一版相同
- [ ] 三个平台版本号一致
- [ ] Windows 安装包可以安装并启动
- [ ] Linux AppImage 和 `.deb` 至少各验证一台机器
- [ ] Android arm64 真机安装、启动、连接测试
- [ ] `THIRD_PARTY_NOTICES.md` 和 `EasyTier-LICENSE.txt` 仍在包内
- [ ] `updates/latest.json` 尚未提前指向未发布资产

## 5. 创建 GitHub Release

> 本节只能在维护者明确要求发布时执行。

先用 draft 创建 Release，确认资产无误后再发布：

```bash
gh release create app-v0.1.3 \
  --title "hppet v0.1.3" \
  --notes "hppet v0.1.3" \
  --draft \
  releases/app-v0.1.3/*
```

检查 Release 页面：

- tag 为 `app-v0.1.3`
- 资产文件名和客户端 updater 约定一致
- `.sig` 与安装包成对存在
- Android APK 未被 GitHub 自动压缩/改名

如果使用上面的 `releases/app-v0.1.3/*` glob，创建前确认目录里只剩文件而不是 artifact 子目录。确认后发布：

```bash
gh release edit app-v0.1.3 --draft=false
```

也可以在 GitHub Release 页面点击 **Publish release**。

> Android 客户端只读取最新的非 prerelease `app-v*` Release；draft 不会对客户端可见。

## 6. 更新桌面自动更新清单

桌面端 updater 读取仓库 main 分支的：

```text
updates/latest.json
```

Release 发布后，把平台 URL 和 `.sig` 内容写入清单。示例：

```json
{
  "version": "0.1.3",
  "notes": "hppet v0.1.3",
  "pub_date": "2026-12-09T00:00:00Z",
  "platforms": {
    "windows-x86_64": {
      "signature": "（hppet-windows-x64-setup.exe.sig 的完整内容）",
      "url": "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.3/hppet-windows-x64-setup.exe"
    },
    "linux-x86_64": {
      "signature": "（AppImage .sig 的完整内容）",
      "url": "https://github.com/xhaoh94/hppet/releases/download/app-v0.1.3/hppet-linux-x86_64.AppImage"
    }
  }
}
```

然后提交并推送：

```bash
git add updates/latest.json
git commit -m "chore: update desktop updater manifest for v0.1.3"
git push
```

注意顺序：**先发布 Release，再更新 `updates/latest.json`**。如果清单先指向 draft/不存在资产，客户端会检查失败。

Linux 的 `.deb` 不参与 Tauri 桌面 updater；自动更新只使用 AppImage。Windows 只上传 NSIS 安装包即可。

## 7. Android 内核发布（独立流程）

Android JNI 内核不在 app 发布 workflow 中构建，统一使用独立仓库 [xhaoh94/hppet_kernel](https://github.com/xhaoh94/hppet_kernel)：

```text
hppet_kernel → Actions → Build EasyTier JNI → Run workflow
```

填写 EasyTier tag（例如 `v2.7.1`）后，workflow 会构建并创建 `kernel-v2.7.1` Release，包含：

- `libeasytier_android_jni-<abi>-<tag>.so`
- `manifest.json`
- `SHA256SUMS.txt`

app 的 Android 客户端从 `hppet_kernel` 的 `kernel-*` Release 下载对应内核；桌面端则直接下载 EasyTier 官方 Release 的内核，不需要在 app 发布时打包。

FFI 仍由 `hppet_kernel` 的 **Build EasyTier FFI** workflow 独立发布为 `ffi-<tag>`，与 app 发布流程无关。

## 8. 回滚与补发

- 不要删除已发布 Release 的 tag 后重建同名 tag，客户端可能缓存旧清单。
- 发布错误版本时，优先发布一个新的 patch 版本，而不是覆盖旧资产。
- 必须替换资产时使用：

  ```bash
  gh release upload app-v0.1.3 <file> --clobber
  ```

  替换后同步更新 `updates/latest.json` 的签名和校验值。
- 如果 Android APK 签名不一致，不能通过覆盖安装修复，只能换新版本号并让用户卸载旧包。

## 9. 已知限制

- `signed=false` 只用于测试：Windows/Linux 不生成 updater `.sig`，Android 使用临时 debug keystore，不能用于自动更新。
- Windows 安装包目前没有 Authenticode 代码签名，可能出现 SmartScreen 提示；正式分发可另配代码签名证书。
- GitHub Actions 只能验证编译和打包，不能替代 TUN、VPN、niri/Wayland、真机安装等运行时测试。
- Android 发布前必须确认 `versionCode` 递增，且 release keystore 与上一版一致。