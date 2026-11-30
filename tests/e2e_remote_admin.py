#!/usr/bin/env python3
# ptscry - Guido Cauli <guido.cauli@gmail.com> - end-to-end test of the remote
# administration (ptscry -H ... admin, the GUI's "Gestione ptscry" on a remote
# server): it works over a plain ssh login, where the remote monitor decides who
# administers it, and is refused by the restricted login ("ptscry login").
# Needs root and OpenSSH's sshd; creates test users and removes them at the end.
import os, shutil, subprocess, sys, tempfile, time

SRC = os.path.abspath(os.environ.get("PTSCRY_BIN", "./ptscry"))
SSHD = shutil.which("sshd") or "/usr/sbin/sshd"
if os.geteuid() != 0 or not os.path.exists(SSHD):
    print("SKIP: needs root and sshd")
    sys.exit(0)
ROOT = tempfile.mkdtemp(prefix="ptscry-ra-")
os.chmod(ROOT, 0o755)
BINDIR = os.path.join(ROOT, "bin"); os.mkdir(BINDIR, 0o755)
BIN = os.path.join(BINDIR, "ptscry")
shutil.copy(SRC, BIN); os.chmod(BIN, 0o755)
SOCK = os.path.join(ROOT, "run", "monitor.sock")
CONF = os.path.join(ROOT, "ptscry.conf")
KEYDIR = os.path.join(ROOT, "fekeys")
def free_port():
    import socket
    with socket.socket() as so:
        so.bind(("127.0.0.1", 0))
        return str(so.getsockname()[1])
PORT = free_port()                             # never a leftover sshd of another run
USERS = ["pt_ra_adm", "pt_ra_usr", "pt_ra_bast"]
GROUPS = ["ptscry_ra", "ptadm_ra"]
fails = []

def sh(*a, **k):
    return subprocess.run(a, capture_output=True, text=True, **k)

def check(cond, msg):
    print(("PASS " if cond else "FAIL ") + msg)
    if not cond:
        fails.append(msg)

with open(CONF, "w") as f:
    f.write(f"""[global]
monitor_socket = {SOCK}
audit_log = {ROOT}/log/audit.log
record_dir = {ROOT}/log/rec
access_group = ptscry_ra
admin_group = ptadm_ra
admin_setup = users keys
pam_service = off
audit_syslog = no
frontend_authorized_keys_dir = {KEYDIR}
""")
os.chmod(CONF, 0o644)
os.makedirs(KEYDIR, 0o755, exist_ok=True)

KEY = os.path.join(ROOT, "id")
sh("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", KEY)
HOSTKEY = os.path.join(ROOT, "hostkey")
sh("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", HOSTKEY)
FP = sh("ssh-keygen", "-lf", HOSTKEY + ".pub").stdout.split()[1]
SSHD_CONF = os.path.join(ROOT, "sshd_config")
with open(SSHD_CONF, "w") as f:
    f.write(f"""Port {PORT}
ListenAddress 127.0.0.1
HostKey {HOSTKEY}
PidFile none
UsePAM no
StrictModes no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
SetEnv PTSCRY_CONFIG={CONF} PATH={BINDIR}:/usr/bin:/bin
Match User pt_ra_bast
    ForceCommand {BIN} login
""")

def remote(user, args, stdin=None):
    return subprocess.run([BIN, "-H", f"{user}@127.0.0.1:{PORT}", "-i", KEY, "-F", FP] + args,
                          input=stdin, capture_output=True, text=True, timeout=60,
                          env=dict(os.environ, PTSCRY_CONFIG=CONF, HOME=ROOT))

mon = sshd = None
try:
    for g in GROUPS: sh("groupadd", "-f", g)
    for u in USERS:
        sh("useradd", "-m", "-s", "/bin/bash", u)
        sh("usermod", "-p", "*", u)             # not locked: sshd without PAM refuses locked accounts
        sh("usermod", "-aG", "ptscry_ra", u)
        home = os.path.expanduser("~" + u)
        os.makedirs(home + "/.ssh", exist_ok=True)
        shutil.copy(KEY + ".pub", home + "/.ssh/authorized_keys")
        sh("chown", "-R", f"{u}:{u}", home + "/.ssh")
    sh("usermod", "-aG", "ptadm_ra", "pt_ra_adm")
    sh("usermod", "-aG", "ptadm_ra", "pt_ra_bast")
    os.makedirs("/run/sshd", exist_ok=True)
    mon = subprocess.Popen([BIN, "monitor", "-c", CONF], stdout=open(ROOT + "/monitor.out", "a"), stderr=subprocess.STDOUT)
    sshd = subprocess.Popen([SSHD, "-D", "-e", "-f", SSHD_CONF], stdout=open(ROOT + "/sshd.out", "a"), stderr=subprocess.STDOUT)
    for _ in range(50):
        if os.path.exists(SOCK) and sh("sh", "-c", f"ss -ltn | grep -q :{PORT}").returncode == 0: break
        time.sleep(0.1)

    r = remote("pt_ra_usr", ["new", "-d", "-n", "work"])
    check(r.returncode == 0, "a user creates a session over ssh (%s)" % r.stderr.strip())
    r = remote("pt_ra_adm", ["admin", "list"])
    check(r.returncode == 0 and "pt_ra_usr" in r.stdout and "work" in r.stdout, "an administrator lists everyone's sessions remotely")
    r = remote("pt_ra_usr", ["admin", "list"])
    check(r.returncode != 0 and "pt_ra_usr" not in r.stdout, "a non-administrator is refused by the remote monitor")
    r = remote("pt_ra_adm", ["admin", "setup", "users", "list"])
    check(r.returncode == 0 and "pt_ra_usr" in r.stdout, "users list remotely (%s)" % (r.stdout + r.stderr).strip()[:300])
    pub = open(KEY + ".pub").read()
    r = remote("pt_ra_adm", ["admin", "setup", "keys", "add", "pt_ra_usr", "-"], stdin=pub)
    check(r.returncode == 0, "a key added remotely from the standard input (%s)" % (r.stdout + r.stderr).strip())
    r = remote("pt_ra_adm", ["admin", "setup", "keys", "list", "pt_ra_usr"])
    check(r.returncode == 0 and "SHA256:" in r.stdout, "the key is there")
    r = remote("pt_ra_adm", ["admin", "kill", "pt_ra_usr", "work"])
    check(r.returncode == 0, "an administrator ends another user's session remotely")
    time.sleep(1)
    r = remote("pt_ra_usr", ["list"])
    check("work" not in r.stdout, "the session is gone")
    r = remote("pt_ra_adm", ["check"])
    check("monitor" in r.stdout.lower(), "ptscry check runs remotely")
    r = remote("pt_ra_bast", ["admin", "list"])
    check(r.returncode != 0 and "not permitted over login" in r.stderr, "the restricted login refuses administration")
    r = remote("pt_ra_bast", ["list"])
    check(r.returncode == 0, "the restricted login still allows the session commands")
    r = remote("pt_ra_adm", ["totp-init"])
    check(r.returncode == 2 and "not available remotely" in r.stderr, "local-only commands stay local")
finally:
    for p in (sshd, mon):
        try:
            if p and p.poll() is None:
                p.terminate(); p.wait(timeout=20)
        except Exception:
            pass
    for u in USERS:
        sh("pkill", "-KILL", "-u", u)
    time.sleep(0.5)
    for u in USERS: sh("userdel", "-r", u)
    for g in GROUPS: sh("groupdel", g)
    print("\nfiles:", ROOT)
    print("RESULT:", "ALL PASSED" if not fails else f"{len(fails)} FAILED: {fails}")
    sys.exit(1 if fails else 0)
