#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
export PYTHONDONTWRITEBYTECODE=1
work="$HOME/Library/Application Support/PagePilot/OmniVoice"
mkdir -p "$work"
if [[ "$(uname -m)" != arm64 ]]; then
 echo "Bản này cần Apple Silicon và Terminal chạy ở chế độ arm64."
 exit 1
fi
if [[ ! -x "$work/venv/bin/python" ]]; then
 if command -v python3.12 >/dev/null; then python3.12 -m venv "$work/venv"
 elif command -v python3.11 >/dev/null; then python3.11 -m venv "$work/venv"
 elif command -v uv >/dev/null; then uv venv --python 3.12 --seed "$work/venv"
 else
 echo "Cần Python 3.12. Cài từ python.org rồi mở lại PagePilot.command."
 exit 1
 fi
fi
py="$work/venv/bin/python"
if [[ ! -e "$work/installed-v1" ]]; then
 echo "Cài OmniVoice vào thư mục riêng. Lần đầu cần khoảng 8 GB dung lượng trống."
 "$py" -m pip install 'torch==2.8.0' 'torchaudio==2.8.0' 'transformers==5.5.4' 'numpy<2.4' accelerate librosa soundfile pydub webdataset tensorboardx fastapi imageio-ffmpeg certifi
 "$py" -m pip install --no-deps 'omnivoice==0.2.1'
 "$py" -c 'from omnivoice import OmniVoice'
 touch "$work/installed-v1"
fi
ln -sf "$("$py" -c 'import imageio_ffmpeg; print(imageio_ffmpeg.get_ffmpeg_exe())')" "$work/venv/bin/ffmpeg"
export PATH="$work/venv/bin:$PATH"
# Giữ máy không tự ngủ khi cửa sổ này còn mở, tránh rớt kết nối.
exec caffeinate -i "$py" -B mac_worker.py
