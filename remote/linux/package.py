# SPDX-License-Identifier: AGPL-3.0-only
"""Assemble the local Linux Dev bundle from the two built Linux programs."""
import hashlib
from pathlib import Path
import shutil
import sys
import zipfile

root = Path(__file__).resolve().parents[2]
out = root / "target/remote-linux"
bundle = out / "hppet-dev-linux-amd64"
vendor = Path(sys.argv[1]).resolve()
if not (vendor / "modules.txt").is_file():
    raise SystemExit("Missing go mod vendor output")
bundle.mkdir(exist_ok=True)
for name in ("hppet-remote", "hppet-dev"):
    src = out / name
    with src.open("rb") as f:
        header = f.read(20)
        if header[:6] != b"\x7fELF\x02\x01" or header[18:] != b"\x3e\x00":
            raise SystemExit(f"{name} is not a Linux x64 executable")
    shutil.copy2(src, bundle / name)
for src in ("go/resources/icon.png", "remote/linux/install-dev.sh"):
    shutil.copy2(root / src, bundle / Path(src).name)

with zipfile.ZipFile(bundle / "hppet-remote-source.zip", "w", zipfile.ZIP_DEFLATED) as z:
    for name in ("LICENSE", "THIRD_PARTY_NOTICES.md", "go/go.mod", "go/go.sum", "go/mygo.json",
                 "remote/README.md", "remote/upstream/LICENSE", "remote/upstream/THIRD_PARTY_LICENSES.md",
                 "target/remote/cache/mbedtls-3.6.4.tar.bz2"):
        z.write(root / name, name)
    for name in ("remote/linux", "remote/upstream/linux", "remote/upstream/tailrtc",
                 "go/cmd/hppet-remote", "go/internal/remote"):
        for src in sorted((root / name).rglob("*")):
            if src.is_file() and (src.suffix in {".go", ".c", ".h", ".md", ".txt", ".sh", ".py", ".xml", ".service", ".rc", ".ico", ".png", ".syso"}
                                  or src.name == "LICENSE"):
                z.write(src, src.relative_to(root))
    for src in sorted((root / "go/internal/app").glob("remote*.go")):
        z.write(src, src.relative_to(root))
    for src in sorted(vendor.rglob("*")):
        if src.is_file() and src.suffix.lower() not in {".exe", ".dll", ".test"}:
            z.write(src, Path("go/vendor") / src.relative_to(vendor))

with (bundle / "SHA256SUMS").open("w", encoding="ascii", newline="\n") as checksums:
    for name in ("hppet-dev", "hppet-remote", "hppet-remote-source.zip", "icon.png", "install-dev.sh"):
        with (bundle / name).open("rb") as f:
            checksums.write(f"{hashlib.file_digest(f, 'sha256').hexdigest()}  {name}\n")
print(bundle)
