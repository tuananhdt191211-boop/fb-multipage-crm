"""Outbound-only PagePilot worker. No local HTTP listener or chat credentials."""
import getpass
import os
import platform
import re
import time
import json
import urllib.request
import urllib.error

BASE = "https://fb-crm-backend.onrender.com/api/v1/omnivoice"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def serve(model, token, synthesize, base=BASE, limit=None):
    opener = urllib.request.build_opener(NoRedirect())
    count = 0
    connected = False
    while limit is None or count < limit:
        try:
            def post(path, payload=b""):
                req = urllib.request.Request(base + path, data=payload, headers={
                    "Authorization": "Bearer " + token, "Content-Type": "audio/mpeg"})
                with opener.open(req, timeout=45) as res:
                    return res.read(8192)

            raw = post("/poll")
            if not connected:
                print("Đã kết nối PagePilot. Nhấn Ctrl+C để dừng.", flush=True)
                connected = True
            if not raw:
                continue
            job = json.loads(raw)
            task = job["id"]
            if not re.fullmatch("[a-f0-9]{64}", task):
                raise ValueError()
            audio = b""
            try:
                lang, voice, text = job["language"], job["voice"], job["input"]
                if lang in ("vi", "en", "id", "fr", "pt", "de", "es") and voice in ("female", "male") and 0 < len(text) <= 600:
                    audio = synthesize(model, text, lang, voice)
            except Exception as exc:
                print("Không tạo được giọng.", type(exc).__name__, flush=True)
            post("/result/" + task, audio)
            count += 1
            print("Đã chuyển MP3." if audio else "Lượt tạo giọng thất bại.", flush=True)
        except urllib.error.HTTPError as exc:
            if exc.code in (401, 403):
                raise SystemExit("Mã kết nối hết hiệu lực. Hãy ghép lại từ PagePilot.")
            print("Máy chủ trả mã", exc.code, flush=True)
            time.sleep(4)
        except (OSError, ValueError, KeyError):
            connected = False
            print("Đang chờ kết nối lại…", flush=True)
            time.sleep(5)


if __name__ == "__main__":
    token = getpass.getpass("Dán mã ghép máy từ PagePilot rồi nhấn Enter (mã được ẩn): ").strip()
    if not re.fullmatch("[a-f0-9]{64}", token):
        raise SystemExit("Mã không hợp lệ.")
    os.environ.setdefault("OMNI_DEVICE", "mps" if platform.system() == "Darwin" and platform.machine() == "arm64" else "cpu")
    os.environ.setdefault("PYTORCH_ENABLE_MPS_FALLBACK", "1")
    from server import load_model, synthesize
    print("Đang nạp OmniVoice. Lần đầu cần tải hơn 3 GB dữ liệu.", flush=True)
    try:
        model = load_model()
    except Exception:
        if os.environ["OMNI_DEVICE"] != "mps":
            raise
        print("Không nạp được qua MPS. Chuyển sang CPU.")
        os.environ["OMNI_DEVICE"] = "cpu"
        model = load_model()
    serve(model, token, synthesize)
