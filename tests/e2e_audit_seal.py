#!/usr/bin/env python3
# ptscry - Guido Cauli <guido.cauli@gmail.com> - end-to-end test of the sealed
# audit log (audit-seal-init, audit-verify -k) and of its second copy in
# segments (audit_backup_dir), through a real monitor, a re-exec and a stop.
# Must run as root.
import json, os, shutil, subprocess, sys, tempfile, time

SRC = os.path.abspath(os.environ.get("PTSCRY_BIN", "./ptscry"))
if os.geteuid() != 0:
    print("SKIP: needs root")
    sys.exit(0)
ROOT = tempfile.mkdtemp(prefix="ptscry-seal-")
os.chmod(ROOT, 0o755)
BINDIR = os.path.join(ROOT, "bin"); os.mkdir(BINDIR, 0o755)
BIN = os.path.join(BINDIR, "ptscry")
shutil.copy(SRC, BIN); os.chmod(BIN, 0o755)
SOCK = os.path.join(ROOT, "run", "monitor.sock")
AUDIT = os.path.join(ROOT, "log", "audit.log")
STATE = os.path.join(ROOT, "lib", "audit-seal.state")
COPY = os.path.join(ROOT, "copy", "%h")
VKEY = os.path.join(ROOT, "verify.key")
CONF = os.path.join(ROOT, "ptscry.conf")
ENV = dict(os.environ, PTSCRY_CONFIG=CONF, TERM="xterm")
ENV.pop("PTSCRY_STANDALONE", None)
fails = []

def sh(*a, **k):
    return subprocess.run(a, capture_output=True, text=True, env=ENV, **k)

def check(cond, msg):
    print(("PASS " if cond else "FAIL ") + msg)
    if not cond:
        fails.append(msg)

with open(CONF, "w") as f:
    f.write(f"""[global]
monitor_socket = {SOCK}
audit_log = {AUDIT}
record_dir = {ROOT}/log/rec
pam_service = off
audit_syslog = no
audit_seal = yes
audit_seal_state = {STATE}
audit_backup_dir = {COPY}
audit_backup_segment = 2s
""")
os.chmod(CONF, 0o644)

mon = None
def start():
    global mon
    mon = subprocess.Popen([BIN, "monitor", "-c", CONF], stdout=open(ROOT + "/monitor.out", "a"), stderr=subprocess.STDOUT, env=ENV)
    for _ in range(50):
        if os.path.exists(SOCK): break
        time.sleep(0.1)
    time.sleep(0.3)

def events():
    return [json.loads(l) for l in open(AUDIT) if l.strip()]

try:
    # audit_seal = yes without a state: the monitor refuses to start
    r = sh(BIN, "monitor", "-c", CONF, timeout=10)
    check(r.returncode != 0 and "audit-seal-init" in r.stderr, "audit_seal = yes without a state: refused")

    r = sh(BIN, "audit-seal-init", "-state", STATE, "-interval", "2s", "-o", VKEY)
    check(r.returncode == 0 and "key0" in r.stdout and "VERIFICATION KEY" in r.stderr, "audit-seal-init prints the verification key")
    st = os.stat(STATE)
    check(oct(st.st_mode & 0o777) == "0o600" and oct(os.stat(os.path.dirname(STATE)).st_mode & 0o777) == "0o700", "state root-only (0600 in 0700)")
    k0 = [l.split()[1] for l in r.stdout.splitlines() if l.startswith("key0 ")][0]
    check(k0 not in open(STATE).read(), "K(0) is not kept on the server")
    r = sh(BIN, "audit-seal-init", "-state", STATE)
    check(r.returncode != 0 and "exists" in r.stderr, "audit-seal-init does not overwrite a state")

    start()
    check(mon.poll() is None, "monitor starts with sealing and copy")
    for i in range(3):
        sh(BIN, "new", "-d", "-n", f"s{i}", "sleep", "300")
        time.sleep(1.2)
    sh(BIN, "list")
    r = sh(BIN, "admin", "reexec", timeout=90)
    check(r.returncode == 0, "re-exec with sealing and copy (%s)" % (r.stdout + r.stderr).strip()[-200:])
    time.sleep(2.5)
    sh(BIN, "kill", "s0")
    sh(BIN, "check")
    time.sleep(5.5)  # segments of 2 s, checked every 5 s
    mon.terminate(); mon.wait(timeout=30)

    ev = events()
    starts = [e for e in ev if e["event"] == "monitor_start"]
    check(starts and all(str(e.get("audit_seal", "")).startswith("on") for e in starts), "monitor_start says the log is sealed")
    check(all("mac" in e and "si" in e for e in ev), "every record is sealed")
    check(len({e["si"] for e in ev}) > 2, "the key changed several times (epochs %s)" % sorted({e["si"] for e in ev}))
    r = sh(BIN, "audit-verify", "-k", VKEY, AUDIT)
    check(r.returncode == 0 and "seals verified" in r.stdout, "audit-verify -k: log and seals OK (%s)" % r.stdout.strip().replace("\n", " | "))
    r = sh(BIN, "audit-verify", AUDIT)
    check(r.returncode == 0 and "NOT checked" in r.stdout, "audit-verify without -k says the seals were not checked")

    copy = COPY.replace("%h", os.uname().nodename)
    segs = sorted(p for p in os.listdir(copy) if p.endswith(".log"))
    check(len(segs) >= 2 and all(os.path.exists(os.path.join(copy, s + ".sha256")) for s in segs), "copy in segments, each with its .sha256 (%d)" % len(segs))
    check(all(oct(os.stat(os.path.join(copy, s)).st_mode & 0o777) == "0o440" for s in segs), "completed segments are read-only")
    r = sh(BIN, "audit-verify", "-k", VKEY, copy)
    check(r.returncode == 0 and "backup segments match" in r.stdout and "seals verified" in r.stdout, "audit-verify -k DIR: copy, hashes and seals OK (%s)" % r.stdout.strip().replace("\n", " | "))
    names = {e.get("file") for e in ev if e["event"] == "audit_backup_segment"}
    check(set(segs) - names <= {segs[-1]}, "each completed segment is recorded, with its hash, in the main log")
    sha = {e["file"]: e["sha256"] for e in ev if e["event"] == "audit_backup_segment"}
    ok = all(open(os.path.join(copy, s + ".sha256")).read().split()[0] == sha[s] for s in sha if os.path.exists(os.path.join(copy, s + ".sha256")))
    check(ok, "the hash in the main log matches the .sha256 of the copy")

    # root rewrites the log with the key he finds on the server: detected
    lines = open(AUDIT).read().splitlines()
    import hashlib, hmac
    state = dict(l.split(" ", 1) for l in open(STATE).read().splitlines()[1:] if l and not l.startswith("#"))
    cur = bytes.fromhex(state["key"]); cur_e = int(state["epoch"])
    r0 = json.loads(lines[2]); r0["event"] = "forged"
    out, prev = [], None
    for i, l in enumerate(lines):
        if i >= 2:
            r = r0 if i == 2 else json.loads(l)
            if prev: r["prev"] = prev
            r.pop("mac", None); r["si"] = max(r["si"], cur_e) if i == 2 else r["si"]
            body = json.dumps(r, separators=(",", ":"), sort_keys=True).encode()
            mac = hmac.new(cur, body, hashlib.sha256).hexdigest()
            l = (body[:-1] + b',"mac":"' + mac.encode() + b'"}').decode()
        out.append(l)
        prev = hashlib.sha256(l.encode()).hexdigest()
    forged = os.path.join(ROOT, "forged.log")
    open(forged, "w").write("\n".join(out) + "\n")
    r = sh(BIN, "audit-verify", "-k", VKEY, forged)
    check(r.returncode != 0, "rewrite with the server's current key detected (%s)" % r.stdout.strip()[:160])

    # a segment altered on the copy
    p = os.path.join(copy, segs[0]); os.chmod(p, 0o600)
    open(p, "a").write("\n")
    r = sh(BIN, "audit-verify", copy)
    check(r.returncode != 0 and "SHA-256 differs" in r.stdout, "an altered segment is detected")
finally:
    try:
        if mon and mon.poll() is None: mon.kill()
    except Exception:
        pass
    subprocess.run(["pkill", "-f", "sleep 300"])
    print("\nfiles:", ROOT)
    print("RESULT:", "ALL PASSED" if not fails else f"{len(fails)} FAILED: {fails}")
    sys.exit(1 if fails else 0)
