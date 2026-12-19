#!/usr/bin/env python3
"""Dijalankan di dalam `unshare -n`. Argumen: perintah untuk menjalankan daemon."""
import fcntl, os, re, signal, socket, struct, subprocess, sys, threading, time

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

def web():  # "x..." dijawab halo; permintaan HTTP dijawab 204 seperti pengecekan Android
    s = socket.create_server(("203.0.113.10", 80))
    while True:
        c, _ = s.accept()
        d = c.recv(500)
        c.sendall(b"HTTP/1.1 204 No Content\r\n\r\n" if d.startswith(b"GET ") else b"halo")
        c.close()

def udp_dns():  # hanya terjangkau bila DNS tidak dibelokkan ke daemon
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("203.0.113.99", 53))
    while True:
        d, a = s.recvfrom(512)
        s.sendto(b"\xde\xad\xbe" + d[3:], a)

def udp_echo():
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("203.0.113.10", 9998))
    while True:
        d, a = s.recvfrom(100)
        s.sendto(d, a)

def dns():  # pertanyaan wajar dijawab A 203.0.113.10; yang lain digemakan dengan bit QR
    s = socket.create_server(("203.0.113.53", 53))
    while True:
        c, _ = s.accept()
        d = c.recv(512)
        q = d[2:]
        if len(q) > 17 and q[4:6] == b"\x00\x01":
            end = 12
            while q[end] != 0:
                end += q[end] + 1
            end += 5
            r = q[:2] + b"\x81\x80\x00\x01\x00\x01\x00\x00\x00\x00" + q[12:end]
            r += b"\xc0\x0c\x00\x01\x00\x01\x00\x00\x00\x3c\x00\x04" + socket.inet_aton("203.0.113.10")
            c.sendall(struct.pack(">H", len(r)) + r)
        else:
            c.sendall(d[:4] + bytes([d[4] | 0x80]) + d[5:])
        c.close()

for f in (web, dns, udp_echo, udp_dns):
    threading.Thread(target=f, daemon=True).start()

def run_as(uid, argv):
    return subprocess.run(argv, user=uid, group=uid, extra_groups=[],
                          capture_output=True, text=True, timeout=30)

def app(code, uid=APP_UID):
    return run_as(uid, [sys.executable, "-I", "-c", "import socket\n" + code])

KSD = sys.argv[-1]  # e2e.sh mendapat biner ksd sebagai argumen terakhir
STATS = "/tmp/ks_stats_e2e"

TCP = "s=socket.create_connection(('203.0.113.10',80),5); s.sendall(b'x'); print(s.recv(9).decode())"
UDP_DNS = ("s=socket.socket(2,2); s.settimeout(5); s.sendto(b'\\x12\\x34\\x01\\x00\\x00\\x01'+bytes(6),('203.0.113.99',53));"
           "print(s.recv(512)[:3].hex())")
UDP = "s=socket.socket(2,2); s.settimeout(2); s.connect(('203.0.113.10',9999)); s.send(b'x'); s.recv(1)"
UDP_OK = "s=socket.socket(2,2); s.settimeout(3); s.connect(('203.0.113.10',9998)); s.send(b'ping'); print(s.recv(9).decode())"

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
    r = app(UDP_OK); check("UDP aplikasi tidak lolos (pantulan tak kembali)", r.stdout.strip() != "ping", r.stdout)
    r = app(UDP_OK, 1000); check("UDP milik sistem (uid 1000) tidak disentuh", r.stdout.strip() == "ping", r.stderr)
    for uid in (1000, 1073):
        r = app(TCP, uid); check("TCP uid %d lewat daemon" % uid, r.stdout.strip() == "halo", r.stderr)
    r = app(TCP, 2000); check("uid 2000 (shell) tidak disentuh", r.stdout.strip() == "halo", r.stderr)
    r = run_as(APP_UID, [KSD, "-probe", "-probe-dns", "203.0.113.99:53", "-probe-ip", "203.0.113.10", "-probe-tls-port", "", "-probe-extra=false"])
    check("ksd -probe sebagai aplikasi", r.returncode == 0 and r.stdout.count("OK   ") == 5, r.stdout + r.stderr)
    os.kill(daemon.pid, signal.SIGUSR1); time.sleep(1)
    st = open(STATS).read() if os.path.exists(STATS) else ""
    m = re.search(r"TCP dibelokkan ke daemon: (\d+) \(berhasil (\d+)", st)
    check("statistik daemon", bool(m) and int(m.group(1)) >= 6 and int(m.group(2)) >= 6 and "DNS diterima: 0" not in st and "port 80:" in st, st)
    daemon.terminate(); daemon.wait(10)
    r = app(TCP); check("tanpa daemon tidak bocor", r.returncode != 0, r.stdout)
    for uid in (1000, 1073):
        r = app(TCP, uid); check("tanpa daemon uid %d tidak bocor" % uid, r.returncode != 0, r.stdout)
    r = app(TCP, 2000); check("tanpa daemon uid 2000 tetap normal", r.stdout.strip() == "halo", r.stderr)
    subprocess.run(["sh", FW, "down"], check=True)
    r = app(TCP); check("normal setelah dimatikan", r.stdout.strip() == "halo", r.stderr)
    # Mode DNS langsung: DNS tidak dibelokkan, TCP tetap tertutup tanpa daemon.
    subprocess.run(["sh", FW, "up", str(GID)], check=True, env=dict(os.environ, KS_DNS_DIRECT="1"))
    r = app(UDP_DNS); check("DNS langsung tidak dibelokkan", r.stdout.strip() == "deadbe", r.stdout + r.stderr)
    r = app(TCP); check("DNS langsung: TCP tetap tidak bocor", r.returncode != 0, r.stdout)
    subprocess.run(["sh", FW, "down"], check=True)
    left = subprocess.run("iptables-save; ip6tables-save", shell=True, capture_output=True, text=True).stdout
    check("aturan bersih", "KS_" not in left, left)
finally:
    daemon.kill()
sys.exit(1 if failed else 0)
