"""A realtime (Bayeux over websocket) server which accepts the first connection, drops
it once the client subscribed, and answers the handshake of every later connection with
successful=false (what a wrong tenant or password does), so that a running stream ends
with the handshake error of a reconnect. With the mode "first" it rejects the handshake
of the first connection too.

usage: reconnect_stub.py <portfile> [reconnect|first]
"""
import base64
import hashlib
import json
import socket
import struct
import sys
import threading

portfile = sys.argv[1]
reject_first = len(sys.argv) > 2 and sys.argv[2] == "first"
server = socket.socket()
server.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
server.bind(("127.0.0.1", 0))
server.listen(50)
with open(portfile, "w") as f:
    f.write(str(server.getsockname()[1]))

lock = threading.Lock()
connections = 0


def read_exact(conn, n):
    data = b""
    while len(data) < n:
        chunk = conn.recv(n - len(data))
        if not chunk:
            raise EOFError
        data += chunk
    return data


def read_frame(conn):
    b1, b2 = read_exact(conn, 2)
    opcode = b1 & 0x0F
    length = b2 & 0x7F
    if length == 126:
        length = struct.unpack(">H", read_exact(conn, 2))[0]
    elif length == 127:
        length = struct.unpack(">Q", read_exact(conn, 8))[0]
    mask = read_exact(conn, 4) if b2 & 0x80 else b""
    payload = read_exact(conn, length)
    if mask:
        payload = bytes(c ^ mask[i % 4] for i, c in enumerate(payload))
    return opcode, payload


def send_text(conn, text):
    payload = text.encode()
    header = b"\x81"
    if len(payload) < 126:
        header += bytes([len(payload)])
    else:
        header += b"\x7e" + struct.pack(">H", len(payload))
    conn.sendall(header + payload)


def handle(conn):
    global connections
    with lock:
        connections += 1
        first = connections == 1 and not reject_first
    try:
        data = b""
        while b"\r\n\r\n" not in data:
            chunk = conn.recv(4096)
            if not chunk:
                return
            data += chunk
        key = [l.split(b":", 1)[1].strip() for l in data.split(b"\r\n") if l.lower().startswith(b"sec-websocket-key")][0]
        accept = base64.b64encode(hashlib.sha1(key + b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest())
        conn.sendall(
            b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "
            + accept + b"\r\n\r\n"
        )
        while True:
            opcode, payload = read_frame(conn)
            if opcode == 8:
                return
            if opcode != 1:
                continue
            responses = []
            drop = False
            for msg in json.loads(payload):
                ok = True
                resp = {"id": msg.get("id"), "channel": msg["channel"], "clientId": msg.get("clientId")}
                if msg["channel"] == "/meta/handshake":
                    if first:
                        resp.update({"clientId": "stub-1", "version": "1.0", "supportedConnectionTypes": ["websocket"]})
                    else:
                        ok = False
                        resp["error"] = "401::Authentication failed"
                elif msg["channel"] == "/meta/connect":
                    resp["advice"] = {"interval": 0, "timeout": 60000, "reconnect": "retry"}
                elif msg["channel"] == "/meta/subscribe":
                    resp["subscription"] = msg.get("subscription")
                    drop = first
                resp["successful"] = ok
                responses.append(resp)
            send_text(conn, json.dumps(responses))
            if drop:
                return
    except (EOFError, OSError):
        pass
    finally:
        conn.close()


while True:
    c, _ = server.accept()
    threading.Thread(target=handle, args=(c,), daemon=True).start()
