"""PagePilot speech bridge. Run one worker behind an HTTPS reverse proxy."""
import asyncio
from contextlib import asynccontextmanager
import os
import secrets
import subprocess
import threading

import numpy as np
from fastapi import FastAPI, HTTPException, Request, Response


def load_model():
    import torch
    from omnivoice import OmniVoice

    device = os.getenv("OMNI_DEVICE", "cuda:0")
    return OmniVoice.from_pretrained(
        os.getenv("OMNI_MODEL_PATH", "k2-fsa/OmniVoice"), device_map=device,
        dtype=torch.float32 if device == "cpu" else torch.float16,
    )


def synthesize(model, text, language, voice):
    samples = model.generate(text=text, language=language, instruct=voice)[0]
    pcm = np.asarray(samples, dtype="<f4").ravel()
    if not 6000 <= pcm.size <= 24000 * 180 or not np.isfinite(pcm).all() or np.max(np.abs(pcm)) < 0.001:
        raise ValueError("invalid audio")
    return subprocess.run([
        "ffmpeg", "-v", "error", "-f", "f32le", "-ar", "24000", "-ac", "1",
        "-i", "pipe:0", "-f", "mp3", "-b:a", "128k", "pipe:1"
    ], input=pcm.tobytes(), stdout=subprocess.PIPE, check=True, timeout=15).stdout


def create_app(loader=load_model):
    lock = threading.Lock()

    @asynccontextmanager
    async def lifespan(app):
        token = os.environ["PAGEPILOT_OMNIVOICE_TOKEN"].strip()
        if len(token) < 32 or not token.isascii():
            raise ValueError("Set a long random service token")
        app.state.auth = ("Bearer " + token).encode()
        app.state.model = loader()
        yield

    app = FastAPI(lifespan=lifespan, docs_url=None, redoc_url=None, openapi_url=None)

    @app.get("/health")
    def health():
        return {"ready": True}

    @app.post("/v1/audio/speech")
    async def speech(request: Request):
        if not secrets.compare_digest(request.headers.get("authorization", "").encode(), app.state.auth):
            raise HTTPException(401)
        size = request.headers.get("content-length", "")
        if not size.isdecimal() or len(size) > 5 or int(size) > 8192:
            raise HTTPException(413)
        try:
            obj = await request.json()
        except ValueError:
            raise HTTPException(400)
        if not isinstance(obj, dict) or set(obj) != {"input", "language", "voice"}:
            raise HTTPException(400)
        text, lang, voice = obj["input"], obj["language"], obj["voice"]
        if (not isinstance(text, str) or not text.strip() or len(text) > 600
                or lang not in ("vi", "en", "es", "fr", "de", "pt", "id")
                or voice not in ("male", "female")):
            raise HTTPException(400)

        def generate():
            if not lock.acquire(blocking=False):
                raise HTTPException(429)
            try:
                return synthesize(app.state.model, text, lang, voice)
            except Exception:
                raise HTTPException(502) from None
            finally:
                lock.release()

        audio = await asyncio.to_thread(generate)
        return Response(audio, media_type="audio/mpeg", headers={"Cache-Control": "no-store"})

    return app


app = create_app()
