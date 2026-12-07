//go:build linux

// ptscry - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
// setup_frontend.go: "ptscry setup frontend": turns the built-in SSH front-end
// on in one step: its account, the host key, the key directory, "frontend =
// yes" in the configuration (validated before it is written, the old file
// kept as .bak) and a reload of the running monitor.

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var keyLineRe = regexp.MustCompile(`^\s*#?\s*([a-z_]+)\s*=`)

// setGlobalKey sets key = value in the [global] section of a configuration
// text: it replaces the line (also a commented one) or adds it right after the
// section header. Comments and everything else are kept.
func setGlobalKey(text, key, value string) string {
	lines := strings.Split(text, "\n")
	section, globalAt, done := "", -1, false
	var commented = -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			section = strings.ToLower(strings.Trim(t, "[] "))
			if section == "global" {
				globalAt = i
			}
			continue
		}
		if section != "global" && !(section == "" && globalAt < 0) {
			continue
		}
		m := keyLineRe.FindStringSubmatch(l)
		if m == nil || m[1] != key {
			continue
		}
		if strings.HasPrefix(t, "#") {
			if commented < 0 {
				commented = i
			}
			continue
		}
		lines[i] = key + " = " + value
		done = true
	}
	if done {
		return strings.Join(lines, "\n")
	}
	if commented >= 0 {
		lines[commented] = key + " = " + value
		return strings.Join(lines, "\n")
	}
	if globalAt < 0 {
		return "[global]\n" + key + " = " + value + "\n" + text
	}
	out := append([]string{}, lines[:globalAt+1]...)
	out = append(out, key+" = "+value)
	return strings.Join(append(out, lines[globalAt+1:]...), "\n")
}

func setupFrontend(w io.Writer) error {
	if err := needRoot("set up the front-end"); err != nil {
		return err
	}
	path := configPath()
	g, err := setupConfig()
	if err != nil {
		return err
	}
	// 1. the account the front-end runs as
	if _, err := lookupUserName(g.FrontendUser); err == nil {
		fmt.Fprintf(w, "account %s: already there\n", g.FrontendUser)
	} else {
		nologin := "/usr/sbin/nologin"
		if _, err := os.Stat(nologin); err != nil {
			nologin = "/sbin/nologin"
		}
		if out, err := exec.Command("useradd", "-r", "-M", "-s", nologin, "-c", "ptscry ssh front-end", g.FrontendUser).CombinedOutput(); err != nil {
			return fmt.Errorf("useradd %s: %v %s", g.FrontendUser, err, strings.TrimSpace(string(out)))
		}
		fmt.Fprintf(w, "account %s: created (no login shell)\n", g.FrontendUser)
	}
	// 2. the host key
	if _, err := os.Stat(g.FrontendHostKey); err == nil {
		fmt.Fprintf(w, "host key: already there (%s)\n", g.FrontendHostKey)
	} else {
		if err := ensureRootDir("/etc/ptscry", 0o755); err != nil {
			return err
		}
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "ptscry front-end", "-f", g.FrontendHostKey).CombinedOutput(); err != nil {
			return fmt.Errorf("ssh-keygen: %v %s (is openssh-client installed?)", err, strings.TrimSpace(string(out)))
		}
		_ = os.Chmod(g.FrontendHostKey, 0o600)
		fp, _ := exec.Command("ssh-keygen", "-lf", g.FrontendHostKey+".pub").Output()
		fmt.Fprintf(w, "host key: created, fingerprint %s\n", strings.Fields(string(fp) + " ? ?")[1])
	}
	// 3. the directory of the users' public keys
	if g.FrontendKeysDir != "none" {
		if err := ensureRootDir(g.FrontendKeysDir, 0o755); err != nil {
			return err
		}
	}
	// 4. frontend = yes
	if g.Frontend {
		fmt.Fprintf(w, "%s: frontend = yes already\n", path)
	} else {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		next := setGlobalKey(string(raw), "frontend", "yes")
		tmp := path + ".new"
		if err := os.WriteFile(tmp, []byte(next), 0o644); err != nil {
			return err
		}
		cf, err := parseConfigFile(tmp)
		if err == nil && !cf.resolve("", nil).Frontend {
			err = errors.New("frontend still off after the change")
		}
		if err != nil {
			os.Remove(tmp)
			return fmt.Errorf("could not turn the front-end on in %s: %v (set \"frontend = yes\" in [global] by hand)", path, err)
		}
		_ = os.WriteFile(path+".bak", raw, 0o644)
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s: frontend = yes (previous file: %s.bak)\n", path, path)
	}
	// 5. the running monitor rereads its configuration
	if out, err := exec.Command("systemctl", "is-active", "ptscry-monitor").Output(); err == nil && strings.TrimSpace(string(out)) == "active" {
		if out, err := exec.Command("systemctl", "reload", "ptscry-monitor").CombinedOutput(); err != nil {
			fmt.Fprintf(w, "systemctl reload ptscry-monitor: %v %s\n", err, strings.TrimSpace(string(out)))
		} else {
			fmt.Fprintln(w, "monitor: configuration reloaded, the front-end starts now")
		}
	} else {
		fmt.Fprintln(w, "monitor: not running; start it with: systemctl enable --now ptscry-monitor")
	}
	cf, _ := parseConfigFile(path)
	listen := g.FrontendListen
	if cf != nil {
		listen = cf.resolve("", nil).FrontendListen
	}
	fmt.Fprintf(w, "\nThe front-end listens on %s. Open that port in the firewall, for example:\n", listen)
	port := listen[strings.LastIndexByte(listen, ':')+1:]
	fmt.Fprintf(w, "  firewall-cmd --add-port=%s/tcp --permanent && firewall-cmd --reload    (RHEL/Alma)\n", port)
	fmt.Fprintf(w, "  ufw allow %s/tcp                                                    (Ubuntu)\n", port)
	fmt.Fprintln(w, "Then give each user a public key: ptscry setup keys add USER FILE   (and check: ptscry check -u USER)")
	return nil
}

// frontendSetupTo is "setup frontend show | listen LIST", by root on the
// command line (cli) or through the monitor (an administrator, ptscry-gui).
func frontendSetupTo(w io.Writer, cfgPath string, g config, args []string, cli bool) error {
	switch {
	case len(args) == 1 && args[0] == "show":
		frontendShow(w, g)
		return nil
	case len(args) >= 2 && args[0] == "listen":
		val := strings.Join(args[1:], " ")
		es, err := parseListen(val)
		if err != nil {
			return err
		}
		for _, e := range es {
			if p, _ := strconv.Atoi(e.port); p < 1024 {
				return fmt.Errorf("port %s is privileged: the front-end runs without privileges and cannot bind it (use 1024 or above, e.g. 2222)", e.port)
			}
		}
		val = formatListen(es)
		if val == g.FrontendListen {
			fmt.Fprintf(w, "frontend_listen = %s (unchanged)\n", val)
			return nil
		}
		if err := setConfigKey(cfgPath, "frontend_listen", val, func(c config) bool { return c.FrontendListen == val }); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s: frontend_listen = %s (previous file: %s.bak)\n", cfgPath, val, cfgPath)
		if _, notes, err := resolveListen(es); err != nil {
			fmt.Fprintf(w, "note: %v\n", err)
		} else {
			for _, n := range notes {
				fmt.Fprintf(w, "note: %s\n", n)
			}
		}
		if !g.Frontend {
			fmt.Fprintln(w, "the front-end is off (frontend = no): it will listen there once turned on (ptscry setup frontend)")
		}
		if cli {
			reloadMonitor(w)
		} // through the monitor: it reloads itself after the reply is built
		fmt.Fprintf(w, "open the port in the firewall if needed: %s/tcp\n", strings.Join(listenPorts(es), "/tcp, "))
		return nil
	}
	return errors.New("usage: setup frontend show | setup frontend listen HOST:PORT|:PORT|%INTERFACE:PORT[,...]")
}

// frontendShow prints, one item per line (ptscry-gui reads it):
//
//	frontend yes|no
//	listen <frontend_listen>
//	bound <addr>...          the addresses it is listening on now
//	note <text>
//	iface <name> up|down <addr>...
func frontendShow(w io.Writer, g config) {
	on := "no"
	if g.Frontend {
		on = "yes"
	}
	fmt.Fprintf(w, "frontend %s\n", on)
	fmt.Fprintf(w, "listen %s\n", g.FrontendListen)
	if es, err := parseListen(g.FrontendListen); err == nil {
		addrs, notes, _ := resolveListen(es)
		var bound []string
		if g.Frontend {
			for _, a := range addrs {
				if c, err := net.DialTimeout("tcp", localDialAddr(a), 500*time.Millisecond); err == nil {
					c.Close()
					bound = append(bound, a)
				}
			}
		}
		fmt.Fprintf(w, "bound %s\n", strings.Join(bound, " "))
		for _, n := range notes {
			fmt.Fprintf(w, "note %s\n", n)
		}
	}
	for _, l := range interfacesReport() {
		fmt.Fprintln(w, l)
	}
}

// setConfigKey sets key = value in [global] of the configuration file: the
// new text must parse and satisfy ok before it replaces the file (the old one
// is kept as .bak).
func setConfigKey(path, key, value string, ok func(config) bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	next := setGlobalKey(string(raw), key, value)
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(next), fi.Mode().Perm()); err != nil {
		return err
	}
	cf, err := parseConfigFile(tmp)
	if err == nil && !ok(cf.resolve("", nil)) {
		err = fmt.Errorf("%s did not take the new value", key)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("could not change %s in %s: %v", key, path, err)
	}
	_ = os.WriteFile(path+".bak", raw, fi.Mode().Perm())
	return os.Rename(tmp, path)
}

// reloadMonitor asks the running monitor (systemd unit) to read its
// configuration again.
func reloadMonitor(w io.Writer) {
	if out, err := exec.Command("systemctl", "is-active", "ptscry-monitor").Output(); err == nil && strings.TrimSpace(string(out)) == "active" {
		if out, err := exec.Command("systemctl", "reload", "ptscry-monitor").CombinedOutput(); err != nil {
			fmt.Fprintf(w, "systemctl reload ptscry-monitor: %v %s\n", err, strings.TrimSpace(string(out)))
		} else {
			fmt.Fprintln(w, "monitor: configuration reloaded")
		}
	} else {
		fmt.Fprintln(w, "monitor: not running (the change applies when it starts)")
	}
}
