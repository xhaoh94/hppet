# hppet 发布流程

本文说明如何通过 GitHub Actions 构建 **Windows / Linux / Android** 三个平台的发布产物，以及如何创建 GitHub Release。

## 自动发布（推荐）

`Build All Platforms` 支持直接发布，**本地不需要下载任何构建产物**：

1. 同步版本号并推送（见 1.1）
2. 触发 workflow：

   ```bash
   gh workflow run build-all.yml --ref main \
     -f signed=true -f release=true -f draft=true -f version=0.2.0
   ```

3. 构建完成后，每个平台 job 会把产物重命名并直接上传到 `app-v<版本>` Release；
   `summary` job 会从 Release 取回 `.sig`，生成 `latest.json` 与 `SHA256SUMS.txt` 并上传
4. 核对 Release 资产无误后正式发布：

   ```bash
   gh release edit app-v0.2.0 --draft=false --latest
   ```

   `draft=false` 触发时 workflow 会直接发布 Release（不经过草稿）。客户端桌面更新优先读取
   `https://github.com/xhaoh94/hppet/releases/latest/download/latest.json`（Release 资产），
   raw main 分支的 `updates/latest.json` 仅作为备用端点。

## 0. 发布原则

- GitHub Actions 的 `Build All Platforms` workflow **只手动触发**，不通过 push 或 tag 自动发布。
- 只有维护者明确确认后才能把草稿 Release 改为正式发布。
- 项目版本号和 Android `versionCode` 必须递增，否则 Android 会拒绝覆盖安装。
- 桌面更新包必须用正式 minisign 私钥签名，客户端会拒绝无签名或签名错误的安装包。

## 1. 发布前准备

### 1.1 同步版本号

发布版本使用 `x.y.z`（例如 `0.2.0`），以下文件必须一致：

- `crates/hppet-core/Cargo.toml`
- `crates/hppet-ui/Cargo.toml`
- `crates/hppet-desktop/Cargo.toml`
- `crates/hppet-android/Cargo.toml`

Android 的 `versionName` / `versionCode` 由 Gradle 从 `crates/hppet-android/Cargo.toml` 读取并生成，不需要手工修改。
修改后运行一次：

```bash
cargo check -p hppet-desktop
```

### 1.2 配置 GitHub Actions Secrets

进入 GitHub 仓库：`Settings → Secrets and variables → Actions → New repository secret`。

#### 桌面更新签名（minisign）

| Secret | 说明 |
| --- | --- |
| `TAURI_SIGNING_PRIVATE_KEY` | 更新签名私钥内容（base64 编码的 minisign 私钥） |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | 私钥密码，没有密码时留空 |

私钥默认保存在本机 `~/.tauri/hppet-updater.key`，**不要提交到仓库**。
CI 使用 `tauri signer sign` 生成 `hppet-windows-x64-setup.exe.sig` 与 `hppet-linux-x86_64.AppImage.sig`。

#### Android 签名

| Secret | 说明 |
| --- | --- |
| `ANDROID_KEYSTORE_BASE64` | release keystore 文件的 base64 |
| `ANDROID_STORE_PASSWORD` | keystore 密码 |
| `ANDROID_KEY_ALIAS` | 密钥别名 |
| `ANDROID_KEY_PASSWORD` | 密钥密码 |

## 2. 本地验证（可选）

Windows 安装包由 `ci/installer.nsi` 生成，可以在本地验证：

```bash
cargo build --release -p hppet-desktop
makensis /DVERSION=0.2.0 ci/installer.nsi
```

Git Bash 下需要设置 `MSYS_NO_PATHCONV=1` 避免 `/D` 参数被当成路径。
安装包安装到 `%LOCALAPPDATA%\hppet`，支持旧版自更新的 `/P /UPDATE /R` 参数。

## 3. 发布资产命名

| 平台 | 资产 |
| --- | --- |
| Windows x64 | `hppet-windows-x64-setup.exe` + `.sig` |
| Linux x64 | `hppet-linux-x86_64.AppImage` + `.sig` |
| Android | `hppet-android-universal-release.apk` |

Android 客户端优先使用 `hppet-android-universal-release.apk`，没有时按设备 ABI 回退到
`hppet-android-arm64-release.apk` / `hppet-android-x86_64-release.apk`。
桌面客户端通过 `latest.json` 中的 `windows-x86_64` / `linux-x86_64` 键选择安装包。

## 4. 备用端点（可选）

Release 资产中的 `latest.json` 是首选来源。若需要同步 raw main 分支的备用清单：

```bash
gh release download app-v0.2.0 -p latest.json -D /tmp/rel
cp /tmp/rel/latest.json updates/latest.json
git add updates/latest.json
git commit -m "chore: publish updater manifest for v0.2.0"
git push origin main
```

## 5. 补发历史版本

重新触发 `Build All Platforms` 并传入对应 `version` 与 `release=true`，
或参考 `docs/RELEASE.md` 的步骤手动上传资产到已有 Release。