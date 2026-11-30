//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// auditseal.go: forward-secure sealing of the monitor's audit log.
//
// The hash chain alone has no secret: whoever becomes root can rewrite the
// file and recompute the whole chain. Sealing adds a MAC to every record with
// a key that changes at every epoch (audit_seal_interval of the state, 15
// minutes by default) through a one-way function:
//
//	K(e+1) = SHA-256("ptscry-seal-evolve" || K(e))
//
// The monitor keeps only the key of the current epoch (in memory and in the
// state file, root 0600); the previous ones are overwritten. The first key
// K(0) is the verification key: "ptscry audit-seal-init" prints it once and
// it must be kept OFF this computer. Someone who becomes root at epoch e
// finds K(e): records of earlier epochs can no longer be altered, removed
// from the middle or backdated without "ptscry audit-verify -k" noticing.
// What sealing cannot do: stop root from deleting the log or the tail of it,
// or from writing false records from now on (an off-host copy covers that).
//
// Record format: the record is encoded with "si" (its epoch) and then the MAC
// of exactly those bytes is appended as the last field:
//
//	{...,"si":42,...,"mac":"<hex HMAC-SHA256(K(si), body)>"}
//
// so the verifier rebuilds the body by cutting the suffix, byte for byte.

package main

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func ownedByRoot(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}

const (
	defaultSealState    = "/var/lib/ptscry/audit-seal.state"
	defaultSealInterval = 15 * time.Minute
	sealClockSlack      = 5 * time.Minute // tolerated distance of a record's time from its epoch
	sealStateMagic      = "ptscry-seal-state v1"
	sealVerifyMagic     = "ptscry-seal-verify v1"
)

func sealEvolve(k [32]byte) [32]byte {
	return sha256.Sum256(append([]byte("ptscry-seal-evolve\x00"), k[:]...))
}

func sealMAC(k [32]byte, body []byte) string {
	m := hmac.New(sha256.New, k[:])
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// sealer is the monitor's side: the key of the current epoch.
type sealer struct {
	mu       sync.Mutex
	path     string
	t0       int64 // unix seconds: start of epoch 0
	interval time.Duration
	epoch    uint64
	key      [32]byte
	saveErr  string // last failure to persist the state ("" = saved)
}

// epochAt is the epoch a time falls in (never before the current one: a clock
// that goes back does not bring old keys back, they are gone).
func (s *sealer) epochAt(t time.Time) uint64 {
	d := t.Unix() - s.t0
	if d < 0 {
		return 0
	}
	return uint64(d / int64(s.interval/time.Second))
}

// loadSealer reads the state; os.ErrNotExist when there is none.
func loadSealer(path string) (*sealer, error) {
	if err := checkSealFile(path); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	kv, err := parseSealFile(b, sealStateMagic)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s := &sealer{path: path}
	if s.t0, s.interval, err = sealTiming(kv); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.epoch, err = strconv.ParseUint(kv["epoch"], 10, 64); err != nil {
		return nil, fmt.Errorf("%s: bad epoch", path)
	}
	if s.key, err = sealKey(kv["key"]); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// checkSealFile: the state must belong to root and be readable only by it,
// in a directory nobody else can enter or write.
func checkSealFile(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 || !ownedByRoot(st) {
		return fmt.Errorf("%s must be a regular file of root with mode 0600", path)
	}
	dst, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if dst.Mode().Perm()&0o077 != 0 || !ownedByRoot(dst) {
		return fmt.Errorf("%s must be a directory of root with mode 0700", filepath.Dir(path))
	}
	return nil
}

func parseSealFile(b []byte, magic string) (map[string]string, error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	kv := map[string]string{}
	first := true
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if first {
			if l != magic {
				return nil, fmt.Errorf("not a %q file", magic)
			}
			first = false
			continue
		}
		k, v, ok := strings.Cut(l, " ")
		if !ok {
			return nil, fmt.Errorf("bad line %q", l)
		}
		kv[k] = strings.TrimSpace(v)
	}
	if first {
		return nil, fmt.Errorf("not a %q file", magic)
	}
	return kv, nil
}

func sealTiming(kv map[string]string) (int64, time.Duration, error) {
	t0, err := strconv.ParseInt(kv["t0"], 10, 64)
	if err != nil || t0 <= 0 {
		return 0, 0, errors.New("bad t0")
	}
	iv, err := strconv.ParseInt(kv["interval"], 10, 64)
	if err != nil || iv < 1 || iv > 86400*31 {
		return 0, 0, errors.New("bad interval")
	}
	return t0, time.Duration(iv) * time.Second, nil
}

func sealKey(h string) ([32]byte, error) {
	var k [32]byte
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 32 {
		return k, errors.New("bad key")
	}
	copy(k[:], b)
	return k, nil
}

// at returns the epoch and key for a record written at t, evolving the key
// (and overwriting the saved one) when an epoch has ended.
func (s *sealer) at(t time.Time) (uint64, [32]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.epochAt(t); e > s.epoch {
		for s.epoch < e {
			s.key = sealEvolve(s.key)
			s.epoch++
		}
		s.save()
	}
	return s.epoch, s.key
}

// save writes the state atomically. A failure is not fatal for the records
// (they are sealed with the right key all the same, and the older key left
// on disk still evolves to it) but leaves an older key on the disk: it is
// reported (saveErr, ptscry check).
func (s *sealer) save() {
	if b, err := os.ReadFile(s.path); err == nil {
		if kv, err := parseSealFile(b, sealStateMagic); err == nil && kv["t0"] != strconv.FormatInt(s.t0, 10) {
			// audit-seal-init -force made a new state while this monitor runs:
			// keep it (its verification key was handed out); the monitor goes
			// on with its own key until the re-exec that loads the new one
			s.saveErr = "the state on disk was re-initialized: re-exec the monitor (ptscry admin reexec) to use it"
			fmt.Fprintf(os.Stderr, "ptscry: audit seal: %s\n", s.saveErr)
			return
		}
	}
	if err := writeSealFile(s.path, sealStateMagic, map[string]string{
		"t0": strconv.FormatInt(s.t0, 10), "interval": strconv.FormatInt(int64(s.interval/time.Second), 10),
		"epoch": strconv.FormatUint(s.epoch, 10), "key": hex.EncodeToString(s.key[:]),
	}); err != nil {
		s.saveErr = err.Error()
		fmt.Fprintf(os.Stderr, "ptscry: audit seal: saving the new key failed: %v\n", err)
		return
	}
	s.saveErr = ""
}

func writeSealFile(path, magic string, kv map[string]string) error {
	var b strings.Builder
	b.WriteString(magic + "\n# ptscry - Guido Cauli <guido.cauli@gmail.com>\n")
	for _, k := range []string{"t0", "interval", "epoch", "key", "key0"} {
		if v, ok := kv[k]; ok {
			b.WriteString(k + " " + v + "\n")
		}
	}
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// sealLine encodes a record with its epoch and appends the MAC.
func sealLine(body []byte, key [32]byte) []byte {
	mac := sealMAC(key, body)
	out := make([]byte, 0, len(body)+80)
	out = append(out, body[:len(body)-1]...)
	out = append(out, `,"mac":"`...)
	out = append(out, mac...)
	return append(out, `"}`...)
}

// unsealLine splits a sealed line into the body that was MACed and the MAC
// ("" when the line carries no MAC in the expected place).
func unsealLine(line []byte) (body []byte, mac string) {
	const tail = 2 + 64 // the hex MAC and `"}`
	suffix := `,"mac":"`
	if len(line) < len(suffix)+tail+2 || !bytes.HasSuffix(line, []byte(`"}`)) {
		return nil, ""
	}
	i := len(line) - tail - len(suffix)
	if string(line[i:i+len(suffix)]) != suffix {
		return nil, ""
	}
	mac = string(line[i+len(suffix) : len(line)-2])
	body = append(append([]byte{}, line[:i]...), '}')
	return body, mac
}

// verifyKey is the auditor's side: K(0) and the timing of the epochs.
type verifyKey struct {
	t0       int64
	interval time.Duration
	key0     [32]byte
	// cache: the last derived key
	ce uint64
	ck [32]byte
}

func loadVerifyKey(path string) (*verifyKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	kv, err := parseSealFile(b, sealVerifyMagic)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	v := &verifyKey{}
	if v.t0, v.interval, err = sealTiming(kv); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if v.key0, err = sealKey(kv["key0"]); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	v.ck = v.key0
	return v, nil
}

// keyAt derives K(e) from K(0) (epochs only grow along a log, so the cache
// makes a whole verification linear).
func (v *verifyKey) keyAt(e uint64) [32]byte {
	if e < v.ce {
		v.ce, v.ck = 0, v.key0
	}
	for v.ce < e {
		v.ck = sealEvolve(v.ck)
		v.ce++
	}
	return v.ck
}

// window is the time span of an epoch.
func (v *verifyKey) window(e uint64) (time.Time, time.Time) {
	start := time.Unix(v.t0, 0).Add(time.Duration(e) * v.interval)
	return start, start.Add(v.interval)
}

// cmdAuditSealInit creates the sealing state and prints the verification key.
func cmdAuditSealInit(args []string) error {
	fs := flag.NewFlagSet("audit-seal-init", flag.ContinueOnError)
	interval := fs.Duration("interval", defaultSealInterval, "length of an epoch (the key changes at every epoch)")
	out := fs.String("o", "", "also write the verification key to this file (then move it OFF this computer)")
	force := fs.Bool("force", false, "replace an existing state (records sealed with it stay verifiable only with its old key)")
	state := fs.String("state", "", "state file (default: audit_seal_state of the configuration)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("audit-seal-init needs root")
	}
	if *interval < time.Second || *interval%time.Second != 0 || *interval > 31*24*time.Hour {
		return errors.New("-interval: whole seconds, from 1s to 31d")
	}
	path := *state
	if path == "" {
		cfg, err := loadConfig(configPath(), "root", nil)
		if err != nil {
			return err
		}
		path = cfg.AuditSealState
	}
	if _, err := os.Lstat(path); err == nil && !*force {
		return fmt.Errorf("%s exists: the audit is already sealed (-force starts a new key; keep the old verification key for the old records)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var k0 [32]byte
	if _, err := rand.Read(k0[:]); err != nil {
		return err
	}
	// t0 one epoch back: now is epoch 1, the first one the monitor holds a key for
	t0 := time.Now().Unix() - int64(*interval/time.Second)
	ivs := strconv.FormatInt(int64(*interval/time.Second), 10)
	verify := map[string]string{"t0": strconv.FormatInt(t0, 10), "interval": ivs, "key0": hex.EncodeToString(k0[:])}
	if *out != "" {
		if err := writeSealFile(*out, sealVerifyMagic, verify); err != nil {
			return fmt.Errorf("-o: %w", err)
		}
	}
	// the monitor starts from K(1): K(0) itself is never stored here
	k1 := sealEvolve(k0)
	if err := writeSealFile(path, sealStateMagic, map[string]string{"t0": verify["t0"], "interval": ivs, "epoch": "1", "key": hex.EncodeToString(k1[:])}); err != nil {
		return err
	}
	for i := range k0 {
		k0[i] = 0
	}
	fmt.Printf("%s\n# ptscry - Guido Cauli <guido.cauli@gmail.com>\nt0 %s\ninterval %s\nkey0 %s\n", sealVerifyMagic, verify["t0"], ivs, verify["key0"])
	if *force {
		fmt.Fprintln(os.Stderr, "ptscry: new state: re-exec the monitor NOW (sudo ptscry admin reexec); records sealed before stay verifiable only with the OLD verification key")
	}
	fmt.Fprintf(os.Stderr, `
ptscry: audit sealing ready (%s, epochs of %s).
The lines above are the VERIFICATION KEY: save them in a file OFF this computer
(password safe, auditor's machine) and do not leave a copy here%s.
Whoever holds it can verify the log and could also forge it: guard it like a password.
Verify with: ptscry audit-verify -k FILE /var/log/ptscry/audit.log...
The monitor starts sealing at its next start or re-exec: sudo ptscry admin reexec
`, path, interval.String(), map[bool]string{true: " (delete " + *out + " after moving it)", false: ""}[*out != ""])
	return nil
}
