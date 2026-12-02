"""A server which answers the token request of a notification2 subscription and
never answers the websocket upgrade.

usage: handshake_hang_stub.py <portfile>
"""
import base64
import hashlib
import hmac
import json
import socket
import sys
import threading

portfile = sys.argv[1]
server = socket.socket()
server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
server.bind(("127.0.0.1", 0))
server.listen(50)
with open(portfile, "w") as f:
    f.write(str(server.getsockname()[1]))


def b64(data):
    return base64.urlsafe_b64encode(json.dumps(data).encode()).rstrip(b"=").decode()


def token():
    head = b64({"alg": "HS256", "typ": "JWT"})
    claims = b64({"iss": "stub", "aud": "stub", "exp": 4102444800, "iat": 1, "sub": "s", "jti": "j",
                  "topic": "t1/c8y/sub", "shared": "false"})
    sig = base64.urlsafe_b64encode(hmac.new(b"k", (head + "." + claims).encode(), hashlib.sha256).digest()).rstrip(b"=").decode()
    return head + "." + claims + "." + sig


def handle(conn):
    data = b""
    while b"\r\n\r\n" not in data:
        chunk = conn.recv(4096)
        if not chunk:
            return
        data += chunk
    if b"upgrade: websocket" in data.lower():
        while conn.recv(4096):
            pass
        return
    length = 0
    for line in data.split(b"\r\n"):
        if line.lower().startswith(b"content-length:"):
            length = int(line.split(b":", 1)[1])
    body = data.split(b"\r\n\r\n", 1)[1]
    while len(body) < length:
        body += conn.recv(4096)
    out = json.dumps({"token": token()}).encode()
    conn.sendall(b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: "
                 + str(len(out)).encode() + b"\r\n\r\n" + out)
    conn.close()


while True:
    c, _ = server.accept()
    threading.Thread(target=handle, args=(c,), daemon=True).start()
