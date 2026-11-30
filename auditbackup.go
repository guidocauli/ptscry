//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// auditbackup.go: a second copy of the audit log in another place
// (audit_backup_dir: another disk, an NFS export, a WORM share such as
// PowerScale SmartLock or S3 with object lock through a mount).
//
// The copy has the same records, byte for byte (so the same hash chain and
// seals: "ptscry audit-verify DIR" checks it), written in SEGMENTS: one file
// per audit_backup_segment (1 hour by default), never reopened for writing.
// When a segment is complete it is read back from the storage, its SHA-256
// is written beside it (NAME.sha256, sha256sum format) and both are made
// read-only (0440: on WORM storage this commits them). The hash is also
// written in the main log (audit_backup_segment), so each copy vouches for
// the other.
//
// The copy runs beside the log, not in its path: a slow or unreachable
// storage does not stop the monitor, unless audit_backup_required = yes
// (then new requests are refused while the copy is failing, as for the log).
// Records wait in memory (bounded); after a restart the copy resumes from the
// last record it holds, reading the main log.

package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	backupMaxQueue = 200000   // records waiting for the copy
	backupMaxBytes = 64 << 20 // and their size
	backupRetry    = 5 * time.Second
)

type backupRec struct {
	seq  uint64
	line []byte
}

type auditBackup struct {
	dir      string
	segDur   time.Duration
	required bool
	logf     func(event string, f fields) // writes to the main log (never called with mu held)

	mu    sync.Mutex
	q     []backupRec
	qb    int
	lost  int // records dropped from a full queue
	wake  chan struct{}
	stop  chan struct{}
	done  chan struct{}
	alive bool

	// the open segment (only the copy goroutine touches these)
	cur      *os.File
	curName  string
	curStart time.Time
	curFirst uint64
	curLast  uint64
	curRecs  int
	curHash  hash.Hash
	curDirty bool // a write failed in it: its running hash is not trusted

	failing atomic.Bool
	lastErr atomic.Value // string
	lastSeg atomic.Value // string: name of the last completed segment
}

// expandBackupDir replaces %h with the host name.
func expandBackupDir(d string) string {
	if strings.Contains(d, "%h") {
		h, _ := os.Hostname()
		d = strings.ReplaceAll(d, "%h", h)
	}
	return d
}

func newAuditBackup(dir string, seg time.Duration, required bool) (*auditBackup, error) {
	dir = expandBackupDir(dir)
	// only the last component is created, and only under an existing parent:
	// with the storage not mounted, the copy must not land on the local disk
	if _, err := os.Stat(filepath.Dir(dir)); err != nil {
		return nil, fmt.Errorf("audit_backup_dir: %s is missing (storage not mounted?): %w", filepath.Dir(dir), err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return nil, fmt.Errorf("audit_backup_dir: %w", err)
	}
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("audit_backup_dir: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("audit_backup_dir %s is not a directory", dir)
	}
	b := &auditBackup{dir: dir, segDur: seg, required: required, wake: make(chan struct{}, 1)}
	b.lastErr.Store("")
	b.lastSeg.Store("")
	return b, nil
}

// healthy is false while the copy is failing.
func (b *auditBackup) healthy() bool { return !b.failing.Load() }

// add queues a written record (called with the log's lock held: never blocks).
func (b *auditBackup) add(seq uint64, line []byte) {
	b.mu.Lock()
	b.q = append(b.q, backupRec{seq, append([]byte(nil), line...)})
	b.qb += len(line) + 1
	for len(b.q) > backupMaxQueue || b.qb > backupMaxBytes {
		b.qb -= len(b.q[0].line) + 1
		b.q = b.q[1:]
		b.lost++
	}
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

func (b *auditBackup) start() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.alive {
		return
	}
	b.alive = true
	b.stop, b.done = make(chan struct{}), make(chan struct{})
	go b.run(b.stop, b.done)
}

// close copies what is queued (for at most 10 s), completes the open segment
// and stops the copy. A later start continues in a new segment.
func (b *auditBackup) close() {
	b.mu.Lock()
	if !b.alive {
		b.mu.Unlock()
		return
	}
	b.alive = false
	stop, done := b.stop, b.done
	b.mu.Unlock()
	close(stop)
	<-done
}

func (b *auditBackup) run(stop, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(backupRetry)
	defer t.Stop()
	for {
		select {
		case <-stop:
			deadline := time.Now().Add(10 * time.Second)
			for b.pending() > 0 && time.Now().Before(deadline) {
				if !b.copyQueued() {
					time.Sleep(200 * time.Millisecond)
				}
			}
			b.finish()
			return
		case <-b.wake:
		case <-t.C:
		}
		b.copyQueued()
		if b.cur != nil && time.Since(b.curStart) >= b.segDur {
			b.finish()
		}
	}
}

func (b *auditBackup) pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.q)
}

func (b *auditBackup) setErr(what string, err error) {
	msg := what + ": " + err.Error()
	first := !b.failing.Swap(true)
	b.lastErr.Store(msg)
	if first {
		fmt.Fprintf(os.Stderr, "ptscry: audit backup: %s\n", msg)
		b.logf("audit_backup_error", fields{"dir": b.dir, "error": clip(msg, 300)})
	}
}

func (b *auditBackup) setOK() {
	if b.failing.Swap(false) {
		b.lastErr.Store("")
		b.logf("audit_backup_resumed", fields{"dir": b.dir})
	}
}

// copyQueued writes the queued records to the segment; false on failure.
func (b *auditBackup) copyQueued() bool {
	b.mu.Lock()
	batch := append([]backupRec(nil), b.q...)
	lost := b.lost
	b.lost = 0
	b.mu.Unlock()
	if lost > 0 {
		b.logf("audit_backup_lost", fields{"dir": b.dir, "count": lost})
		b.finish() // the gap falls between two segments, each one stays whole
	}
	if len(batch) == 0 {
		return true
	}
	if b.cur == nil {
		if err := b.openSegment(batch[0].seq); err != nil {
			b.setErr("open segment", err)
			return false
		}
	}
	var buf bytes.Buffer
	for _, r := range batch {
		buf.Write(r.line)
		buf.WriteByte('\n')
	}
	size, _ := b.cur.Seek(0, io.SeekEnd)
	if _, err := b.cur.Write(buf.Bytes()); err != nil {
		b.writeFailed(size, err)
		return false
	}
	if err := b.cur.Sync(); err != nil {
		b.writeFailed(size, err)
		return false
	}
	b.curHash.Write(buf.Bytes())
	b.curLast = batch[len(batch)-1].seq
	b.curRecs += len(batch)
	b.mu.Lock()
	// the queue may have grown (or lost its head to an overflow) meanwhile:
	// drop what is now copied, by sequence number
	for len(b.q) > 0 && b.q[0].seq <= b.curLast {
		b.qb -= len(b.q[0].line) + 1
		b.q = b.q[1:]
	}
	b.mu.Unlock()
	b.setOK()
	return true
}

// writeFailed cuts the segment back to its last good size; if even that
// fails, the segment is abandoned (completed as it is) and the next write
// starts a new one.
func (b *auditBackup) writeFailed(size int64, err error) {
	b.setErr("write", err)
	if size >= 0 && b.cur.Truncate(size) == nil {
		return
	}
	b.curDirty = true
	b.finish()
}

func (b *auditBackup) openSegment(first uint64) error {
	now := time.Now().UTC()
	name := fmt.Sprintf("audit-%s-%012d.log", now.Format("20060102T150405Z"), first)
	f, err := os.OpenFile(filepath.Join(b.dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	b.cur, b.curName, b.curStart, b.curFirst, b.curLast, b.curRecs = f, name, now, first, 0, 0
	b.curHash, b.curDirty = sha256.New(), false
	return nil
}

// finish completes the open segment: read back from the storage, hashed,
// .sha256 beside it, both read-only, the hash in the main log.
func (b *auditBackup) finish() {
	if b.cur == nil {
		return
	}
	f, name := b.cur, b.curName
	b.cur = nil
	_ = f.Sync()
	f.Close()
	path := filepath.Join(b.dir, name)
	if b.curDirty {
		cutPartialLine(path) // a write that failed half way
	}
	if b.curRecs == 0 {
		os.Remove(path)
		return
	}
	sum, err := fileSHA256(path)
	if err != nil {
		b.setErr("read back "+name, err)
		return
	}
	if !b.curDirty && sum != hex.EncodeToString(b.curHash.Sum(nil)) {
		// what the storage gives back is not what was written
		b.logf("audit_backup_mismatch", fields{"dir": b.dir, "file": name, "stored_sha256": sum,
			"written_sha256": hex.EncodeToString(b.curHash.Sum(nil))})
	}
	if err := sealSegment(path, sum); err != nil {
		b.setErr("complete "+name, err)
		return
	}
	b.lastSeg.Store(name)
	b.logf("audit_backup_segment", fields{"dir": b.dir, "file": name, "sha256": sum,
		"first_seq": b.curFirst, "last_seq": b.curLast, "records": b.curRecs})
}

// sealSegment writes NAME.sha256 and makes both files read-only.
func sealSegment(path, sum string) error {
	hp := path + ".sha256"
	if _, err := os.Lstat(hp); err != nil {
		hf, err := os.OpenFile(hp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(hf, "%s  %s\n", sum, filepath.Base(path)); err != nil {
			hf.Close()
			return err
		}
		if err := hf.Sync(); err != nil {
			hf.Close()
			return err
		}
		hf.Close()
	}
	if err := os.Chmod(path, 0o440); err != nil {
		return err
	}
	return os.Chmod(hp, 0o440)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// backupSegments lists the segment files of a directory, oldest first.
func backupSegments(dir string) ([]string, error) {
	m, err := filepath.Glob(filepath.Join(dir, "audit-*.log"))
	if err != nil {
		return nil, err
	}
	// by the first sequence number in the name (a clock that went back must not
	// reorder them), then by name
	first := func(p string) uint64 {
		b := strings.TrimSuffix(filepath.Base(p), ".log")
		if i := strings.LastIndexByte(b, '-'); i >= 0 {
			if n, err := strconv.ParseUint(b[i+1:], 10, 64); err == nil {
				return n
			}
		}
		return 0
	}
	sort.SliceStable(m, func(i, j int) bool {
		if fi, fj := first(m[i]), first(m[j]); fi != fj {
			return fi < fj
		}
		return m[i] < m[j]
	})
	return m, nil
}

// resume completes a segment left open by a crash and queues the records of
// the main log that the copy does not have yet (up to seq, the last record
// written; later ones arrive through add).
func (b *auditBackup) resume(mainPath string, seq uint64) {
	segs, err := backupSegments(b.dir)
	if err != nil {
		b.setErr("list", err)
		return
	}
	var have uint64
	for i := len(segs) - 1; i >= 0; i-- {
		p := segs[i]
		if _, err := os.Lstat(p + ".sha256"); err != nil {
			// left open (crash, power loss): cut a partial last line, complete it
			cutPartialLine(p)
			if sum, err := fileSHA256(p); err == nil {
				if st, _ := os.Stat(p); st != nil && st.Size() == 0 {
					os.Remove(p)
					continue
				}
				if err := sealSegment(p, sum); err != nil {
					b.setErr("complete "+filepath.Base(p), err)
				}
			}
		}
		if s := lastSeqOf(p); s > 0 {
			have = s
			break
		}
	}
	if have > seq {
		// the main log starts again from a lower number (a new log, not the one
		// this copy comes from): its segments would not verify as one chain
		b.logf("audit_backup_new_chain", fields{"dir": b.dir, "copy_last_seq": have, "log_seq": seq,
			"note": "the audit log is not the one this copy comes from: use a new audit_backup_dir"})
		return
	}
	if have == seq {
		return
	}
	// the records after "have", from the rotated log and the current one
	var recs []backupRec
	for _, p := range []string{mainPath + ".1", mainPath} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Bytes()
			var r struct {
				Seq uint64 `json:"seq"`
			}
			if json.Unmarshal(line, &r) != nil || r.Seq <= have || r.Seq > seq {
				continue
			}
			recs = append(recs, backupRec{r.Seq, append([]byte(nil), line...)})
		}
		f.Close()
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].seq < recs[j].seq })
	if len(recs) > 0 && have > 0 && recs[0].seq > have+1 {
		b.logf("audit_backup_gap", fields{"dir": b.dir, "from_seq": have + 1, "to_seq": recs[0].seq - 1,
			"reason": "records no longer in the main log (rotated and compressed?)"})
	}
	b.mu.Lock()
	for _, r := range recs {
		b.q = append(b.q, r)
		b.qb += len(r.line) + 1
	}
	b.mu.Unlock()
}

// cutPartialLine removes an unterminated last line (a write cut short).
func cutPartialLine(p string) {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return
	}
	n := int64(1024 * 1024)
	if st.Size() < n {
		n = st.Size()
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, st.Size()-n); err != nil && err != io.EOF {
		return
	}
	if buf[len(buf)-1] == '\n' {
		return
	}
	i := bytes.LastIndexByte(buf, '\n')
	_ = f.Truncate(st.Size() - n + int64(i+1))
}

func lastSeqOf(p string) uint64 {
	f, err := os.Open(p)
	if err != nil {
		return 0
	}
	defer f.Close()
	line, err := lastLine(f)
	if err != nil {
		return 0
	}
	var r struct {
		Seq uint64 `json:"seq"`
	}
	if json.Unmarshal(line, &r) != nil {
		return 0
	}
	return r.Seq
}

// verifySegmentHashes checks every NAME.sha256 of a backup directory.
func verifySegmentHashes(segs []string) (checked int, err error) {
	for _, p := range segs {
		b, rerr := os.ReadFile(p + ".sha256")
		if rerr != nil {
			if errors.Is(rerr, os.ErrNotExist) {
				continue // the open segment
			}
			return checked, rerr
		}
		want := strings.Fields(string(b))
		got, herr := fileSHA256(p)
		if herr != nil {
			return checked, herr
		}
		if len(want) == 0 || !strings.EqualFold(want[0], got) {
			return checked, fmt.Errorf("%s: SHA-256 differs from %s.sha256: the segment was altered", p, filepath.Base(p))
		}
		checked++
	}
	return checked, nil
}
