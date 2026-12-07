//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
// tools.go: login (sshd ForceCommand), admin and audit-verify commands.

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

// cmdLogin is meant as sshd's ForceCommand: it turns an SSH login into a
// ptscry session and refuses everything else, so a group can be confined to
// ptscry (bastion mode). The client's command line is never given to a shell.
//
//	ssh -t host                    -> attach-or-create the session "main"
//	ssh -t host ptscry attach foo  -> allowed ptscry subcommands only
func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	name := fs.String("n", "main", "session used for a plain login")
	if err := fs.Parse(args); err != nil {
		return err
	}
	orig := strings.TrimSpace(os.Getenv("SSH_ORIGINAL_COMMAND"))
	if orig == "" {
		return cmdNew([]string{"-A", "-n", *name})
	}
	for _, r := range orig {
		ok := r == ' ' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' ||
			r == '@' || r == '+' || r == ',' || r == '-' ||
			(r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !ok {
			return &exitStatus{126}
		}
	}
	f := strings.Fields(orig)
	if f[0] != progName || len(f) < 2 {
		fmt.Fprintln(os.Stderr, "ptscry: command not permitted")
		return &exitStatus{126}
	}
	switch f[1] {
	case "new", "attach", "list", "kill", "freeze", "thaw", "run", "wait", "status", "version":
		return dispatchLocal(f[1], f[2:])
	}
	fmt.Fprintf(os.Stderr, "ptscry: %q is not permitted over login\n", f[1])
	return &exitStatus{126}
}

func dispatchLocal(cmd string, rest []string) error {
	switch cmd {
	case "new":
		return cmdNew(rest)
	case "attach":
		return cmdAttach(rest)
	case "list":
		return cmdList(rest)
	case "kill":
		return cmdKill(rest)
	case "freeze":
		return cmdFreeze(rest)
	case "thaw":
		return cmdThaw(rest)
	case "run":
		return cmdRun(rest)
	case "wait":
		return cmdWait(rest)
	case "status":
		return cmdStatus(rest)
	case "version":
		fmt.Println(versionLine())
		return nil
	}
	return fmt.Errorf("unknown command %q", cmd)
}

// cmdAdmin: ptscry admin list | kill <user> <session> | stop <user>
func cmdAdmin(args []string) error {
	if standalone() {
		return errors.New("admin commands need the monitor (not available in standalone mode)")
	}
	if len(args) == 0 {
		return errors.New("usage: ptscry admin list | kill <user> <session> | stop <user> | reexec")
	}
	var hl hello
	switch {
	case args[0] == "list" && len(args) == 1:
		hl = hello{Op: "admin-list"}
	case args[0] == "kill" && len(args) == 3:
		hl = hello{Op: "admin-kill", User: args[1], Name: args[2]}
	case args[0] == "stop" && len(args) == 2:
		hl = hello{Op: "admin-stop", User: args[1]}
	case args[0] == "reexec" && len(args) == 1:
		hl = hello{Op: "admin-reexec"}
	case args[0] == "setup" && len(args) >= 3:
		// as "ptscry setup users|keys ...", without sudo for admin_group: the
		// monitor does it; a key file is read here, by the caller
		hl = hello{Op: "admin-setup", Cmd: args[1:]}
		if (args[1] == "keys" || args[1] == "key") && (args[2] == "add" || args[2] == "import") && len(args) == 5 && args[4] != "-home" {
			var raw []byte
			var err error
			if args[4] == "-" {
				raw, err = io.ReadAll(io.LimitReader(os.Stdin, maxOpText+1))
			} else {
				raw, err = os.ReadFile(args[4])
			}
			if err != nil {
				return err
			}
			if len(raw) > maxOpText {
				return fmt.Errorf("too many keys at once (at most %d bytes)", maxOpText)
			}
			hl.Cmd = append(append([]string{}, args[1:4]...), "-")
			hl.Text = string(raw)
		}
	default:
		return errors.New("usage: ptscry admin list | kill <user> <session> | stop <user> | reexec | setup users|keys|frontend ...")
	}
	fc, r, err := connect(hl, false)
	if err != nil {
		return err
	}
	fc.c.Close()
	if hl.Op == "admin-reexec" {
		return waitReexec(r.Message)
	}
	if hl.Op == "admin-setup" {
		fmt.Print(r.Text)
		return nil
	}
	if hl.Op != "admin-list" {
		fmt.Println(r.Message)
		return nil
	}
	if len(r.Sessions) == 0 {
		fmt.Println("no sessions")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "USER\tNAME\tPID\tATTACHED\tCREATED\tCOMMAND")
	for _, s := range r.Sessions {
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\t%s\n", s.User, s.Name, s.PID, s.Attached,
			s.Created.Local().Format("2006-01-02 15:04:05"), s.Cmd)
	}
	return tw.Flush()
}

// cmdAuditVerify checks the hash chain of one or more audit files (in order)
// and, with -k, their seals. A directory stands for the segments of a backup
// copy (audit_backup_dir), whose SHA-256 files are checked too.
func cmdAuditVerify(args []string) error {
	fs := flag.NewFlagSet("audit-verify", flag.ContinueOnError)
	var keyFiles multiFlag
	fs.Var(&keyFiles, "k", "verification key of the seals (from ptscry audit-seal-init); repeat it, in order, for later sealing periods")
	if err := fs.Parse(args); err != nil {
		return err
	}
	args = fs.Args()
	if len(args) == 0 {
		args = []string{defaultAuditLog}
	}
	var vks []*verifyKey
	for _, kf := range keyFiles {
		vk, err := loadVerifyKey(kf)
		if err != nil {
			return err
		}
		vks = append(vks, vk)
	}
	var files []string
	segs := 0
	for _, a := range args {
		if st, err := os.Stat(a); err == nil && st.IsDir() {
			s, err := backupSegments(a)
			if err != nil {
				return err
			}
			if len(s) == 0 {
				return fmt.Errorf("%s: no audit segments (audit-*.log)", a)
			}
			n, err := verifySegmentHashes(s)
			if err != nil {
				fmt.Printf("FAIL: %v\n", err)
				return &exitStatus{1}
			}
			segs += n
			files = append(files, s...)
			continue
		}
		files = append(files, a)
	}
	res, err := verifyChain(files, vks)
	if err != nil {
		fmt.Printf("FAIL after %d valid records: %v\n", res.records, err)
		return &exitStatus{1}
	}
	fmt.Printf("OK: %d records, sequence and hash chain intact (%d files)\n", res.records, len(files))
	if segs > 0 {
		fmt.Printf("OK: %d backup segments match their SHA-256\n", segs)
	}
	switch {
	case res.sealed == 0:
		fmt.Println("not sealed: the chain alone does not resist someone who becomes root here (ptscry audit-seal-init)")
	case len(vks) == 0:
		fmt.Printf("sealed: %d records (epochs %d..%d), seals NOT checked: give the verification key with -k\n", res.sealed, res.epochs[0], res.epochs[1])
	default:
		fmt.Printf("OK: %d seals verified with the key (epochs %d..%d)\n", res.verified, res.epochs[0], res.epochs[1])
		if res.periods > 0 {
			fmt.Printf("note: %d new sealing period(s), verified with the following key(s)\n", res.periods)
		}
	}
	if res.before > 0 && res.sealed > 0 {
		fmt.Printf("note: the first %d records predate the sealing (not sealed)\n", res.before)
	}
	return nil
}

// waitReexec follows a re-exec until it is done: 0 when the monitor runs the
// new program, an error (exit status 1) with the reason when it did not.
func waitReexec(id string) error {
	if !nameRe.MatchString(id) {
		// a monitor older than 0.7.5 answers only "requested": it is the
		// version after the exec that tells
		id = "unknown"
	}
	fmt.Fprintln(os.Stderr, "re-exec of the monitor in progress...")
	deadline := time.Now().Add(60 * time.Second)
	last := ""
	for time.Now().Before(deadline) {
		time.Sleep(400 * time.Millisecond)
		fc, r, err := connect(hello{Op: "admin-reexec-status", Name: id}, false)
		if err != nil {
			msg := err.Error()
			switch {
			case strings.HasPrefix(msg, "re-exec failed"):
				return errors.New(msg)
			case strings.Contains(msg, "monitor version "+progVersion):
				fmt.Printf("monitor re-executed: now %s\n", progVersion)
				return nil
			}
			last = msg // the monitor is busy with the exec, or still the old one
			continue
		}
		fc.c.Close()
		if f := strings.Fields(r.Message); len(f) == 2 && f[0] == "ok" {
			fmt.Printf("monitor re-executed: now %s\n", f[1])
			return nil
		}
	}
	if last != "" {
		return fmt.Errorf("the re-exec did not finish within 60 seconds (%s): see \"sudo ptscry check\" and the audit log", last)
	}
	return errors.New("the re-exec did not finish within 60 seconds: see \"sudo ptscry check\" and the audit log")
}

// multiFlag collects a repeated option (-k A -k B).
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
