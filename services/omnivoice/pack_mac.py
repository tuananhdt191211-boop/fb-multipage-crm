"""Rebuild the static download after editing worker sources."""
from pathlib import Path
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

root = Path(__file__).resolve().parent
with ZipFile(root.parents[1] / "web-vue/public/PagePilot-Mac.zip", "w") as archive:
    for name in ["PagePilot.command", "mac_worker.py", "server.py", "MAC.md"]:
        info = ZipInfo("PagePilot-Mac/" + name, (2026, 1, 1, 0, 0, 0))
        info.create_system = 3
        info.external_attr = (0o100755 if name.endswith(".command") else 0o100644) << 16
        archive.writestr(info, (root / name).read_bytes(), compress_type=ZIP_DEFLATED)
