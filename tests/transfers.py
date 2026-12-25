"""Exercise proxy upgrades and streaming transfers on local synthetic sites."""
import base64
import hashlib
from http.server import BaseHTTPRequestHandler, HTTPServer
import io
import os
import socket
import threading
import time
import zipfile

from lab_api import api, file, job, reject, site

assert not api()["sites"]


class Echo(BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"

    def do_GET(self):
        assert self.headers["Host"]=="proxy.example.test"
        assert self.headers["X-Real-IP"]=="127.0.0.1"
        assert self.headers["X-Forwarded-Proto"]=="http"
        if self.headers.get("Upgrade","").lower()!="websocket":
            self.send_response(200)
            self.send_header("Content-Length","2")
            self.end_headers()
            self.wfile.write(b"ok")
            return
        assert "upgrade" in self.headers["Connection"].lower()
        handshake=self.headers["Sec-WebSocket-Key"]+"258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        self.send_response(101)
        self.send_header("Upgrade","websocket")
        self.send_header("Connection","Upgrade")
        self.send_header("Sec-WebSocket-Accept",base64.b64encode(hashlib.sha1(handshake.encode()).digest()).decode())
        self.end_headers()
        assert self.rfile.read(2)==bytes([129,132])
        mask=self.rfile.read(4)
        payload=bytes(a ^ b for a,b in zip(mask,self.rfile.read(4)))
        self.wfile.write(bytes([129,4])+payload)
        self.close_connection=True


with HTTPServer(("127.0.0.1",0),Echo) as server:
    threading.Thread(target=server.serve_forever,daemon=True).start()
    key=job("create",kind="proxy",domain="proxy.example.test",port=server.server_port)
    site("proxy.example.test",b"ok")
    with socket.create_connection(("127.0.0.1",80),timeout=6) as connection:
        nonce=base64.b64encode(os.urandom(16))
        connection.sendall(b"GET / HTTP/1.1\r\nHost: proxy.example.test\r\nUpgrade: websocket\r\n"
                           b"Connection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: "+nonce+b"\r\n\r\n")
        with connection.makefile("rb") as stream:
            assert b"101" in stream.readline()
            for _ in range(30):
                if stream.readline()==b"\r\n":
                    break
            mask=os.urandom(4)
            connection.sendall(bytes([129,132])+mask+bytes(a^b for a,b in zip(mask,b"ping")))
            assert stream.read(6)==bytes([129,4])+b"ping"
    server.shutdown()
    job("delete",id=key,confirm="proxy.example.test")
    print("PASS HTTP forwarding and bidirectional WebSocket message")


key=job("create",kind="static",domain="transfer.example.test")
data=bytes(range(256))*32768
file(key,"upload","8m.bin",data,"yes")
assert data==api("hosting/files?action=download&id="+key+"&path=8m.bin",raw=True)
reject(lambda:file(key,"upload","8m.bin",b"replace"))
reject(lambda:file(key,"read","8m.bin"))
assert data==api("hosting/files?action=download&id="+key+"&path=8m.bin",raw=True)
buf=io.BytesIO()
with zipfile.ZipFile(buf,"w") as z:
    z.writestr("first.txt",b"unused")
    z.writestr("../outside.txt",b"unused")
file(key,"upload","invalid.zip",buf.getvalue(),"yes")
reject(lambda:file(key,"extract","invalid.zip",{},"yes"))
assert "first.txt" not in {x["name"] for x in file(key,"list")["items"]}
site("transfer.example.test",b"ready for your files")
for _ in range(10):
    logs=api("hosting/logs?id="+key+"&type=access")["logs"]
    if "GET / HTTP" in logs: break
    time.sleep(.2)
assert "GET / HTTP" in logs
job("delete",id=key,confirm="transfer.example.test")
print("PASS 8 MiB transfer, file replacement guard, archive validation and access log")
