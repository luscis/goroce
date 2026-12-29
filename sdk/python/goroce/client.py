"""Standard-library HTTP transport for GoRoCE. Mutations are never retried."""
import http.client
import ipaddress
import json
import os
from pathlib import Path
import ssl
from urllib.parse import quote, urlencode, urlsplit

from ._operations import Operations


class APIError(Exception):
    """An HTTP failure, optionally carrying a server-issued host-key review."""

    def __init__(self, status, message, host_key=None):
        self.status = status
        self.message = message
        self.host_key = host_key
        super().__init__(f"HTTP {status}: {message}")


class Client(Operations):
    """Use an origin without /api/v1 and exactly one token or session key."""

    def __init__(self, url=None, *, token=None, token_file=None, session=None,
                 ca_file=None, timeout=60):
        origin = url or os.getenv("GOROCE_URL") or "http://127.0.0.1:8080"
        u = urlsplit(origin)
        if (not u.hostname or u.username is not None or u.path not in ("", "/")
                or u.query or u.fragment or u.port == 0):
            raise ValueError("expected an origin without credentials, path or query")
        try:
            local = ipaddress.ip_address(u.hostname).is_loopback
        except ValueError:
            local = u.hostname == "localhost"
        if u.scheme != "https" and not (local and u.scheme == "http"):
            raise ValueError("use HTTPS for remote controllers")
        if token is None and session is None and token_file is None:
            token_file = os.getenv("GOROCE_TOKEN_FILE")
            if not token_file:
                token = os.getenv("GOROCE_TOKEN")
        if sum(x is not None for x in (token, token_file, session)) != 1:
            raise ValueError("provide one token, token_file or session")
        if token_file is not None:
            path = Path(token_file)
            if path.is_symlink() or not path.is_file() or (os.name == "posix" and path.stat().st_mode & 0o077):
                raise ValueError("expected a private token file (chmod 600)")
            token = path.read_text().strip()
        secret = token if session is None else session
        if not secret or not secret.isascii() or not secret.isprintable() or " " in secret:
            raise ValueError("invalid token or session key")
        self._authorization = ("Bearer " if session is None else "Session ") + secret
        self._url = u
        self._tls = ssl.create_default_context(cafile=ca_file) if u.scheme == "https" else None
        self._timeout = timeout

    @staticmethod
    def _segment(value, field):
        text = str(value)
        if value is None or text in ("", ".", "..") or any(c in text for c in "/\\\r\n"):
            raise ValueError("invalid path parameter")
        if field == "id" and not (text.isascii() and text.isdecimal() and 0 < int(text) < 2**63):
            raise ValueError("expected a positive ID")
        return quote(text, safe="")

    def _open(self, method, path, body, query, stream=False):
        if (path == "/join" or path.startswith("/join/")) and not self._tls:
            raise ValueError("node registration requires HTTPS")
        target = "/api/v1" + path
        if query:
            target += "?" + urlencode(query, doseq=True)
        headers = {"Authorization": self._authorization, "User-Agent": "goroce-python"}
        if body is not None:
            body = json.dumps(body, allow_nan=False).encode()
            headers["Content-Type"] = "application/json"
        if stream:
            headers["Accept"] = "text/event-stream"
        u = self._url
        if self._tls:
            conn = http.client.HTTPSConnection(u.hostname, u.port, timeout=self._timeout, context=self._tls)
        else:
            conn = http.client.HTTPConnection(u.hostname, u.port, timeout=self._timeout)
        try:
            conn.request(method, target, body, headers)
            response = conn.getresponse()
            if not 200 <= response.status < 300:
                with response:
                    message = response.read(8192).decode(errors="replace").strip()
                    review = response.getheader("X-GoRoCE-Host-Key")
                    try:
                        host_key = json.loads(review) if review else None
                    except json.JSONDecodeError:
                        host_key = None
                    raise APIError(response.status, message, host_key)
            return conn, response
        except BaseException:
            conn.close()
            raise

    def _request(self, method, path, *, body=None, query=None, binary=False, stream=False):
        if stream:
            return self._stream(method, path, query)
        conn, response = self._open(method, path, body, query)
        try:
            with response:
                data = response.read()
                if binary:
                    return data
                return json.loads(data) if data else None
        finally:
            conn.close()

    def _stream(self, method, path, query):
        conn, response = self._open(method, path, None, query, stream=True)
        try:
            with response:
                event = []
                for line in response:
                    line = line.rstrip(b"\r\n")
                    if line.startswith(b"data:"):
                        event.append(line[5:].lstrip(b" "))
                    elif not line and event:
                        yield json.loads(b"\n".join(event))
                        event.clear()
        finally:
            conn.close()
