"""Deterministic private test double, never a production AI service."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import json


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path == "/v2/decide":
            result = {"grade": "A", "sprayer_on": payload["humidity_rh"] < 80,
                      "sprayer_reason": "local-stub", "anomaly": {"verdict": "normal"}}
        elif self.path in ("/v1/anomaly-detect", "/v1/push-reading"):
            result = {"is_anomaly": False}
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(result).encode())


if __name__ == "__main__":
    HTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
