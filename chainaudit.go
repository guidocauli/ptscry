//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
// chainaudit.go: the monitor's audit log. One JSON object per line, each
// carrying a sequence number and the SHA-256 of the previous line, so that
// deleting, reordering or editing records is detectable (`ptscry audit-verify`).
// Records are also sent to syslog (authpriv) for off-host retention, which is
// what makes the log resistant against someone who later gains root here.

package main

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/syslog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const genesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

type chainAudit struct {
	mu         sync.Mutex
	path       string
	f          *os.File
	sl         *syslog.Writer
	seq        uint64
	prev       string
	hostname   string
	failed     atomic.Bool
	pending    []pendingRec // records not yet durably written (kept while the disk is failing)
	dropped    int          // records lost because the pending queue overflowed
	grouped    bool         // the group was applied (so that withdrawing it can be undone)
	group      string       // audit_group: may read the log (root:group 0640); "" = root only
	seal       *sealer      // forward-secure sealing (nil = off)
	delayed    int          // records queued while writing failed, written later
	delaySince string       // time of the first of them
	bk         *auditBackup // second copy (nil = off)
}

// pendingRec is a record waiting to be written. Its sequence number and chain
// hash are assigned only when it is actually written, so a failed write never
// leaves a gap in the chain.
type pendingRec struct {
	event string
	f     map[string]any
	ts    string
}

const (
	maxRecordBytes = 16 * 1024 // one audit line never exceeds this
	maxPending     = 10000     // records held in memory while the disk is failing
)

func openChainAudit(path string, useSyslog bool, group ...string) (*chainAudit, error) {
	a := &chainAudit{path: path, prev: genesisHash}
	if len(group) > 0 {
		a.group = group[0]
	}
	a.hostname, _ = os.Hostname()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := a.openFile(); err != nil {
		return nil, err
	}
	if useSyslog {
		sl, err := syslog.New(syslog.LOG_AUTHPRIV|syslog.LOG_INFO, progName)
		if err != nil {
			a.f.Close()
			return nil, fmt.Errorf("syslog: %w", err)
		}
		a.sl = sl
	}
	return a, nil
}

// openFile opens the log and, if it already has records, resumes the chain
// from the last one.
func (a *chainAudit) openFile() error {
	f, err := os.OpenFile(a.path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if line, err := lastLine(f); err == nil && len(line) > 0 {
		var r struct {
			Seq uint64 `json:"seq"`
		}
		if json.Unmarshal(line, &r) != nil || r.Seq == 0 {
			f.Close()
			return errors.New("existing audit log has an unreadable last record; refusing to append")
		}
		sum := sha256.Sum256(line)
		a.seq, a.prev = r.Seq, hex.EncodeToString(sum[:])
	}
	a.applyGroup(f)
	a.f = f
	return nil
}

// setGroup changes the reading group; it takes effect at the next (re)open.
func (a *chainAudit) setGroup(g string) {
	a.mu.Lock()
	a.group = g
	a.mu.Unlock()
}

// applyGroup gives the reading group access to the log file (and to the
// directory that holds it) through the open descriptor. Any failure leaves the
// log root-only, which is the safe side; it is reported on stderr (the audit
// lock is held, so no record can be written from here).
func (a *chainAudit) applyGroup(f *os.File) {
	if a.group == "" {
		if a.grouped { // the group was withdrawn by a reload: back to root only
			a.grouped = false
			_ = f.Chown(0, 0)
			_ = f.Chmod(0o600)
			if d := filepath.Dir(a.path); os.Chown(d, 0, 0) == nil {
				_ = os.Chmod(d, 0o750)
			}
		}
		return
	}
	fail := func(err error) {
		_ = f.Chown(0, 0)
		_ = f.Chmod(0o600)
		a.grouped = false
		fmt.Fprintf(os.Stderr, "ptscry: audit_group %q not applied, the log stays root-only: %v\n", a.group, err)
	}
	gid, err := lookupGID(a.group)
	if err != nil {
		fail(err)
		return
	}
	if err := f.Chown(0, gid); err != nil {
		fail(err)
		return
	}
	if err := f.Chmod(0o640); err != nil {
		fail(err)
		return
	}
	a.grouped = true
	dir := filepath.Dir(a.path)
	if err := os.Chown(dir, 0, gid); err == nil {
		_ = os.Chmod(dir, 0o750)
	}
}

// lastLine returns the last non-empty line of f (looking at its final 1 MiB; records are capped far below that).
func lastLine(f *os.File) ([]byte, error) {
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return nil, err
	}
	n := int64(1024 * 1024)
	if st.Size() < n {
		n = st.Size()
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, st.Size()-n); err != nil && err != io.EOF {
		return nil, err
	}
	buf = bytes.TrimRight(buf, "\n")
	if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
		buf = buf[i+1:]
	}
	return buf, nil
}

// log queues one record and writes everything pending. Core keys cannot be
// overridden by fields. If the disk is failing the record stays queued (bounded)
// and is written, in order, as soon as writing works again: nothing is lost
// silently and the chain never has a gap.
func (a *chainAudit) log(event string, f fields) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rec := make(map[string]any, len(f))
	for k, v := range f {
		rec[k] = v
	}
	a.pending = append(a.pending, pendingRec{event, rec, time.Now().UTC().Format(time.RFC3339Nano)})
	if a.failed.Load() {
		if a.delayed == 0 {
			a.delaySince = a.pending[len(a.pending)-1].ts
		}
		a.delayed++
	}
	if len(a.pending) > maxPending {
		over := len(a.pending) - maxPending
		a.pending = append([]pendingRec(nil), a.pending[over:]...)
		a.dropped += over
	}
	a.flushLocked()
}

// flushLocked writes the pending records. Caller holds a.mu.
func (a *chainAudit) flushLocked() {
	for len(a.pending) > 0 {
		if a.dropped > 0 {
			if !a.writeOne("audit_events_lost", map[string]any{"count": a.dropped},
				time.Now().UTC().Format(time.RFC3339Nano)) {
				return
			}
			a.dropped = 0
		}
		p := a.pending[0]
		if !a.writeOne(p.event, p.f, p.ts) {
			return
		}
		a.pending = a.pending[1:]
	}
	a.pending = nil
	a.failed.Store(false)
	if a.delayed > 0 {
		// said in the log itself: with sealing, a record written much later
		// than its time is reported by audit-verify -k as outside its epoch
		n, since := a.delayed, a.delaySince
		a.delayed = 0
		a.writeOne("audit_delayed_records", map[string]any{"count": n, "since": since},
			time.Now().UTC().Format(time.RFC3339Nano))
	}
}

// writeOne appends one record (sequence number, previous hash) and syncs it.
// On failure nothing changes: the file is cut back to its previous size.
func (a *chainAudit) writeOne(event string, f map[string]any, ts string) bool {
	fail := func(what string, err error) bool {
		a.failed.Store(true)
		fmt.Fprintf(os.Stderr, "ptscry: AUDIT %s FAILED: %v\n", what, err)
		return false
	}
	if a.f == nil {
		return fail("WRITE", errors.New("log file not open"))
	}
	rec := make(map[string]any, len(f)+5)
	for k, v := range f {
		rec[k] = v
	}
	rec["seq"], rec["prev"], rec["ts"], rec["event"], rec["host"] = a.seq+1, a.prev, ts, event, a.hostname
	var key [32]byte
	if a.seal != nil {
		t, _ := time.Parse(time.RFC3339Nano, ts)
		var e uint64
		e, key = a.seal.at(t)
		rec["si"] = e
	}
	b, err := json.Marshal(rec)
	if err == nil && len(b) > maxRecordBytes {
		b, err = json.Marshal(shrinkRecord(rec))
	}
	if err != nil {
		return fail("ENCODE", err)
	}
	if a.seal != nil {
		b = sealLine(b, key)
	}
	var size int64 = -1
	if st, err := a.f.Stat(); err == nil {
		size = st.Size()
	}
	if _, err := a.f.Write(append(b, '\n')); err != nil {
		if size >= 0 {
			_ = a.f.Truncate(size)
		}
		return fail("WRITE", err)
	}
	if err := a.f.Sync(); err != nil {
		if size >= 0 {
			_ = a.f.Truncate(size)
		}
		return fail("SYNC", err)
	}
	sum := sha256.Sum256(b)
	a.seq, a.prev = a.seq+1, hex.EncodeToString(sum[:])
	if a.bk != nil {
		a.bk.add(a.seq, b)
	}
	if a.sl != nil {
		_ = a.sl.Info(string(b))
	}
	return true
}

// shrinkRecord keeps a record under maxRecordBytes: long strings are cut, and
// if that is not enough the non-core fields are dropped.
func shrinkRecord(rec map[string]any) map[string]any {
	core := map[string]bool{"seq": true, "prev": true, "ts": true, "event": true, "host": true, "si": true}
	out := make(map[string]any, len(rec)+1)
	for k, v := range rec {
		if s, ok := v.(string); ok && len(s) > 256 && !core[k] {
			v = s[:256]
		}
		out[k] = v
	}
	out["truncated"] = true
	if b, err := json.Marshal(out); err == nil && len(b) <= maxRecordBytes {
		return out
	}
	for k := range out {
		if !core[k] && k != "truncated" && k != "uid" && k != "user" && k != "req" && k != "session" {
			delete(out, k)
		}
	}
	return out
}

// healthy reports whether the last write succeeded. The monitor refuses new
// activity while it is false (fail closed).
func (a *chainAudit) healthy() bool {
	return !a.failed.Load() && (a.bk == nil || !a.bk.required || a.bk.healthy())
}

// probe tries to leave the failed state (the disk may have been cleaned up)
// and reports whether auditing works now. Without it a transient write error
// would keep the monitor refusing requests forever, since nothing else
// writes while it refuses.
func (a *chainAudit) probe() bool {
	if a.healthy() {
		return true
	}
	a.log("audit_probe", nil)
	return a.healthy()
}

// reopen switches to a fresh file at the same path (after logrotate moved the
// old one), carrying the chain across so the files verify as one sequence.
func (a *chainAudit) reopen() error {
	a.log("audit_reopen", nil)
	a.mu.Lock()
	defer a.mu.Unlock()
	f, err := os.OpenFile(a.path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		a.failed.Store(true)
		return err
	}
	a.applyGroup(f)
	if a.f != nil {
		a.f.Close()
	}
	a.f = f
	a.flushLocked() // anything queued while the old file was failing
	if a.bk != nil {
		a.bk.start() // after a failed re-exec it was stopped
	}
	return nil
}

// enableSeal and enableBackup are called once, before the first record.
func (a *chainAudit) enableSeal(s *sealer) { a.seal = s }

func (a *chainAudit) enableBackup(b *auditBackup) {
	b.logf = a.log
	a.mu.Lock()
	seq := a.seq
	a.mu.Unlock()
	b.resume(a.path, seq)
	a.mu.Lock()
	a.bk = b
	a.mu.Unlock()
	b.start()
}

// suspend ends this process's use of the log without a closing record, for a
// monitor re-exec: the new image reopens the file and continues the chain.
// It refuses while records are waiting (the disk is failing).
func (a *chainAudit) suspend() error {
	if a.bk != nil {
		a.bk.close() // its last records go to the main log: before taking the lock
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.pending) > 0 || a.failed.Load() {
		return errors.New("the audit log is not healthy")
	}
	if a.f != nil {
		if err := a.f.Sync(); err != nil {
			return err
		}
		a.f.Close()
		a.f = nil
	}
	if a.sl != nil {
		a.sl.Close()
	}
	return nil
}

func (a *chainAudit) close() {
	if a.bk != nil {
		a.bk.close()
	}
	a.log("audit_close", nil)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.f != nil {
		a.f.Close()
	}
	if a.sl != nil {
		a.sl.Close()
	}
}

// verifyResult tells what a verification found besides the chain.
type verifyResult struct {
	records  int
	sealed   int // records carrying a seal
	verified int // of those, checked with the verification key
	before   int // records before the first sealed one (sealing started later)
	epochs   [2]uint64
	periods  int // changes of verification key (new sealing periods)
}

// verifyChain checks the given log files, in order, as one chain; with vk
// also the seals (MAC with the key of their epoch, epochs that never go
// back, times inside their epoch, no unsealed record once sealing began).
func verifyChain(paths []string, vks []*verifyKey) (res verifyResult, err error) {
	// several keys: one per sealing period (audit-seal-init -force), in order;
	// the next one takes over where the epochs start again
	ki := 0
	var vk *verifyKey
	if len(vks) > 0 {
		vk = vks[0]
	}
	var lastHash string
	var lastSeq, lastSI uint64
	first, sealing := true, false
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return res, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		ln := 0
		for sc.Scan() {
			ln++
			line := sc.Bytes()
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			var r struct {
				Seq  uint64  `json:"seq"`
				Prev string  `json:"prev"`
				TS   string  `json:"ts"`
				SI   *uint64 `json:"si"`
				MAC  string  `json:"mac"`
			}
			bad := func(format string, a ...any) error {
				f.Close()
				return fmt.Errorf("%s:%d: "+format, append([]any{p, ln}, a...)...)
			}
			if err := json.Unmarshal(line, &r); err != nil || r.Seq == 0 || len(r.Prev) != 64 {
				return res, bad("not a valid audit record")
			}
			if !first {
				if r.Seq != lastSeq+1 {
					return res, bad("sequence gap (expected %d, found %d): records missing", lastSeq+1, r.Seq)
				}
				if !strings.EqualFold(r.Prev, lastHash) {
					return res, bad("hash chain broken: a previous record was altered or removed")
				}
			}
			switch {
			case r.MAC != "" || r.SI != nil:
				if r.MAC == "" || r.SI == nil {
					return res, bad("incomplete seal")
				}
				if vk != nil && sealing && *r.SI < lastSI {
					if ki+1 >= len(vks) {
						return res, bad("seal epoch goes back (%d after %d): record inserted or reordered, or a new sealing period (give its key too: -k OLD -k NEW)", *r.SI, lastSI)
					}
					ki++
					vk = vks[ki]
					res.periods++
				}
				if !sealing {
					res.epochs[0] = *r.SI
				}
				sealing, lastSI = true, *r.SI
				res.epochs[1] = *r.SI
				res.sealed++
				if vk != nil {
					body, mac := unsealLine(line)
					if body == nil || mac != r.MAC {
						return res, bad("seal not in its place")
					}
					ok := hmac.Equal([]byte(sealMAC(vk.keyAt(*r.SI), body)), []byte(strings.ToLower(mac)))
					if !ok && ki+1 < len(vks) && hmac.Equal([]byte(sealMAC(vks[ki+1].keyAt(*r.SI), body)), []byte(strings.ToLower(mac))) {
						// a new sealing period that starts at an epoch not lower than the last one
						ki++
						vk = vks[ki]
						res.periods++
						ok = true
					}
					if !ok {
						return res, bad("seal does not match: the record was altered, or written with a later key (epoch %d)", *r.SI)
					}
					ts, terr := time.Parse(time.RFC3339Nano, r.TS)
					start, end := vk.window(*r.SI)
					slack := sealClockSlack
					if slack > vk.interval/2 {
						slack = vk.interval / 2
					}
					if terr != nil || ts.Before(start.Add(-slack)) || ts.After(end.Add(slack)) {
						return res, bad("time %s is outside its seal epoch %d (%s .. %s): backdated record, or a clock/disk problem when it was written",
							r.TS, *r.SI, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))
					}
					res.verified++
				}
			case sealing:
				return res, bad("record without seal after sealing began: inserted or altered")
			default:
				res.before++
			}
			first = false
			sum := sha256.Sum256(line)
			lastHash, lastSeq = hex.EncodeToString(sum[:]), r.Seq
			res.records++
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return res, err
		}
	}
	return res, nil
}
