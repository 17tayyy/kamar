# /// script
# requires-python = ">=3.10"
# dependencies = [
#   "faster-whisper>=1.2",
#   "av<16",
#   "nvidia-cublas-cu12; sys_platform == 'linux'",
#   "nvidia-cudnn-cu12==9.*; sys_platform == 'linux'",
# ]
# ///
"""Transcribe speech for kamar on this machine: faster-whisper behind OpenAI's transcription API, on localhost.

kamar whisper runs it with uv, which brings what it needs; kamar's voice settings then point at
http://127.0.0.1:8178/v1/audio/transcriptions. The model loads once and stays
in memory; on an NVIDIA GPU it runs there, elsewhere on the CPU. Audio never leaves the machine.
"""

import argparse
import json
import os
import sys
import tempfile
import threading
from email.parser import BytesParser
from email.policy import HTTP
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def cuda_libraries() -> str:
    """The folders of the CUDA libraries pip installed, which the loader has to know before the process starts."""
    dirs = []
    for name in ("nvidia.cublas.lib", "nvidia.cudnn.lib"):
        try:
            module = __import__(name, fromlist=["_"])
            dirs.extend(module.__path__)
        except ImportError:
            pass
    return os.pathsep.join(dirs)


def reexec_with_cuda() -> None:
    libs = cuda_libraries()
    if libs and os.environ.get("KAMAR_WHISPER_LIBS") != libs:
        env = dict(os.environ, KAMAR_WHISPER_LIBS=libs)
        env["LD_LIBRARY_PATH"] = os.pathsep.join(p for p in (libs, os.environ.get("LD_LIBRARY_PATH", "")) if p)
        os.execve(sys.executable, [sys.executable, *sys.argv], env)


def load(model: str, device: str):
    import ctranslate2
    from faster_whisper import WhisperModel

    if device == "auto":
        device = "cuda" if ctranslate2.get_cuda_device_count() > 0 else "cpu"
    compute = "float16" if device == "cuda" else "int8"
    m = WhisperModel(model, device=device, compute_type=compute)
    import numpy

    list(m.transcribe(numpy.zeros(16000, dtype=numpy.float32))[0])
    return m, device


def form(headers, body: bytes) -> dict:
    """The fields of a multipart/form-data body: name to bytes."""
    msg = BytesParser(policy=HTTP).parsebytes(b"Content-Type: " + headers["Content-Type"].encode() + b"\r\n\r\n" + body)
    out = {}
    for part in msg.iter_parts():
        name = part.get_param("name", header="content-disposition")
        if name:
            out[name] = part.get_payload(decode=True) or b""
    return out


def main() -> None:
    reexec_with_cuda()
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=8178)
    ap.add_argument("--model", default="large-v3-turbo")
    ap.add_argument("--device", default="auto", choices=["auto", "cuda", "cpu"])
    args = ap.parse_args()

    model, device = load(args.model, args.device)
    lock = threading.Lock()
    print(f"whisper {args.model} on {device}, at http://{args.host}:{args.port}/v1/audio/transcriptions", flush=True)

    class Handler(BaseHTTPRequestHandler):
        def reply(self, status: int, value: dict) -> None:
            data = json.dumps(value).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:
            if self.path == "/health":
                self.reply(200, {"ok": True, "model": args.model, "device": device})
            else:
                self.reply(404, {"error": "no such path"})

        def do_POST(self) -> None:
            if self.path.split("?")[0] != "/v1/audio/transcriptions":
                self.reply(404, {"error": "no such path"})
                return
            size = int(self.headers.get("Content-Length") or 0)
            if size <= 0 or size > 50 << 20:
                self.reply(413, {"error": "send between 1 byte and 50 MB of audio"})
                return
            fields = form(self.headers, self.rfile.read(size))
            audio = fields.get("file")
            if not audio:
                self.reply(400, {"error": "send the audio as the file field"})
                return
            language = (fields.get("language") or b"").decode() or None
            prompt = (fields.get("prompt") or b"").decode() or None
            with tempfile.NamedTemporaryFile(suffix=".audio") as f:
                f.write(audio)
                f.flush()
                try:
                    with lock:
                        segments, _ = model.transcribe(f.name, language=language, initial_prompt=prompt, beam_size=1, vad_filter=True)
                        text = "".join(s.text for s in segments).strip()
                except Exception as e:  # a recording the decoder cannot read
                    self.reply(400, {"error": f"could not transcribe it: {e}"})
                    return
            self.reply(200, {"text": text})

        def log_message(self, *_) -> None:
            pass

    ThreadingHTTPServer((args.host, args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
