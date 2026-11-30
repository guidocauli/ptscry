//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// Tests of the forward-secure sealing and of the second copy of the audit log.

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testSealer starts sealing as audit-seal-init would, without the file checks
// (they want root): K(0) is returned for the verifier.
func testSealer(t *testing.T, dir string, interval time.Duration) (*sealer, *verifyKey) {
	t.Helper()
	var k0 [32]byte
	copy(k0[:], bytes.Repeat([]byte{7}, 32))
	t0 := time.Now().Unix() - int64(interval/time.Second)
	s := &sealer{path: filepath.Join(dir, "seal.state"), t0: t0, interval: interval, epoch: 1, key: sealEvolve(k0)}
	s.save()
	vk := &verifyKey{t0: t0, interval: interval, key0: k0, ck: k0}
	return s, vk
}

func readLines(t *testing.T, p string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n"))
}

func writeLines(t *testing.T, p string, lines [][]byte) {
	t.Helper()
	if err := os.WriteFile(p, append(bytes.Join(lines, []byte("\n")), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSealLineRoundTrip(t *testing.T) {
	var k [32]byte
	body := []byte(`{"event":"x","seq":1,"si":3}`)
	line := sealLine(body, k)
	b, mac := unsealLine(line)
	if !bytes.Equal(b, body) || mac != sealMAC(k, body) {
		t.Fatalf("round trip: %s %s", b, mac)
	}
	for _, bad := range []string{`{"seq":1}`, `{"mac":"zz"}`, ``} {
		if b, _ := unsealLine([]byte(bad)); b != nil {
			t.Errorf("%q must not unseal", bad)
		}
	}
	var r map[string]any
	if json.Unmarshal(line, &r) != nil || r["mac"] == nil {
		t.Fatalf("not JSON: %s", line)
	}
}

func TestAuditSealForwardSecure(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	a, err := openChainAudit(p, false)
	if err != nil {
		t.Fatal(err)
	}
	a.log("before_sealing", nil) // a log that existed before sealing was turned on
	s, vk := testSealer(t, dir, time.Second)
	a.enableSeal(s)
	a.log("one", fields{"user": "anna"})
	time.Sleep(1100 * time.Millisecond) // next epoch: the key of "one" is gone
	a.log("two", nil)
	a.log("three", nil)
	a.f.Close()

	res, err := verifyChain([]string{p}, []*verifyKey{vk})
	if err != nil || res.records != 4 || res.verified != 3 || res.before != 1 {
		t.Fatalf("clean log: %+v %v", res, err)
	}
	if res.epochs[1] <= res.epochs[0] {
		t.Fatalf("the key must have changed: %+v", res)
	}
	// without the key: the chain, and the count of seals
	if res, err := verifyChain([]string{p}, nil); err != nil || res.sealed != 3 || res.verified != 0 {
		t.Fatalf("without key: %+v %v", res, err)
	}

	lines := readLines(t, p)
	// the attacker is root now: he has the CURRENT key (epoch of "three") and
	// rewrites "one" (user anna -> mario), recomputing chain and seals
	cur := s.key
	forge := func(lines [][]byte, from int) [][]byte {
		out := append([][]byte(nil), lines...)
		prev := ""
		for i := range out {
			var r map[string]any
			_ = json.Unmarshal(out[i], &r)
			if i >= from {
				if prev != "" {
					r["prev"] = prev
				}
				delete(r, "mac")
				body, _ := json.Marshal(r)
				if r["si"] != nil {
					out[i] = sealLine(body, cur)
				} else {
					out[i] = body
				}
			}
			sum := sha256.Sum256(out[i])
			prev = hex.EncodeToString(sum[:])
		}
		return out
	}
	tampered := append([][]byte(nil), lines...)
	tampered[1] = bytes.Replace(tampered[1], []byte(`"anna"`), []byte(`"mario"`), 1)
	edit := filepath.Join(dir, "edit.log")
	writeLines(t, edit, forge(tampered, 1))
	if _, err := verifyChain([]string{edit}, nil); err != nil {
		t.Fatalf("the plain chain cannot see a rewrite by root (this is why sealing exists): %v", err)
	}
	if _, err := verifyChain([]string{edit}, []*verifyKey{vk}); err == nil || !strings.Contains(err.Error(), "seal does not match") {
		t.Fatalf("a record of a past epoch rewritten with the current key must fail: %v", err)
	}

	// removing a record from the middle and re-chaining the rest: the later
	// records keep their old seals, which cover the old "prev"
	cut := append(append([][]byte(nil), lines[:2]...), lines[3:]...)
	writeLines(t, edit, cut)
	if _, err := verifyChain([]string{edit}, []*verifyKey{vk}); err == nil {
		t.Fatal("a removed record must be detected")
	}

	// backdating: a new record claiming the time of epoch 1, sealed with the current key
	var r map[string]any
	_ = json.Unmarshal(lines[3], &r)
	sum := sha256.Sum256(lines[3])
	seq, _ := r["seq"].(float64)
	r["seq"], r["prev"], r["event"] = seq+1, hex.EncodeToString(sum[:]), "forged"
	r["ts"] = time.Unix(vk.t0, 0).Add(vk.interval).UTC().Format(time.RFC3339Nano) // inside epoch 1
	r["si"] = s.epoch
	delete(r, "mac")
	body, _ := json.Marshal(r)
	writeLines(t, edit, append(append([][]byte(nil), lines...), sealLine(body, cur)))
	if _, err := verifyChain([]string{edit}, []*verifyKey{vk}); err == nil || !strings.Contains(err.Error(), "outside its seal epoch") {
		t.Fatalf("a backdated record must be detected: %v", err)
	}

	// an unsealed record after sealing began
	delete(r, "si")
	r["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	body, _ = json.Marshal(r)
	writeLines(t, edit, append(append([][]byte(nil), lines...), body))
	if _, err := verifyChain([]string{edit}, []*verifyKey{vk}); err == nil || !strings.Contains(err.Error(), "without seal") {
		t.Fatalf("an unsealed record after sealing must fail: %v", err)
	}

	// the wrong verification key
	other := *vk
	other.key0[0] ^= 1
	other.ce, other.ck = 0, other.key0
	if _, err := verifyChain([]string{p}, []*verifyKey{&other}); err == nil {
		t.Fatal("a different key must not verify")
	}

	// the state on disk holds only the current key, never K(0) or K(1)
	st, _ := os.ReadFile(s.path)
	k1 := sealEvolve(vk.key0)
	if bytes.Contains(st, []byte(hex.EncodeToString(vk.key0[:]))) || bytes.Contains(st, []byte(hex.EncodeToString(k1[:]))) {
		t.Fatal("an old key is still on disk")
	}
	if !bytes.Contains(st, []byte("epoch "+strconv.FormatUint(s.epoch, 10))) {
		t.Fatalf("state not saved at the current epoch: %s", st)
	}
}

func TestAuditBackupSegments(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	bdir := filepath.Join(dir, "copy")
	a, err := openChainAudit(p, false)
	if err != nil {
		t.Fatal(err)
	}
	a.log("before_copy", nil) // already in the log: the copy picks it up
	b, err := newAuditBackup(bdir, time.Second, false)
	if err != nil {
		t.Fatal(err)
	}
	a.enableBackup(b)
	for i := 0; i < 5; i++ {
		a.log("r", fields{"i": i})
	}
	time.Sleep(6500 * time.Millisecond) // a segment is complete after 1 s (checked every 5 s)
	for i := 0; i < 3; i++ {
		a.log("s", fields{"i": i})
	}
	a.close() // completes the last segment

	segs, _ := backupSegments(bdir)
	if len(segs) < 2 {
		t.Fatalf("segments: %v", segs)
	}
	for _, sp := range segs {
		st, err := os.Stat(sp)
		if err != nil || st.Mode().Perm() != 0o440 {
			t.Fatalf("%s must be complete and read-only: %v %v", sp, st.Mode(), err)
		}
		if _, err := os.Stat(sp + ".sha256"); err != nil {
			t.Fatalf("missing %s.sha256", sp)
		}
	}
	if n, err := verifySegmentHashes(segs); err != nil || n != len(segs) {
		t.Fatalf("hashes: %d %v", n, err)
	}
	// the copy is the same chain as the log: same records, same hashes
	main, err := verifyChain([]string{p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := verifyChain(segs, nil)
	if err != nil {
		t.Fatalf("copy chain: %v", err)
	}
	// the log has, after the copy, the segment records and audit_close
	if cp.records < 9 || cp.records > main.records {
		t.Fatalf("copy %d records, log %d", cp.records, main.records)
	}
	// each completed segment is named in the main log with its hash
	logged := 0
	for _, l := range readLines(t, p) {
		if bytes.Contains(l, []byte(`"audit_backup_segment"`)) {
			logged++
		}
	}
	if logged != len(segs) {
		t.Fatalf("segments in the log: %d of %d", logged, len(segs))
	}

	// restart: the copy continues from what it has, without duplicates
	a2, err := openChainAudit(p, false)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := newAuditBackup(bdir, time.Hour, false)
	a2.enableBackup(b2)
	a2.log("after_restart", nil)
	a2.close()
	segs, _ = backupSegments(bdir)
	cp2, err := verifyChain(segs, nil)
	if err != nil {
		t.Fatalf("copy after restart: %v", err)
	}
	main2, _ := verifyChain([]string{p}, nil)
	if cp2.records+2 != main2.records { // the last two (segment record, audit_close) go at the next start
		t.Fatalf("after restart: copy %d, log %d", cp2.records, main2.records)
	}

	// a segment altered on the storage
	_ = os.Chmod(segs[0], 0o600)
	data, _ := os.ReadFile(segs[0])
	_ = os.WriteFile(segs[0], bytes.Replace(data, []byte(`"r"`), []byte(`"x"`), 1), 0o600)
	if _, err := verifySegmentHashes(segs); err == nil {
		t.Fatal("an altered segment must be detected")
	}
}

func TestAuditBackupResumeAfterCrash(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	bdir := filepath.Join(dir, "copy")
	_ = os.MkdirAll(bdir, 0o700)
	a, _ := openChainAudit(p, false)
	for i := 0; i < 4; i++ {
		a.log("r", fields{"i": i})
	}
	a.f.Close()
	lines := readLines(t, p)
	// a segment left open by a crash: two records and half of a third
	seg := filepath.Join(bdir, "audit-20260101T000000Z-000000000001.log")
	partial := append(append(append([]byte{}, lines[0]...), '\n'), append(append(lines[1], '\n'), lines[2][:10]...)...)
	_ = os.WriteFile(seg, partial, 0o600)

	a2, _ := openChainAudit(p, false)
	b, _ := newAuditBackup(bdir, time.Hour, false)
	a2.enableBackup(b)
	a2.close()
	segs, _ := backupSegments(bdir)
	if _, err := os.Stat(seg + ".sha256"); err != nil {
		t.Fatal("the crashed segment must be completed")
	}
	res, err := verifyChain(segs, nil)
	if err != nil {
		t.Fatalf("copy after crash: %v", err)
	}
	if res.records != 4 {
		t.Fatalf("records 3 and 4 must be copied, once: %d", res.records)
	}
	if _, err := verifySegmentHashes(segs); err != nil {
		t.Fatal(err)
	}
}

// audit_backup_required: while the copy fails the log is "not healthy" (the
// monitor refuses new requests); it recovers when the storage is back.
func TestAuditBackupRequired(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	bdir := filepath.Join(dir, "copy")
	a, _ := openChainAudit(p, false)
	b, err := newAuditBackup(bdir, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	a.enableBackup(b)
	a.log("ok", nil)
	time.Sleep(300 * time.Millisecond)
	if !a.healthy() {
		t.Fatal("healthy at start")
	}
	a.bk.close() // the open segment is completed; the storage goes away
	_ = os.RemoveAll(bdir)
	a.bk.start()
	a.log("lost_storage", nil)
	deadline := time.Now().Add(3 * time.Second)
	for a.healthy() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if a.healthy() {
		t.Fatal("a failing required copy must make the log unhealthy")
	}
	_ = os.MkdirAll(bdir, 0o700) // the storage is back (not recreated by ptscry: it could be an unmounted NFS)
	deadline = time.Now().Add(8 * time.Second)
	for !a.healthy() && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !a.healthy() {
		t.Fatal("the copy must recover")
	}
	a.close()
	segs, _ := backupSegments(bdir)
	if res, err := verifyChain(segs, nil); err != nil || res.records < 2 {
		t.Fatalf("records kept while failing must be copied: %+v %v", res, err)
	}
}

// Segments sort by their first sequence number, not by the time in the name
// (a clock that went back).
func TestBackupSegmentsOrder(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"audit-20260101T100000Z-000000000050.log", "audit-20260101T090000Z-000000000120.log", "audit-20260101T110000Z-000000000001.log"} {
		_ = os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	segs, _ := backupSegments(dir)
	var got []string
	for _, s := range segs {
		got = append(got, filepath.Base(s)[23:35])
	}
	if strings.Join(got, ",") != "000000000001,000000000050,000000000120" {
		t.Fatalf("order: %v", got)
	}
}

// audit-seal-init -force while the monitor runs: the monitor must not
// overwrite the new state with its old key.
func TestSealStateReinitNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	s, _ := testSealer(t, dir, time.Second)
	other := map[string]string{"t0": strconv.FormatInt(s.t0+999, 10), "interval": "1", "epoch": "1", "key": strings.Repeat("ab", 32)}
	if err := writeSealFile(s.path, sealStateMagic, other); err != nil {
		t.Fatal(err)
	}
	s.at(time.Now().Add(5 * time.Second)) // an epoch change: the monitor would save
	b, _ := os.ReadFile(s.path)
	if !strings.Contains(string(b), strings.Repeat("ab", 32)) || s.saveErr == "" {
		t.Fatalf("the re-initialized state was overwritten: %s", b)
	}
}

// Records queued while the disk failed are followed, once written, by a
// record that says so (they may fall outside their seal epoch).
func TestAuditDelayedRecordsReported(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	a, _ := openChainAudit(p, false)
	a.log("ok", nil)
	good := a.f
	bad, _ := os.Open(os.DevNull) // read-only: writes fail
	a.mu.Lock()
	a.f = bad
	a.mu.Unlock()
	a.log("while_failing_1", nil)
	a.log("while_failing_2", nil)
	a.mu.Lock()
	a.f = good
	a.mu.Unlock()
	a.log("after", nil)
	a.f.Close()
	var found map[string]any
	for _, l := range readLines(t, p) {
		var r map[string]any
		_ = json.Unmarshal(l, &r)
		if r["event"] == "audit_delayed_records" {
			found = r
		}
	}
	if found == nil || found["count"].(float64) < 2 {
		t.Fatalf("audit_delayed_records missing or wrong: %v", found)
	}
	if res, err := verifyChain([]string{p}, nil); err != nil || res.records < 5 {
		t.Fatalf("chain: %+v %v", res, err)
	}
}

// A new sealing period (audit-seal-init -force): the old records verify with
// the old key, the new ones with the new key, given in order.
func TestAuditSealTwoPeriods(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "audit.log")
	a, _ := openChainAudit(p, false)
	s1, vk1 := testSealer(t, dir, time.Second)
	a.enableSeal(s1)
	a.log("old_1", nil)
	time.Sleep(1100 * time.Millisecond)
	a.log("old_2", nil)
	// new period: a different K(0), epochs from 1 again
	var k0 [32]byte
	copy(k0[:], bytes.Repeat([]byte{9}, 32))
	t0 := time.Now().Unix() - 1
	s2 := &sealer{path: filepath.Join(dir, "seal2.state"), t0: t0, interval: time.Second, epoch: 1, key: sealEvolve(k0)}
	vk2 := &verifyKey{t0: t0, interval: time.Second, key0: k0, ck: k0}
	a.enableSeal(s2)
	a.log("new_1", nil)
	a.f.Close()
	if res, err := verifyChain([]string{p}, []*verifyKey{vk1, vk2}); err != nil || res.periods != 1 || res.verified != 3 {
		t.Fatalf("two keys: %+v %v", res, err)
	}
	vk1.ce, vk1.ck = 0, vk1.key0
	if _, err := verifyChain([]string{p}, []*verifyKey{vk1}); err == nil {
		t.Fatal("the new period must not verify with the old key alone")
	}
	if _, err := verifyChain([]string{p}, nil); err != nil {
		t.Fatalf("without keys the chain alone: %v", err)
	}
}
