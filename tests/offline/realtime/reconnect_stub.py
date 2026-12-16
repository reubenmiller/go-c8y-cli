"""A realtime (Bayeux over websocket) server which accepts the first connection, drops
it once the client subscribed, and answers the handshake of every later connection with
successful=false (what a wrong tenant or password does), so that a running stream ends
with the handshake error of a reconnect. With the mode "first" it rejects the handshake
of the first connection too.

Two more modes: "nosubscribe" completes the handshake and never answers a subscribe (a
platform which is slow to answer), and "rejectresub" answers the subscribe of the first
connection, drops it, and then answers the handshake of the next connection and rejects
its subscribe (successful=false, what the platform does for an id which does not exist).

The mode "unavailable" drops the first connection after the subscribe, answers the websocket
upgrade of the second connection with 503 (a platform which restarts) and accepts every later
connection, so the command reconnects.

usage: reconnect_stub.py <portfile> [reconnect|first|nosubscribe|rejectresub|unavailable]
"""
import base64
import hashlib
import json
import socket
import struct
import sys
import threading

portfile = sys.argv[1]
mode = sys.argv[2] if len(sys.argv) > 2 else "reconnect"
reject_first = mode == "first"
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
        # in these modes every connection completes the handshake
        handshake_ok = first or mode in ("nosubscribe", "rejectresub", "unavailable")
        refuse = mode == "unavailable" and connections == 2
    try:
        data = b""
        while b"\r\n\r\n" not in data:
            chunk = conn.recv(4096)
            if not chunk:
                return
            data += chunk
        if refuse:
            body = b'{"error":"general/internalError","message":"Service Unavailable"}'
            conn.sendall(b"HTTP/1.1 503 Service Unavailable\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: "
                         + str(len(body)).encode() + b"\r\n\r\n" + body)
            return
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
                    if handshake_ok:
                        resp.update({"clientId": "stub-1", "version": "1.0", "supportedConnectionTypes": ["websocket"]})
                    else:
                        ok = False
                        resp["error"] = "401::Authentication failed"
                elif msg["channel"] == "/meta/connect":
                    resp["advice"] = {"interval": 0, "timeout": 60000, "reconnect": "retry"}
                elif msg["channel"] == "/meta/subscribe":
                    if mode == "nosubscribe":
                        continue
                    resp["subscription"] = msg.get("subscription")
                    drop = first
                    if mode == "rejectresub" and not first:
                        ok = False
                resp["successful"] = ok
                responses.append(resp)
            if responses:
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
