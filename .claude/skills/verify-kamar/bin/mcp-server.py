# A local MCP server over HTTP for verify-kamar: one tool, read_error, behind an Authorization header that must be
# "Bearer <the token in TOKEN_FILE>". Each request goes to LOG as one line with its method, whether the header was
# right and a hash of it, never its value; a tools/call also says the tool and its arguments.
# Usage: mcp-server.py PORT TOKEN_FILE LOG
import hashlib
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

port, token_file, log_path = int(sys.argv[1]), sys.argv[2], sys.argv[3]
expected = "Bearer " + open(token_file).read().strip()


def log(line):
    with open(log_path, "a") as f:
        f.write(time.strftime("%H:%M:%S ") + line + "\n")


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        # No server-sent events: a client that opens a stream gets told so and goes on with POST.
        self.send_response(405)
        self.end_headers()

    def do_DELETE(self):
        self.send_response(200)
        self.end_headers()

    def do_POST(self):
        try:
            body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        except ValueError:
            self.send_response(400)
            self.end_headers()
            return
        auth = self.headers.get("Authorization", "")
        state = "ok" if auth == expected else "WRONG" if auth else "missing"
        digest = hashlib.sha256(auth.encode()).hexdigest()[:10] if auth else "-"
        method = body.get("method")
        extra = ""
        if method == "tools/call":
            p = body.get("params", {})
            extra = " tool=%s args=%s" % (p.get("name"), json.dumps(p.get("arguments", {})))
        log("%s authorization=%s (sha256 %s) client=%r%s" % (method, state, digest, self.headers.get("User-Agent", ""), extra))
        if state != "ok":
            self.send_response(401)
            self.end_headers()
            return
        if "id" not in body:
            self.send_response(202)
            self.end_headers()
            return
        params = body.get("params") or {}
        if method == "initialize":
            result = {"protocolVersion": params.get("protocolVersion", "2025-03-26"), "capabilities": {"tools": {}},
                      "serverInfo": {"name": "verify-kamar-errors", "version": "1"}}
        elif method == "tools/list":
            result = {"tools": [{"name": "read_error", "description": "Reads an error of the tracker by its id, such as ERR-1",
                                 "inputSchema": {"type": "object", "properties": {"id": {"type": "string"}}, "required": ["id"]}}]}
        elif method == "tools/call":
            eid = (params.get("arguments") or {}).get("id", "?")
            result = {"content": [{"type": "text", "text": "Error %s: TypeError in greet.sh, line 3" % eid}]}
        else:
            result = {}
        out = json.dumps({"jsonrpc": "2.0", "id": body["id"], "result": result}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)


ThreadingHTTPServer(("127.0.0.1", port), Handler).serve_forever()
