"""Outbound-only PagePilot worker. No local HTTP listener or chat credentials."""
import getpass
import http.client
import os
import platform
import re
import ssl
import time
import json
import urllib.request
import urllib.error

BASE = "https://fb-crm-backend.onrender.com/api/v1/omnivoice"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def tls_context():
    """Python from python.org ships without root certificates for urllib, so add certifi's."""
    context = ssl.create_default_context()
    try:
        import certifi
        context.load_verify_locations(certifi.where())
    except (ImportError, OSError):
        pass
    return context


def explain(exc):
    reason = getattr(exc, "reason", exc)
    if isinstance(reason, ssl.SSLCertVerificationError):
        return "Không xác minh được chứng chỉ HTTPS. Kiểm tra ngày giờ của Mac, VPN hoặc phần mềm diệt virus."
    return f"{type(reason).__name__}: {reason}"


def serve(model, token, synthesize, base=BASE, limit=None):
    opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPSHandler(context=tls_context()))
    count = 0
    connected = False
    while limit is None or count < limit:
        try:
            def post(path, payload=b""):
                req = urllib.request.Request(base + path, data=payload, headers={
                    "Authorization": "Bearer " + token, "Content-Type": "audio/mpeg",
                    "User-Agent": "PagePilot-Mac/1.0"})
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
            # The server accepts each result once, so resending after a dropped connection is safe.
            for wait in (1, 2, None):
                try:
                    post("/result/" + task, audio)
                    break
                except (OSError, http.client.HTTPException) as exc:
                    if wait is None or (isinstance(exc, urllib.error.HTTPError) and exc.code < 500):
                        raise
                    time.sleep(wait)
            count += 1
            print("Đã chuyển MP3." if audio else "Lượt tạo giọng thất bại.", flush=True)
        except urllib.error.HTTPError as exc:
            if exc.code == 401:
                raise SystemExit("Mã kết nối hết hiệu lực. Hãy ghép lại từ PagePilot.")
            if exc.code == 409:
                print("Lượt tạo giọng đã hết hạn chờ. Tiếp tục nhận lượt mới.", flush=True)
                continue
            connected = False
            print("Máy chủ tạm thời chưa sẵn sàng, mã", exc.code, "- đang thử lại…", flush=True)
            time.sleep(4)
        except (OSError, http.client.HTTPException, ValueError, KeyError) as exc:
            connected = False
            print("Mất kết nối, đang thử lại…", explain(exc), flush=True)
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
