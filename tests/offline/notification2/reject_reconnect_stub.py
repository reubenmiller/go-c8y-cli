"""A server which answers the token request of a notification2 subscription,
accepts the first websocket upgrade and drops the connection at once, and
answers every later upgrade (the reconnect) with the HTTP status 403.

With the mode "first401" the first upgrade is refused too, with 401 and the HTML error
page of the platform (Jetty), as a refused first connect is.

usage: reject_reconnect_stub.py <portfile> [first401]
"""
import base64
import hashlib
import hmac
import json
import socket
import sys
import threading

portfile = sys.argv[1]
mode = sys.argv[2] if len(sys.argv) > 2 else ""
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


upgrades = 0
lock = threading.Lock()


def handle(conn):
    data = b""
    while b"\r\n\r\n" not in data:
        chunk = conn.recv(4096)
        if not chunk:
            return
        data += chunk
    if b"upgrade: websocket" in data.lower():
        global upgrades
        with lock:
            upgrades += 1
            first = upgrades == 1
        if first and mode == "first401":
            message = "Failed to create producer/consumer: Exception when verifying claims of Notifications 2.0 token ending validtoken : JWT strings must contain exactly 2 period characters. Found: 0"
            body = ("<html>\n<head>\n<meta http-equiv=\"Content-Type\" content=\"text/html;charset=ISO-8859-1\"/>\n"
                    "<title>Error 401 %s</title>\n</head>\n<body><h2>HTTP ERROR 401 %s</h2>\n</body>\n</html>\n" % (message, message)).encode()
            conn.sendall(b"HTTP/1.1 401 Unauthorized\r\nContent-Type: text/html;charset=iso-8859-1\r\nConnection: close\r\nContent-Length: "
                         + str(len(body)).encode() + b"\r\n\r\n" + body)
            conn.close()
            return
        if not first:
            body = b'{"error":"general/forbidden","message":"subscription was deleted"}'
            conn.sendall(b"HTTP/1.1 403 Forbidden\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: "
                         + str(len(body)).encode() + b"\r\n\r\n" + body)
            conn.close()
            return
        key = b""
        for line in data.split(b"\r\n"):
            if line.lower().startswith(b"sec-websocket-key:"):
                key = line.split(b":", 1)[1].strip()
        accept = base64.b64encode(hashlib.sha1(key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest())
        conn.sendall(b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "
                     + accept + b"\r\n\r\n")
        conn.close()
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
