"""Local reconnect test for the Mac worker. Standard library only, no model download."""
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch

import mac_worker

TASK = "a" * 64


def run(steps, limit=1):
    """Each step answers one request: an HTTP status, (status, body), or None to drop the line."""
    seen, steps = [], list(steps)

    class Handler(BaseHTTPRequestHandler):
        def do_POST(self):
            body = self.rfile.read(int(self.headers.get("content-length", 0)))
            seen.append((self.path, body, self.headers["user-agent"]))
            step = steps.pop(0)
            if step is None:
                self.close_connection = True
                return
            if step == "truncated":
                self.send_response(200)
                self.send_header("Content-Length", "500")
                self.end_headers()
                self.wfile.write(b"{")
                return
            status, data = step if isinstance(step, tuple) else (step, b"")
            self.send_response(status)
            if status != 204:
                self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def log_message(self, *args):
            pass

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with patch.object(mac_worker.time, "sleep"):
            mac_worker.serve(None, "b" * 64, lambda *args: b"mp3", f"http://127.0.0.1:{server.server_port}", limit)
    finally:
        server.shutdown()
        server.server_close()
    assert not steps
    return seen


def test_worker():
    job = (200, json.dumps(dict(id=TASK, input="Xin chào", voice="female", language="vi")).encode())
    # Restarts, blocked requests, dropped and truncated replies must all be retried.
    seen = run([503, 502, 403, None, "truncated", 204, job, None, 503, 204])
    assert [x[:2] for x in seen[-3:]] == [("/result/" + TASK, b"mp3")] * 3
    assert all(x[2].startswith("PagePilot-Mac/") for x in seen)
    # An expired task is dropped and the next one is served.
    run([job, 409, job, 204])
    # Only a revoked token stops the worker.
    try:
        run([401])
    except SystemExit:
        pass
    else:
        raise AssertionError("revoked token must stop the worker")
    assert mac_worker.tls_context().cert_store_stats()["x509_ca"] > 0


if __name__ == "__main__":
    test_worker()
    print("PASS Mac worker reconnect")
