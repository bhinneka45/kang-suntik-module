#!/usr/bin/env python3
"""Dijalankan di dalam `unshare -n`. Argumen: perintah untuk menjalankan daemon."""
import fcntl, os, socket, struct, subprocess, sys, threading, time

APP_UID, GID = 10500, 23333
HERE = os.path.dirname(os.path.abspath(__file__))
FW = os.path.join(HERE, "..", "module", "fw.sh")

def ioctl(req, data):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        fcntl.ioctl(s, req, data)

def setaddr(req, name, ip):
    ioctl(req, struct.pack("16sH2s4s8s", name, socket.AF_INET, b"", socket.inet_aton(ip), b""))

ioctl(0x8914, struct.pack("16sH", b"lo", 0x1 | 0x40))  # lo up
setaddr(0x8916, b"lo:1", "203.0.113.10")               # alamat "publik"
setaddr(0x891C, b"lo:1", "255.255.255.0")

def web():
    s = socket.create_server(("203.0.113.10", 80))
    while True:
        c, _ = s.accept()
        c.recv(100)
        c.sendall(b"halo")
        c.close()

def dns():  # menjawab dengan menggemakan pertanyaan, bit QR dinyalakan
    s = socket.create_server(("203.0.113.53", 53))
    while True:
        c, _ = s.accept()
        d = c.recv(512)
        c.sendall(d[:4] + bytes([d[4] | 0x80]) + d[5:])
        c.close()

for f in (web, dns):
    threading.Thread(target=f, daemon=True).start()

def app(code):
    return subprocess.run([sys.executable, "-I", "-c", "import socket\n" + code],
                          user=APP_UID, group=APP_UID, extra_groups=[],
                          capture_output=True, text=True, timeout=20)

TCP = "s=socket.create_connection(('203.0.113.10',80),5); s.sendall(b'x'); print(s.recv(9).decode())"
UDP_DNS = ("s=socket.socket(2,2); s.settimeout(5); s.sendto(b'\\x12\\x34\\x01\\x00\\x00\\x01'+bytes(6),('203.0.113.99',53));"
           "print(s.recv(512)[:3].hex())")
UDP = "s=socket.socket(2,2); s.settimeout(2); s.connect(('203.0.113.10',9999)); s.send(b'x'); s.recv(1)"

daemon = subprocess.Popen(sys.argv[1:])
failed = []
def check(name, ok, info=""):
    print(("LULUS " if ok else "GAGAL ") + name, info if not ok else "")
    if not ok:
        failed.append(name)
try:
    time.sleep(3)
    assert daemon.poll() is None, "daemon mati"
    subprocess.run(["sh", FW, "up", str(GID)], check=True)
    r = app(TCP); check("TCP lewat daemon", r.stdout.strip() == "halo", r.stderr)
    r = app(UDP_DNS); check("DNS lewat daemon", r.stdout.strip() == "123481", r.stdout + r.stderr)
    r = app(UDP); check("UDP lain ditolak", "PermissionError" in r.stderr or "Refused" in r.stderr, r.stderr)
    daemon.terminate(); daemon.wait(10)
    r = app(TCP); check("tanpa daemon tidak bocor", r.returncode != 0, r.stdout)
    subprocess.run(["sh", FW, "down"], check=True)
    r = app(TCP); check("normal setelah dimatikan", r.stdout.strip() == "halo", r.stderr)
    left = subprocess.run("iptables-save; ip6tables-save", shell=True, capture_output=True, text=True).stdout
    check("aturan bersih", "KS_" not in left, left)
finally:
    daemon.kill()
sys.exit(1 if failed else 0)
