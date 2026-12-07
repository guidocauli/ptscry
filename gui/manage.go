// ptscry-gui - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
// manage.go: "Gestione ptscry", schematic: one page per thing (sessions, users,
// keys, system), each a table with the actions on its rows and a few buttons
// above it; what an action needs is asked in a small form. Errors and the
// output worth reading open in a modal window; a plain success is a notice.

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"ptscry/internal/rclient"
)

// what a profile can do
const (
	capAll     = iota // every profile: through the SSH front-end or the local host
	capLocal          // any ptscry: this computer (with or without server) or a remote one
	capAdmin          // a monitor, here or remote: root, admin_root_groups or admin_group
	capService        // this computer, Linux: the systemd service of the monitor
	capStandby        // only the profile without server: start the host
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]{0,63}$`) // not "-...": an option on a command line

// localOnly are the commands that exist only on this computer (not over SSH).
var localOnly = map[string]bool{"config": true, "check": true, "doctor": true, "admin": true, "audit-verify": true, "totp-init": true, "host": true}

// remoteAdmin are the local-only commands a remote profile sends over SSH
// too: they work over a plain ssh login (a shell), where the remote monitor
// decides who administers it; the front-end and "ptscry login" refuse them.
var remoteAdmin = map[string]bool{"config": true, "check": true, "admin": true, "audit-verify": true}

// restrictedMsg: what a remote server says when it allows only the session commands.
const restrictedMsg = "questo server accetta via SSH solo i comandi delle sessioni (front-end di ptscry o login ristretto " +
	"\"ptscry login\"): per amministrarlo da qui serve un accesso ssh normale, con una shell, da amministratore di ptscry su quel server"

func restrictedRefusal(out string) bool {
	return strings.Contains(out, "not permitted over ssh") || strings.Contains(out, "not permitted over login") ||
		strings.Contains(out, "command not permitted") || strings.Contains(out, "not permitted over the front-end")
}

// execCmd runs a ptscry command for the profile and returns what it printed.
func (h *hub) execCmd(args []string, d time.Duration) (string, error) {
	return h.execCmdIn(args, d, "")
}

// execCmdIn is execCmd with a standard input (local commands only).
func (h *hub) execCmdIn(args []string, d time.Duration, stdin string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("comando vuoto")
	}
	local := h.p.Mode == "standalone" || (localOnly[args[0]] && !(h.p.Mode == "remote" && remoteAdmin[args[0]]))
	if local {
		if h.p.Mode == "remote" {
			return "", errors.New("questo comando vale solo per questo computer: scegli il profilo locale")
		}
		pp := h.p
		if pp.Mode != "standalone" {
			pp = profile{} // the ptscry installed here, not an address
		}
		bin, err := ptscryBinary(pp)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = cmdEnv()
		if h.p.Mode == "standalone" {
			conf, _, err := localConf()
			if err != nil {
				return "", err
			}
			cmd.Env = append(cmd.Env, "PTSCRY_STANDALONE=1", "PTSCRY_CONFIG="+conf)
		}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		err = cmd.Run()
		if ctx.Err() != nil {
			return out.String(), errors.New("tempo scaduto")
		}
		return out.String(), err
	}
	line, _, _, err := rclient.Cmdline(args)
	if err != nil {
		return "", err
	}
	cl, err := h.client()
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	var in io.Reader
	if stdin != "" {
		in = strings.NewReader(stdin)
	}
	res, err := rclient.RunInput(cl, line, in, &out, &out)
	if err != nil {
		return out.String(), err
	}
	if res.Code != 0 {
		if remoteAdmin[args[0]] && restrictedRefusal(out.String()) {
			return restrictedMsg, errors.New("non permesso da questo accesso")
		}
		return out.String(), fmt.Errorf("uscita %d", res.Code)
	}
	return out.String(), nil
}

// ---- the pages ----

var mgPages = []struct{ key, label, about string }{
	{"sess", "Sessioni", "Le sessioni del server scelto. Le azioni sono sulla riga; Nuova sessione ed Esegui un job sopra l'elenco."},
	{"users", "Utenti", "Chi puo' usare ptscry sul server scelto e chi lo amministra (root, admin_root_groups o admin_group). Su un server remoto serve un accesso ssh normale, da amministratore li'."},
	{"keys", "Chiavi", "Le chiavi con cui un utente entra dal front-end SSH del server scelto."},
	{"sys", "Sistema", "Controlli, host, monitor e servizio."},
}

// pageAvail: what a page needs. Users and keys exist only with a monitor
// (this computer's or a remote one); the system page always has something.
func pageAvail(page, mode string) bool {
	switch page {
	case "users", "keys":
		return mode == "local" || mode == "remote"
	case "sess":
		return mode != ""
	}
	for _, a := range mgActions {
		if a.page == page && a.avail(mode) {
			return true
		}
	}
	return false
}

// mgAction is a button of the system page; danger asks first and is red;
// output opens what the command printed in a window.
type mgAction struct {
	page    string
	section string
	label   string
	about   string
	cap     int
	danger  bool
	output  bool
	args    []string
	special string // "host-start", "service:<verb>", "frontend-listen" (a window of its own)
	reload  bool
}

var mgActions = []mgAction{
	{page: "sys", section: "Controlli", label: "Verifica l'installazione", about: "permessi, configurazione, servizio (ptscry check)", cap: capLocal, output: true, args: []string{"check"}},
	{page: "sys", section: "Controlli", label: "Configurazione in uso", about: "ptscry config", cap: capLocal, output: true, args: []string{"config"}},
	{page: "sys", section: "Controlli", label: "Verifica l'audit", about: "la catena firmata dei registri", cap: capAdmin, output: true, args: []string{"audit-verify"}},
	{page: "sys", section: "Host", label: "Avvia l'host", about: "per le sessioni senza server; resta acceso chiudendo la finestra", cap: capStandby, special: "host-start"},
	{page: "sys", section: "Host", label: "Ferma l'host", about: "tutte le tue sessioni su questo server terminano", cap: capAll, danger: true, args: []string{"stop"}, reload: true},
	{page: "sys", section: "Front-end SSH", label: "Porta e indirizzi", about: "dove il server accetta le connessioni di rete (frontend_listen)", cap: capAdmin, special: "frontend-listen"},
	{page: "sys", section: "Monitor", label: "Sostituisci il monitor", about: "riesegue il binario aggiornato senza chiudere le sessioni", cap: capAdmin, danger: true, args: []string{"admin", "reexec"}},
	{page: "sys", section: "Servizio ptscry-monitor", label: "Stato", about: "systemctl status", cap: capService, output: true, special: "service:status"},
	{page: "sys", section: "Servizio ptscry-monitor", label: "Avvia", about: "avvia il monitor", cap: capService, special: "service:start"},
	{page: "sys", section: "Servizio ptscry-monitor", label: "Rileggi la configurazione", about: "applica /etc/ptscry senza fermare nulla", cap: capService, special: "service:reload"},
	{page: "sys", section: "Servizio ptscry-monitor", label: "Riavvia", about: "chiude tutte le sessioni", cap: capService, danger: true, special: "service:restart"},
	{page: "sys", section: "Servizio ptscry-monitor", label: "Ferma", about: "nessun collegamento finche' non riparte", cap: capService, danger: true, special: "service:stop"},
}

// avail tells whether an action makes sense for the profile.
func (a mgAction) avail(mode string) bool {
	switch a.cap {
	case capAll:
		return mode != ""
	case capLocal:
		return mode == "standalone" || mode == "local" || mode == "remote"
	case capAdmin:
		return mode == "local" || mode == "remote"
	case capService:
		return mode == "local" && runtime.GOOS == "linux"
	case capStandby:
		return mode == "standalone" && runtime.GOOS != "windows"
	}
	return false
}

// ---- what the monitor prints, read back ----

type mgUser struct {
	Name, UID, Note string
	Admin           bool
	Keys            int
}

// parseUsers reads "ptscry admin setup users list": a header line about the
// groups, then USER UID ADMIN KEYS NOTE.
func parseUsers(out string) (info string, users []mgUser) {
	table := false
	var head []string
	for _, l := range strings.Split(cleanOutput(out), "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) >= 4 && f[0] == "USER" && f[1] == "UID":
			table = true
		case !table:
			if t := strings.TrimSpace(l); t != "" {
				head = append(head, t)
			}
		case len(f) >= 4:
			u := mgUser{Name: f[0], UID: f[1], Admin: f[2] == "yes"}
			if n, err := strconv.Atoi(f[3]); err == nil {
				u.Keys = n
			}
			u.Note = strings.Join(f[4:], " ")
			users = append(users, u)
		}
	}
	about := strings.Join(head, " · ")
	for _, r := range [][2]string{{"access_group ", "gruppo di accesso "}, {"(local)", "(locale)"}, {"(directory (FreeIPA/SSSD))", "(da FreeIPA/SSSD)"},
		{", admin_group ", " · amministratori "}, {"; root allowed: true", " · root ammesso"}, {"; root allowed: false", " · root non ammesso"},
		{"admin_root_groups (root's authority on ptscry): ", "con l'autorita' di root: "}} {
		about = strings.ReplaceAll(about, r[0], r[1])
	}
	return about, users
}

type mgKey struct {
	N                          int
	Type, Fingerprint, Comment string
}

var keyLineRe = regexp.MustCompile(`^\s+(\d+)\s+(\S+)\s+(SHA256:\S+)\s*(.*)$`)

// parseKeys reads "ptscry admin setup keys list USER".
func parseKeys(out string) []mgKey {
	var keys []mgKey
	for _, l := range strings.Split(cleanOutput(out), "\n") {
		if m := keyLineRe.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			keys = append(keys, mgKey{N: n, Type: m[2], Fingerprint: m[3], Comment: strings.TrimSpace(m[4])})
		}
	}
	return keys
}

type mgSess struct {
	User, Name, Attached, Created, Cmd string
}

var colsRe = regexp.MustCompile(`\s{2,}`)

// parseAllSessions reads "ptscry admin list" (USER NAME PID ATTACHED CREATED COMMAND).
func parseAllSessions(out string) []mgSess {
	var list []mgSess
	for _, l := range strings.Split(cleanOutput(out), "\n") {
		f := colsRe.Split(strings.TrimSpace(l), -1)
		if len(f) < 5 || f[0] == "USER" {
			continue
		}
		s := mgSess{User: f[0], Name: f[1], Attached: f[3], Created: f[4]}
		if len(f) > 5 {
			s.Cmd = strings.Join(f[5:], "  ")
		}
		list = append(list, s)
	}
	return list
}

// ---- the dialog ----

type manageDialog struct {
	g       *gui
	where   *combo
	modes   map[string]string
	prof    string // the profile of the page shown
	page    string
	pageBtn []widget.Clickable
	close   widget.Clickable
	refresh widget.Clickable
	list    widget.List

	// sessions
	allBtn   [2]widget.Clickable // mine, everybody's
	all      bool
	newSess  widget.Clickable
	newJob   widget.Clickable
	sessRows []mgRowBtns
	allRows  []mgRowBtns
	userRows []mgRowBtns
	keyRows  []mgRowBtns
	addUser  widget.Clickable
	keyUser  *combo
	keyFile  widget.Clickable
	keyPaste widget.Clickable
	keyHome  widget.Clickable
	sysBtn   []widget.Clickable
	wantKeys string // the keys page opens on this user
	keysOf   string // the user whose keys are shown

	mu         sync.Mutex
	busy       string // the action in progress ("" none)
	sess       []sessInfo
	jobs       []jobInfo // finished jobs whose result is still on the server
	st         srvStatus // the state of the server, shown above the pages
	stTip      [3]widget.Clickable
	allSess    []mgSess
	users      []mgUser
	usersAbout string
	keys       []mgKey
	loadErr    map[string]string // per page
	loading    map[string]bool
}

// mgRowBtns: the buttons of one row of a table.
// b[5] is the area of the state indicator (for its tooltip).
type mgRowBtns struct{ b [6]widget.Clickable }

func (g *gui) openManageDialog() {
	d := &manageDialog{g: g, modes: map[string]string{}, pageBtn: make([]widget.Clickable, len(mgPages)), page: "sess",
		where:   newCombo("server o computer su cui agire", "nessun profilo ptscry"),
		keyUser: newCombo("utente", "nessun utente: aggiungilo in Utenti"),
		sysBtn:  make([]widget.Clickable, len(mgActions)),
		loadErr: map[string]string{}, loading: map[string]bool{}}
	d.list.Axis = layout.Vertical
	d.keyUser.onPick = func(it comboItem) { d.loadKeys(it.Value) }
	var items []comboItem
	g.setMu.Lock()
	for _, p := range g.set.Profiles {
		d.modes[p.Name] = p.Mode
		switch p.Mode {
		case "local": // not "senza server": there is nothing to manage there
			l, det := builtinLabel(p)
			items = append(items, comboItem{Label: l, Detail: "questo computer · " + det, Value: p.Name})
		case "remote":
			det := p.Target
			if p.Group != "" {
				det = p.Group + " · " + det
			}
			items = append(items, comboItem{Label: p.Name, Detail: det, Value: p.Name})
		}
	}
	cur := g.set.Default
	g.setMu.Unlock()
	d.where.SetItems(items)
	if t := g.curTab(); t != nil && !g.home {
		cur = t.profile
	}
	if r, ok := g.selectedRow(); ok && (g.kbdSide || g.home) && (r.kind == nodeServer || r.kind == nodeSession) {
		cur = r.profile // working in the side bar: what is selected there
	}
	if !d.where.Choose(cur) && len(items) > 0 {
		d.where.Choose(items[0].Value)
	}
	g.setDialog(d)
}

func (d *manageDialog) Cancel() {}

func (d *manageDialog) dialogWidth() int { return 820 }

// profile is the chosen server ("" when the field holds something else).
func (d *manageDialog) profile() string {
	if it, ok := d.where.Chosen(); ok {
		return it.Value
	}
	return ""
}

func (d *manageDialog) whereLabel() string {
	if it, ok := d.where.Chosen(); ok {
		return it.Label
	}
	return d.prof
}

// load runs a reading in the background, for the page shown.
func (d *manageDialog) load(page string, f func(prof string) error) {
	prof := d.prof
	d.mu.Lock()
	if d.loading[page] {
		d.mu.Unlock()
		return
	}
	d.loading[page] = true
	d.mu.Unlock()
	go func() {
		err := f(prof)
		d.mu.Lock()
		d.loading[page] = false
		if d.prof == prof {
			d.loadErr[page] = ""
			if err != nil {
				d.loadErr[page] = err.Error()
			}
		}
		d.mu.Unlock()
		d.g.invalidate()
	}()
}

func (d *manageDialog) loadSessions() {
	d.mu.Lock()
	d.st.checking = true
	d.mu.Unlock()
	d.load("sess", func(prof string) error {
		h := d.g.hubFor(prof)
		list, jobs, err := h.listing(true)
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		sort.Slice(jobs, func(i, j int) bool { return jobs[i].Name < jobs[j].Name })
		st := probeServer(h, err, len(list), len(jobs))
		d.mu.Lock()
		if d.prof == prof {
			d.sess, d.jobs, d.st = list, jobs, st
		}
		d.mu.Unlock()
		return err
	})
}

// ---- the state of the server ----

const (
	stUnknown = iota // not checked yet
	stOK             // active
	stOff            // not running
	stErr            // error
)

// srvState is one indicator: what it is about, its state, a short text and
// the details (tooltip).
type srvState struct {
	what, short, detail string
	state               int
}

type srvStatus struct {
	items    []srvState
	at       time.Time
	checking bool
}

// overall: the worst of the indicators.
func (st srvStatus) overall() int {
	o := stUnknown
	for _, it := range st.items {
		switch {
		case it.state == stErr:
			return stErr
		case it.state == stOff:
			o = stOff
		case it.state == stOK && o == stUnknown:
			o = stOK
		}
	}
	return o
}

func stateColor(s int) color.NRGBA {
	switch s {
	case stOK:
		return theme.ok
	case stOff:
		return theme.disabled
	case stErr:
		return theme.warn
	}
	return theme.busy
}

// notRunning: the error says the monitor is not there (not a refusal or a fault).
func notRunning(msg string) bool {
	m := strings.ToLower(msg)
	for _, k := range []string{"not running", "cannot reach the ptscry monitor", "connection refused", "no such file or directory",
		"rifiutato la connessione", "no route to host", "network is unreachable", "host is down"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

// probeServer turns the reading of the sessions (and, for this computer, the
// monitor's socket and the systemd service) into indicators.
func probeServer(h *hub, listErr error, nSess, nJobs int) srvStatus {
	st := srvStatus{at: time.Now()}
	what := fmt.Sprintf("%d sessioni, %d job terminati", nSess, nJobs)
	conn := srvState{what: "Server"}
	switch {
	case listErr == nil:
		conn.state, conn.short = stOK, "attivo"
		conn.detail = "Il server risponde: " + what + "."
	case notRunning(listErr.Error()):
		conn.state, conn.short = stOff, "inattivo"
		if h.p.Mode == "remote" {
			conn.short = "non raggiungibile"
		}
		conn.detail = "Il server non risponde: " + listErr.Error()
	default:
		conn.state, conn.short = stErr, "errore"
		conn.detail = "Il server ha risposto con un errore: " + listErr.Error()
	}
	if h.p.Mode != "local" {
		if h.p.Mode == "remote" {
			conn.detail += "\nCollegamento: " + h.p.Target
		}
		st.items = []srvState{conn}
		return st
	}
	// this computer: the monitor (its socket, as this user), the front-end
	// the profile goes through, the systemd service
	mon := srvState{what: "Monitor"}
	if bin, err := ptscryBinary(profile{}); err != nil { // the ptscry installed here, not the address
		mon.state, mon.short, mon.detail = stErr, "errore", "Programma ptscry non trovato: "+err.Error()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		cmd := exec.CommandContext(ctx, bin, "list", "-j")
		cmd.Env = cmdEnv()
		out, err := cmd.CombinedOutput()
		cancel()
		msg := strings.TrimSpace(strings.TrimPrefix(cleanOutput(string(out)), "ptscry: "))
		switch {
		case err == nil:
			mon.state, mon.short, mon.detail = stOK, "attivo", "Il monitor di questo computer risponde (socket locale)."
		case notRunning(msg):
			mon.state, mon.short, mon.detail = stOff, "inattivo", "Il monitor non e' in esecuzione: "+cleanLine(msg, 300)
		default:
			mon.state, mon.short, mon.detail = stErr, "errore", "Il monitor ha risposto con un errore: "+cleanLine(msg, 300)
		}
	}
	fe := conn
	fe.what = "Front-end"
	if conn.state == stOK {
		fe.detail = "Il front-end SSH (" + h.p.Target + ") risponde: " + what + "."
	} else if mon.state == stOK && conn.state == stOff {
		// the monitor runs but the front-end is not there: off, not an error of the monitor
		fe.detail = "Il front-end SSH (" + h.p.Target + ") non risponde (frontend = no, o porta diversa?): " + listErr.Error()
	}
	st.items = []srvState{mon, fe}
	if runtime.GOOS == "linux" {
		svc := srvState{what: "Servizio"}
		out, _ := exec.Command("systemctl", "is-active", "ptscry-monitor").Output()
		state := strings.TrimSpace(string(out))
		switch state {
		case "active":
			svc.state, svc.short = stOK, "attivo"
		case "inactive", "":
			svc.state, svc.short = stOff, "inattivo"
			if state == "" {
				svc.short = "sconosciuto"
			}
		case "activating", "deactivating", "reloading":
			svc.state, svc.short = stUnknown, state
		default: // failed
			svc.state, svc.short = stErr, state
		}
		svc.detail = "Servizio systemd ptscry-monitor: " + map[bool]string{true: state, false: "stato non disponibile"}[state != ""] +
			". Avvio, arresto e stato completo: pagina Sistema."
		if state == "" || mon.state == stOK && svc.state == stOff {
			svc.state = stUnknown // started by hand, or no systemd: not an error
		}
		st.items = append(st.items, svc)
	}
	return st
}

// dot draws a status indicator: a filled circle (hollow for "unknown").
func dot(gtx layout.Context, c color.NRGBA, sizeDp unit.Dp) layout.Dimensions {
	sz := gtx.Dp(sizeDp)
	r := image.Rectangle{Max: image.Pt(sz, sz)}
	paint.FillShape(gtx.Ops, c, clip.Ellipse(r).Op(gtx.Ops))
	return layout.Dimensions{Size: r.Max}
}

// statusBar: the indicators of the server, each with its tooltip.
func (d *manageDialog) statusBar(gtx layout.Context, g *gui) layout.Dimensions {
	d.mu.Lock()
	st := d.st
	d.mu.Unlock()
	var ch []layout.FlexChild
	if len(st.items) == 0 {
		ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dot(gtx, theme.busy, 11) }),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(small(g, "verifica dello stato in corso...")))
		}))
	}
	for i, it := range st.items {
		if i >= len(d.stTip) {
			break
		}
		i, it := i, it
		if i > 0 {
			ch = append(ch, layout.Rigid(layout.Spacer{Width: 18}.Layout))
		}
		ch = append(ch, layout.Rigid(g.tipped(&d.stTip[i], it.detail, func(gtx layout.Context) layout.Dimensions {
			return d.stTip[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dot(gtx, stateColor(it.state), 11) }),
					layout.Rigid(layout.Spacer{Width: 6}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(g.th, 13, it.what+": "+it.short)
						l.Color = theme.fg
						l.Font.Weight = font.SemiBold
						return l.Layout(gtx)
					}))
			})
		})))
	}
	when := ""
	switch {
	case st.checking:
		when = "verifica in corso..."
	case !st.at.IsZero():
		when = "verificato alle " + st.at.Format("15:04:05") + " (ogni 15 s)"
	}
	ch = append(ch, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx, layout.Rigid(small(g, when)))
	}))
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			c := theme.input
			paint.FillShape(gtx.Ops, c, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(5)).Op(gtx.Ops))
			// a band of the overall colour on the left
			paint.FillShape(gtx.Ops, stateColor(st.overall()), clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Dp(4), gtx.Constraints.Min.Y)}, gtx.Dp(2)).Op(gtx.Ops))
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Left: 14, Right: 10, Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		})
}

func (d *manageDialog) loadAll() {
	d.load("all", func(prof string) error {
		out, err := d.g.hubFor(prof).execCmd([]string{"admin", "list"}, 30*time.Second)
		if err != nil {
			return cmdError(out, err)
		}
		list := parseAllSessions(out)
		d.mu.Lock()
		if d.prof == prof {
			d.allSess = list
		}
		d.mu.Unlock()
		return nil
	})
}

func (d *manageDialog) loadUsers() {
	d.load("users", func(prof string) error {
		out, err := d.g.hubFor(prof).execCmd([]string{"admin", "setup", "users", "list"}, 30*time.Second)
		if err != nil {
			return cmdError(out, err)
		}
		about, users := parseUsers(out)
		d.mu.Lock()
		if d.prof == prof {
			d.users, d.usersAbout = users, about
		}
		d.mu.Unlock()
		items := make([]comboItem, 0, len(users))
		for _, u := range users {
			det := fmt.Sprintf("%d chiavi", u.Keys)
			if u.Admin {
				det = "amministratore · " + det
			}
			items = append(items, comboItem{Label: u.Name, Detail: det, Value: u.Name})
		}
		d.g.runOnUI(func() {
			cur := d.keyUser.Value()
			d.keyUser.SetItems(items)
			if cur != "" {
				d.keyUser.Choose(cur)
			}
		})
		return nil
	})
}

func (d *manageDialog) loadKeys(user string) {
	d.keysOf = user
	d.mu.Lock()
	d.keys = nil
	d.mu.Unlock()
	if user == "" {
		return
	}
	d.load("keys", func(prof string) error {
		out, err := d.g.hubFor(prof).execCmd([]string{"admin", "setup", "keys", "list", user}, 30*time.Second)
		if err != nil {
			return cmdError(out, err)
		}
		keys := parseKeys(out)
		d.mu.Lock()
		if d.prof == prof && d.keysOf == user {
			d.keys = keys
		}
		d.mu.Unlock()
		return nil
	})
}

// reloadPage reads again what the page shows.
func (d *manageDialog) reloadPage() {
	switch d.page {
	case "sess":
		if d.all {
			d.loadAll()
		} else {
			d.loadSessions()
		}
	case "users":
		d.loadUsers()
	case "keys":
		if d.keyUser.Value() != "" {
			d.loadKeys(d.keyUser.Value())
		}
		d.loadUsers()
	}
	if d.page != "sess" || d.all {
		d.loadSessions() // the state of the server, whatever the page shows
	}
}

// cmdError is the error of a command with what it printed (its own message
// is clearer than "exit status 1").
func cmdError(out string, err error) error {
	if t := strings.TrimSpace(cleanOutput(out)); t != "" {
		return errors.New(t)
	}
	return err
}

// mgRun is one action to run.
type mgRun struct {
	label   string   // what it is, for the notice and the windows
	args    []string // ptscry arguments
	stdin   string
	after   func() // on the UI, after a success
	special string
	output  bool // show what it printed in a window
	reload  bool
}

// run executes the action in the background: an error opens a window with
// the message; a success is a notice (or a window with the output).
func (d *manageDialog) run(r mgRun) {
	prof := d.prof
	if prof == "" {
		return
	}
	d.mu.Lock()
	if d.busy != "" {
		d.mu.Unlock()
		d.g.flash("attendi: %s e' ancora in corso", d.busy)
		return
	}
	d.busy = r.label
	d.mu.Unlock()
	d.g.invalidate()
	h := d.g.hubFor(prof)
	where := d.whereLabel()
	go func() {
		var out string
		var err error
		cmdline := "ptscry " + strings.Join(r.args, " ")
		switch {
		case r.special == "host-start":
			cmdline = "ptscry host"
			if err = startHost(h); err == nil {
				out = "host avviato"
			}
		case strings.HasPrefix(r.special, "service:"):
			verb := strings.TrimPrefix(r.special, "service:")
			cmdline = "systemctl " + verb + " ptscry-monitor"
			out, err = runService(verb)
		default:
			out, err = h.execCmdIn(r.args, 90*time.Second, r.stdin)
		}
		out = strings.TrimRight(cleanOutput(out), "\n")
		d.mu.Lock()
		d.busy = ""
		d.mu.Unlock()
		d.g.runOnUI(func() {
			switch {
			case err != nil:
				d.g.logAct(true, "Gestione ptscry, %s: %s: %v", where, r.label, err)
				// what the command said is the message; "exit status 1" adds nothing
				msg := strings.TrimSpace(strings.ReplaceAll("\n"+out, "\nptscry: ", "\n"))
				var ee *exec.ExitError
				if msg == "" {
					msg = err.Error()
				} else if !errors.As(err, &ee) && !strings.HasPrefix(err.Error(), "uscita ") && !strings.Contains(msg, err.Error()) {
					msg += "\n\n(" + err.Error() + ")"
				}
				d.g.showMessage(r.label+": non riuscito", msg, "$ "+cmdline+"  ·  "+where, true)
			case r.output:
				d.g.showMessage(r.label, out, "$ "+cmdline+"  ·  "+where, false)
			default:
				d.g.flashInfo("%s (%s): fatto", r.label, where)
			}
			if err == nil && r.after != nil {
				r.after()
			}
			if r.reload {
				d.reloadPage()
				d.g.refreshTree()
			}
		})
	}()
}

// ask runs r after a confirmation (dangerous actions).
func (d *manageDialog) ask(what string, r mgRun) {
	ok := r.label
	if f := strings.Fields(ok); len(f) > 0 {
		ok = f[0] // the verb: "Termina", "Rimuovi"...
	}
	d.g.stackDialog(&confirmDialog{head: "Confermi?", text: what + "\n\nDove: " + d.whereLabel() + ".", okLabel: ok, danger: true, do: func() { d.run(r) }})
}

func (d *manageDialog) Layout(gtx layout.Context, g *gui) layout.Dimensions {
	if d.close.Clicked(gtx) {
		g.closeDialog()
		return layout.Dimensions{}
	}
	prof := d.profile()
	mode := d.modes[prof]
	if prof != d.prof {
		// another server: its pages and what they show
		d.mu.Lock()
		d.prof, d.sess, d.allSess, d.users, d.keys, d.jobs, d.st = prof, nil, nil, nil, nil, nil, srvStatus{}
		d.loadErr = map[string]string{}
		d.mu.Unlock()
		d.keysOf = ""
		d.keyUser.SetItems(nil)
		d.keyUser.Clear()
		if !pageAvail(d.page, mode) {
			d.page = "sess"
		}
		if mode != "local" && mode != "remote" {
			d.all = false
		}
		if prof != "" {
			d.reloadPage()
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	for i, pg := range mgPages {
		if d.pageBtn[i].Clicked(gtx) && pageAvail(pg.key, mode) && d.page != pg.key {
			d.page = pg.key
			if pg.key == "keys" && d.wantKeys == "" && d.keyUser.Value() == "" {
				d.mu.Lock()
				if len(d.users) > 0 {
					d.wantKeys = d.users[0].Name
				}
				d.mu.Unlock()
			}
			d.reloadPage()
		}
	}
	if d.wantKeys != "" {
		u := d.wantKeys
		d.wantKeys = ""
		d.page = "keys"
		if !d.keyUser.Choose(u) {
			d.keyUser.ed.SetText(u)
		}
		d.loadKeys(u)
		d.loadUsers()
	}
	if d.refresh.Clicked(gtx) && prof != "" {
		d.reloadPage()
	}
	// the state of the server is checked again every 15 seconds while the window is open
	if prof != "" {
		d.mu.Lock()
		at, checking := d.st.at, d.st.checking || d.loading["sess"]
		d.mu.Unlock()
		if !checking && !at.IsZero() && time.Since(at) >= 15*time.Second {
			d.loadSessions()
		} else if !at.IsZero() {
			gtx.Execute(op.InvalidateCmd{At: at.Add(15 * time.Second)})
		}
	}
	d.mu.Lock()
	busy := d.busy
	d.mu.Unlock()

	kids := []layout.FlexChild{
		g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(g.title("Gestione ptscry")),
				layout.Rigid(layout.Spacer{Width: 16}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return d.where.Layout(gtx, g) }),
			)
		}),
		g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			var ch []layout.FlexChild
			for i, pg := range mgPages {
				i, pg := i, pg
				if !pageAvail(pg.key, mode) {
					continue // not for this server: not shown
				}
				if len(ch) > 0 {
					ch = append(ch, layout.Rigid(layout.Spacer{Width: 4}.Layout))
				}
				ch = append(ch, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					dims := g.segButton(gtx, &d.pageBtn[i], pg.label, d.page == pg.key, true)
					g.tipOn(&d.pageBtn[i], pg.about)
					return dims
				}))
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, ch...)
		}),
	}
	if prof == "" {
		kids = append(kids, g.row(gtx, small(g, "Scegli in alto un server ptscry o questo computer.")))
	} else {
		kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions { return d.statusBar(gtx, g) }))
		for _, pg := range mgPages {
			if pg.key == d.page {
				kids = append(kids, g.row(gtx, small(g, pg.about)))
			}
		}
		switch d.page {
		case "sess":
			kids = append(kids, d.sessionsPage(gtx, g, mode)...)
		case "users":
			kids = append(kids, d.usersPage(gtx, g, mode)...)
		case "keys":
			kids = append(kids, d.keysPage(gtx, g)...)
		case "sys":
			kids = append(kids, d.systemPage(gtx, g, mode)...)
		}
	}
	status := ""
	if busy != "" {
		status = busy + ": in corso..."
	}
	kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if d.page != "sess" || prof == "" {
					return layout.Dimensions{}
				}
				return layout.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return stateLegend(gtx, g) })
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				dims := small(g, status)(gtx)
				dims.Size.X = gtx.Constraints.Max.X // Chiudi stays on the right
				return dims
			}),
			layout.Rigid(g.smallTip(&d.close, "Chiudi", "Chiude Gestione ptscry; le operazioni in corso continuano", theme.accent)),
		)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

// ---- tables ----

// mgCol is a column: its title and its share of the width (0 = the buttons).
type mgCol struct {
	title string
	w     float32
}

// toolbar: the buttons above a table, and "Aggiorna" on the right.
func (d *manageDialog) toolbar(gtx layout.Context, g *gui, btns ...layout.Widget) layout.FlexChild {
	return g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		var ch []layout.FlexChild
		for _, b := range btns {
			ch = append(ch, layout.Rigid(b), layout.Rigid(layout.Spacer{Width: 6}.Layout))
		}
		ch = append(ch, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Min} }),
			layout.Rigid(g.smallTip(&d.refresh, "Aggiorna", "Rilegge l'elenco e lo stato del server", theme.input)))
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, ch...)
	})
}

// table draws the header and n rows; cells(i) gives the texts of row i,
// buttons(i) its buttons (on the right). empty is shown when there are none.
func (d *manageDialog) table(gtx layout.Context, g *gui, cols []mgCol, btnW int, n int, page, empty string,
	cells func(i int) []string, buttons func(i int) []layout.Widget) layout.FlexChild {
	return d.tableDots(gtx, g, cols, btnW, n, page, empty, cells, buttons, nil)
}

// mgDot is the state indicator at the start of a row: colour, tooltip, hover area.
type mgDot struct {
	c   color.NRGBA
	tip string
	at  *widget.Clickable
}

// tableDots is table with a state indicator on every row (dots non nil).
func (d *manageDialog) tableDots(gtx layout.Context, g *gui, cols []mgCol, btnW int, n int, page, empty string,
	cells func(i int) []string, buttons func(i int) []layout.Widget, dots func(i int) mgDot) layout.FlexChild {
	d.mu.Lock()
	errText, loading := d.loadErr[page], d.loading[page]
	d.mu.Unlock()
	return g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		h := gtx.Dp(300)
		gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
		paint.FillShape(gtx.Ops, theme.input, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(4)).Op(gtx.Ops))
		line := func(gtx layout.Context, texts []string, head bool, btns []layout.Widget, dt *mgDot) layout.Dimensions {
			var ch []layout.FlexChild
			if dots != nil {
				// the indicator column, the same width in the header
				ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := gtx.Dp(20)
					if dt == nil {
						return layout.Dimensions{Size: image.Pt(w, 1)}
					}
					dims := dt.at.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return dot(gtx, dt.c, 11) })
					})
					g.tipOn(dt.at, dt.tip)
					return layout.Dimensions{Size: image.Pt(max(w, dims.Size.X), dims.Size.Y)}
				}))
			}
			for j, c := range cols {
				t := ""
				if j < len(texts) {
					t = texts[j]
				}
				t, j := t, j
				ch = append(ch, layout.Flexed(c.w, func(gtx layout.Context) layout.Dimensions {
					l := material.Label(g.th, 13, t)
					l.MaxLines = 1
					l.Color = theme.fg
					if head {
						l.Color, l.TextSize = theme.chromeText, 12
						l.Font.Weight = font.Bold
					} else if j == 0 {
						l.Font.Weight = font.SemiBold
					}
					return layout.Inset{Right: 8}.Layout(gtx, l.Layout)
				}))
			}
			// the buttons in a column of their own, the same width in every row
			// and in the header, so that the columns line up
			ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Dp(unit.Dp(btnW))
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
				var bc []layout.FlexChild
				for k, b := range btns {
					if k > 0 {
						bc = append(bc, layout.Rigid(layout.Spacer{Width: 4}.Layout))
					}
					bc = append(bc, layout.Rigid(b))
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceStart}.Layout(gtx, bc...)
			}))
			return layout.Inset{Left: 10, Right: 8, Top: 4, Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, ch...)
			})
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var heads []string
				for _, c := range cols {
					heads = append(heads, c.title)
				}
				dims := line(gtx, heads, true, nil, nil)
				paint.FillShape(gtx.Ops, theme.line, clip.Rect{Min: image.Pt(0, dims.Size.Y-gtx.Dp(1)), Max: dims.Size}.Op())
				return dims
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				msg := ""
				switch {
				case n == 0 && loading:
					msg = "lettura in corso..."
				case n == 0 && errText != "":
					msg = "Non letto: " + errText
				case n == 0:
					msg = empty
				}
				if msg != "" {
					return layout.UniformInset(12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						l := material.Label(g.th, 13, msg)
						l.Color = theme.chromeText
						if errText != "" && !loading {
							l.Color = theme.warn
						}
						return l.Layout(gtx)
					})
				}
				return material.List(g.th, &d.list).Layout(gtx, n, func(gtx layout.Context, i int) layout.Dimensions {
					var dt *mgDot
					if dots != nil {
						x := dots(i)
						dt = &x
					}
					return line(gtx, cells(i), false, buttons(i), dt)
				})
			}),
		)
	})
}

func rowsFor(rows *[]mgRowBtns, n int) {
	if len(*rows) < n {
		*rows = append(*rows, make([]mgRowBtns, n-len(*rows))...)
	}
}

// ---- sessions ----

func (d *manageDialog) sessionsPage(gtx layout.Context, g *gui, mode string) []layout.FlexChild {
	withAll := mode == "local" || mode == "remote" // a monitor: its administrators see everyone's sessions
	if withAll {
		for i := range d.allBtn {
			if d.allBtn[i].Clicked(gtx) && d.all != (i == 1) {
				d.all = i == 1
				d.reloadPage()
			}
		}
	} else {
		d.all = false
	}
	if d.newSess.Clicked(gtx) {
		g.stackDialog(newForm("Nuova sessione", "Una sessione staccata sul server scelto: la apri con Apri nell'elenco, o subito con la casella qui sotto.", "Crea", false,
			[]formField{{label: "Nome", hint: "es. lavoro", value: g.freeSessionName(), check: checkName}, {label: "Comando (facoltativo; vuoto = la shell)", hint: "es. htop"}},
			[]string{"Aprila subito in una scheda"}, func(v []string, c []bool) {
				r := mgRun{label: "Nuova sessione " + v[0], args: append([]string{"new", "-d", "-n", v[0]}, strings.Fields(v[1])...), reload: true}
				if len(c) > 0 && c[0] {
					prof, name := d.prof, v[0]
					r.after = func() { g.openSession(prof, name, false) }
				}
				d.run(r)
			}))
	}
	if d.newJob.Clicked(gtx) {
		g.stackDialog(newForm("Esegui un job", "Il comando gira in una sessione staccata; il risultato resta finche' non lo leggi (Risultato).", "Esegui", false,
			[]formField{{label: "Nome", hint: "es. backup", value: g.freeSessionName(), check: checkName}, {label: "Comando", hint: "es. make -j8 all", check: checkCmd}},
			nil, func(v []string, _ []bool) {
				d.run(mgRun{label: "Job " + v[0], args: append([]string{"run", "-d", "-n", v[0]}, strings.Fields(v[1])...), reload: true})
			}))
	}
	var kids []layout.FlexChild
	btns := []layout.Widget{g.smallTip(&d.newSess, "+ Nuova sessione", "Crea una sessione staccata (shell o comando) su questo server", theme.accent),
		g.smallTip(&d.newJob, "Esegui un job", "Esegue un comando in una sessione staccata; il risultato resta finche' non lo leggi", theme.input)}
	if withAll {
		btns = append(btns, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = gtx.Dp(260)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					dims := g.segButton(gtx, &d.allBtn[0], "Le mie", !d.all, true)
					g.tipOn(&d.allBtn[0], "Le sessioni e i job dell'utente con cui sei collegato")
					return dims
				}),
				layout.Rigid(layout.Spacer{Width: 3}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					dims := g.segButton(gtx, &d.allBtn[1], "Di tutti", d.all, true)
					g.tipOn(&d.allBtn[1], "Le sessioni di tutti gli utenti (root, admin_root_groups o admin_group; ptscry admin list)")
					return dims
				}),
			)
		})
	}
	kids = append(kids, d.toolbar(gtx, g, btns...))
	if d.all {
		return append(kids, d.allSessionsTable(gtx, g))
	}
	d.mu.Lock()
	list := append([]sessInfo(nil), d.sess...)
	jobs := append([]jobInfo(nil), d.jobs...)
	d.mu.Unlock()
	n := len(list) + len(jobs)
	rowsFor(&d.sessRows, n)
	for i, s := range list {
		rb := &d.sessRows[i]
		name := s.Name
		if rb.b[0].Clicked(gtx) {
			d.run(mgRun{label: "Stato di " + name, args: []string{"status", name}, output: true})
		}
		if rb.b[1].Clicked(gtx) {
			d.run(mgRun{label: "Risultato di " + name, args: []string{"wait", name}, output: true})
		}
		if rb.b[2].Clicked(gtx) {
			if s.Frozen {
				d.run(mgRun{label: "Scongela " + name, args: []string{"thaw", name}, reload: true})
			} else {
				d.run(mgRun{label: "Congela " + name, args: []string{"freeze", name}, reload: true})
			}
		}
		if rb.b[3].Clicked(gtx) {
			d.ask("Terminare la sessione "+name+"? I suoi programmi ricevono l'hangup.", mgRun{label: "Termina " + name, args: []string{"kill", name}, reload: true})
		}
		if rb.b[4].Clicked(gtx) {
			g.openSession(d.prof, name, false) // closes this window: the session is in its tab
		}
	}
	for k, j := range jobs {
		rb := &d.sessRows[len(list)+k]
		name := j.Name
		if rb.b[1].Clicked(gtx) {
			d.run(mgRun{label: "Risultato di " + name, args: []string{"wait", name}, output: true, reload: true})
		}
		if rb.b[3].Clicked(gtx) {
			d.ask("Scartare il risultato del job "+name+"?", mgRun{label: "Scarta " + name, args: []string{"kill", name}, reload: true})
		}
	}
	kids = append(kids, d.tableDots(gtx, g, []mgCol{{"Sessione", 0.28}, {"Stato", 0.26}, {"Cartella / comando", 0.46}}, 350, n, "sess",
		"Nessuna sessione: creane una con + Nuova sessione.",
		func(i int) []string {
			if i >= len(list) {
				j := jobs[i-len(list)]
				st := "finito (0)"
				if j.ExitCode != 0 {
					st = fmt.Sprintf("errore (%d)", j.ExitCode)
				}
				return []string{j.Name, st, j.Cmd}
			}
			s := list[i]
			return []string{s.Name, sessStateText(s), s.Cwd}
		},
		func(i int) []layout.Widget {
			rb := &d.sessRows[i]
			if i >= len(list) {
				return []layout.Widget{
					g.smallTip(&rb.b[1], "Risultato", "Mostra l'uscita e il codice del job e lo toglie dal server (ptscry wait)", theme.chrome),
					g.smallTip(&rb.b[3], "Scarta", "Elimina il risultato del job senza leggerlo (ptscry kill)", theme.warn),
				}
			}
			frz, frzTip := "Congela", "Ferma i processi della sessione (SIGSTOP); si riprendono con Scongela"
			if list[i].Frozen {
				frz, frzTip = "Scongela", "Riprende i processi della sessione congelata (SIGCONT)"
			}
			return []layout.Widget{
				g.smallTip(&rb.b[4], "Apri", "Apre la sessione in una scheda e chiude questa finestra", theme.accent),
				g.smallTip(&rb.b[0], "Stato", "In esecuzione o terminata, con il processo (ptscry status)", theme.chrome),
				g.smallTip(&rb.b[1], "Risultato", "Aspetta la fine del comando e ne mostra il codice di uscita (ptscry wait)", theme.chrome),
				g.smallTip(&rb.b[2], frz, frzTip, theme.chrome),
				g.smallTip(&rb.b[3], "Termina", "Chiude la sessione: i suoi programmi ricevono l'hangup (ptscry kill)", theme.warn),
			}
		},
		func(i int) mgDot {
			rb := &d.sessRows[i]
			if i >= len(list) {
				j := jobs[i-len(list)]
				if j.ExitCode != 0 {
					return mgDot{theme.warn, fmt.Sprintf("Errore: il job e' terminato con il codice %d (%s)", j.ExitCode, reasonText(j.Reason)), &rb.b[5]}
				}
				return mgDot{theme.disabled, "Terminato correttamente (codice 0): il risultato aspetta di essere letto", &rb.b[5]}
			}
			c, tip := sessStateDot(list[i])
			return mgDot{c, tip, &rb.b[5]}
		}))
	return kids
}

// reasonText: why a job ended, in words.
func reasonText(r string) string {
	switch r {
	case "exited", "":
		return "il comando e' uscito"
	case "killed":
		return "terminato da un comando"
	}
	return r
}

// sessStateText and sessStateDot: the state of a session in words and as an indicator.
func sessStateText(s sessInfo) string {
	switch {
	case s.Frozen:
		return "congelata"
	case s.Attached > 0:
		return fmt.Sprintf("in uso (%d)", s.Attached)
	}
	return "staccata"
}

func sessStateDot(s sessInfo) (color.NRGBA, string) {
	idle := ""
	if !s.Last.IsZero() {
		idle = "; ultima attivita' " + s.Last.Local().Format("02/01 15:04")
	}
	switch {
	case s.Frozen:
		return theme.busy, "Congelata: i processi sono fermi (Scongela per riprenderli)" + idle
	case s.Attached > 0:
		return theme.ok, fmt.Sprintf("In uso: %d client collegati", s.Attached) + idle
	}
	return theme.accent, "Attiva e staccata: gira senza client collegati" + idle
}

// stateLegend explains the colours of the indicators.
func stateLegend(gtx layout.Context, g *gui) layout.Dimensions {
	items := []struct {
		c color.NRGBA
		t string
	}{{theme.ok, "in uso"}, {theme.accent, "staccata"}, {theme.busy, "congelata"}, {theme.disabled, "terminata"}, {theme.warn, "errore"}}
	var ch []layout.FlexChild
	for _, it := range items {
		it := it
		ch = append(ch,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dot(gtx, it.c, 9) }),
			layout.Rigid(layout.Spacer{Width: 4}.Layout),
			layout.Rigid(small(g, it.t)),
			layout.Rigid(layout.Spacer{Width: 14}.Layout))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, ch...)
}

func (d *manageDialog) allSessionsTable(gtx layout.Context, g *gui) layout.FlexChild {
	d.mu.Lock()
	list := append([]mgSess(nil), d.allSess...)
	d.mu.Unlock()
	rowsFor(&d.allRows, len(list))
	for i, s := range list {
		rb := &d.allRows[i]
		s := s
		if rb.b[0].Clicked(gtx) {
			d.ask("Terminare la sessione "+s.Name+" di "+s.User+"?", mgRun{label: "Termina " + s.User + "/" + s.Name, args: []string{"admin", "kill", s.User, s.Name}, reload: true})
		}
		if rb.b[1].Clicked(gtx) {
			d.ask("Fermare l'host di "+s.User+"? Tutte le sue sessioni terminano.", mgRun{label: "Ferma l'host di " + s.User, args: []string{"admin", "stop", s.User}, reload: true})
		}
	}
	return d.tableDots(gtx, g, []mgCol{{"Utente", 0.17}, {"Sessione", 0.20}, {"Collegati", 0.11}, {"Creata", 0.22}, {"Comando", 0.30}}, 170, len(list), "all",
		"Nessuna sessione aperta su questo server.",
		func(i int) []string {
			s := list[i]
			return []string{s.User, s.Name, s.Attached, s.Created, s.Cmd}
		},
		func(i int) []layout.Widget {
			rb := &d.allRows[i]
			return []layout.Widget{
				g.smallTip(&rb.b[0], "Termina", "Chiude questa sessione dell'utente (ptscry admin kill)", theme.warn),
				g.smallTip(&rb.b[1], "Ferma l'host", "Ferma l'host dell'utente: tutte le sue sessioni terminano (ptscry admin stop)", theme.warn)}
		},
		func(i int) mgDot {
			rb := &d.allRows[i]
			if n, _ := strconv.Atoi(list[i].Attached); n > 0 {
				return mgDot{theme.ok, fmt.Sprintf("In uso: %d client collegati", n), &rb.b[5]}
			}
			return mgDot{theme.accent, "Attiva e staccata: nessun client collegato", &rb.b[5]}
		})
}

// ---- users ----

func (d *manageDialog) usersPage(gtx layout.Context, g *gui, mode string) []layout.FlexChild {
	totp := mode == "local" // the TOTP secrets are written by root on that computer: not over ssh
	if d.addUser.Clicked(gtx) {
		g.stackDialog(newForm("Aggiungi un utente", "L'account deve esistere sul sistema (o in FreeIPA): entra nel gruppo di accesso di ptscry.", "Aggiungi", false,
			[]formField{{label: "Utente", hint: "nome dell'account", check: checkName}},
			[]string{"anche amministratore di ptscry (solo root o admin_root_groups)"},
			func(v []string, c []bool) {
				args := []string{"admin", "setup", "users", "add"}
				if c[0] {
					args = append(args, "-admin")
				}
				d.run(mgRun{label: "Aggiungi " + v[0], args: append(args, v[0]), reload: true})
			}))
	}
	d.mu.Lock()
	list := append([]mgUser(nil), d.users...)
	about := d.usersAbout
	d.mu.Unlock()
	rowsFor(&d.userRows, len(list))
	for i, u := range list {
		rb := &d.userRows[i]
		name := u.Name
		if rb.b[0].Clicked(gtx) {
			d.wantKeys = name
		}
		if rb.b[1].Clicked(gtx) {
			if u.Admin {
				d.ask(name+" non sara' piu' amministratore di ptscry (resta utente).", mgRun{label: "Togli amministratore a " + name, args: []string{"admin", "setup", "users", "remove", "-admin", name}, reload: true})
			} else {
				d.run(mgRun{label: "Rendi amministratore " + name, args: []string{"admin", "setup", "users", "add", "-admin", name}, reload: true})
			}
		}
		if rb.b[2].Clicked(gtx) && totp {
			d.ask("Nuovo segreto TOTP per "+name+": quello di prima non vale piu'.", mgRun{label: "TOTP di " + name, args: []string{"totp-init", name}, output: true})
		}
		if rb.b[3].Clicked(gtx) {
			d.run(mgRun{label: "Verifica di " + name, args: []string{"check", "-u", name}, output: true})
		}
		if rb.b[4].Clicked(gtx) {
			d.ask(name+" non potra' piu' usare ptscry; le sue sessioni si chiudono al prossimo controllo.", mgRun{label: "Togli " + name, args: []string{"admin", "setup", "users", "remove", name}, reload: true})
		}
	}
	kids := []layout.FlexChild{d.toolbar(gtx, g, g.smallTip(&d.addUser, "+ Aggiungi utente", "Mette un account esistente nel gruppo di accesso di ptscry (ptscry admin setup users add)", theme.accent))}
	if about != "" {
		kids = append(kids, g.row(gtx, small(g, about)))
	}
	kids = append(kids, d.table(gtx, g, []mgCol{{"Utente", 0.30}, {"Ruolo", 0.28}, {"Chiavi", 0.12}, {"Note", 0.30}}, 300, len(list), "users",
		"Nessun utente: aggiungine uno con + Aggiungi utente.",
		func(i int) []string {
			u := list[i]
			role := "utente"
			if u.Admin {
				role = "amministratore"
			}
			return []string{u.Name, role, strconv.Itoa(u.Keys), u.Note}
		},
		func(i int) []layout.Widget {
			rb := &d.userRows[i]
			adm, admTip := "Rendi admin", "Rende l'utente amministratore di ptscry (solo root o admin_root_groups)"
			if list[i].Admin {
				adm, admTip = "Togli admin", "Toglie il ruolo di amministratore; l'utente resta (solo root o admin_root_groups)"
			}
			ws := []layout.Widget{
				g.smallTip(&rb.b[0], "Chiavi", "Le chiavi SSH con cui l'utente entra dal front-end", theme.chrome),
				g.smallTip(&rb.b[1], adm, admTip, theme.chrome),
			}
			if totp {
				ws = append(ws, g.smallTip(&rb.b[2], "TOTP", "Crea un nuovo segreto TOTP per il front-end (il vecchio non vale piu')", theme.chrome))
			}
			return append(ws, g.smallTip(&rb.b[3], "Verifica", "Controlla configurazione e accesso di questo utente (ptscry check -u)", theme.chrome),
				g.smallTip(&rb.b[4], "Togli", "L'utente non puo' piu' usare ptscry; le sue sessioni si chiudono al prossimo controllo", theme.warn))
		}))
	return kids
}

// ---- keys ----

func (d *manageDialog) keysPage(gtx layout.Context, g *gui) []layout.FlexChild {
	user := strings.TrimSpace(d.keyUser.Value())
	if user != d.keysOf && user != "" {
		if it, ok := d.keyUser.Chosen(); ok && it.Value == user {
			d.loadKeys(user)
		}
	}
	need := func() bool {
		if !nameRe.MatchString(user) {
			g.showMessage("Chiavi", "Scegli prima l'utente (in alto a sinistra).", "", true)
			return false
		}
		return true
	}
	if d.keyFile.Clicked(gtx) && need() {
		u := user
		go func() {
			p, err := pickFile("Chiave pubblica di "+u+" (.pub)", "")
			if err != nil || p == "" {
				return
			}
			// the file is read here, by this user (the monitor reads no path),
			// and sent on the standard input: the same for a remote server
			b, rerr := readSmall(p, 64<<10)
			g.runOnUI(func() {
				if rerr != nil {
					g.showMessage("Chiave da file per "+u+": non riuscito", rerr.Error(), p, true)
					return
				}
				d.run(mgRun{label: "Chiave da file per " + u, args: []string{"admin", "setup", "keys", "add", u, "-"}, stdin: string(b), reload: true})
			})
		}()
	}
	if d.keyPaste.Clicked(gtx) && need() {
		u := user
		g.stackDialog(newForm("Incolla una chiave pubblica", "Una riga come in authorized_keys: ssh-ed25519 AAAA... commento", "Aggiungi", false,
			[]formField{{label: "Chiave pubblica di " + u, hint: "ssh-ed25519 AAAA...", check: checkPubKey}}, nil,
			func(v []string, _ []bool) {
				d.run(mgRun{label: "Chiave incollata per " + u, args: []string{"admin", "setup", "keys", "add", u, "-"}, stdin: v[0] + "\n", reload: true})
			}))
	}
	if d.keyHome.Clicked(gtx) && need() {
		d.run(mgRun{label: "Chiavi SSH di " + user, args: []string{"admin", "setup", "keys", "add", user, "-home"}, reload: true})
	}
	d.mu.Lock()
	list := append([]mgKey(nil), d.keys...)
	d.mu.Unlock()
	rowsFor(&d.keyRows, len(list))
	for i, k := range list {
		if d.keyRows[i].b[0].Clicked(gtx) {
			d.ask("Togliere a "+user+" la chiave "+k.Type+" "+k.Fingerprint+"? Chi la usa non entra piu'.",
				mgRun{label: "Rimuovi la chiave " + strconv.Itoa(k.N) + " di " + user, args: []string{"admin", "setup", "keys", "remove", user, k.Fingerprint}, reload: true})
		}
	}
	kids := []layout.FlexChild{
		d.toolbar(gtx, g,
			func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X, gtx.Constraints.Max.X = gtx.Dp(200), gtx.Dp(200)
				return d.keyUser.Layout(gtx, g)
			},
			g.smallTip(&d.keyFile, "+ Da file .pub", "Aggiunge le chiavi pubbliche di un file .pub letto da questo computer", theme.accent),
			g.smallTip(&d.keyPaste, "+ Incolla", "Aggiunge una chiave pubblica incollata (una riga ssh-ed25519 ...)", theme.input),
			g.smallTip(&d.keyHome, "+ Dal suo ~/.ssh/authorized_keys", "Copia le chiavi che l'utente ha gia' nel suo ~/.ssh/authorized_keys sul server", theme.input),
		),
	}
	empty := "Scegli l'utente."
	if user != "" {
		empty = user + " non ha chiavi: aggiungine una con i pulsanti sopra."
	}
	kids = append(kids, d.table(gtx, g, []mgCol{{"#", 0.06}, {"Tipo", 0.18}, {"Impronta", 0.46}, {"Commento", 0.30}}, 80, len(list), "keys", empty,
		func(i int) []string {
			k := list[i]
			return []string{strconv.Itoa(k.N), k.Type, k.Fingerprint, k.Comment}
		},
		func(i int) []layout.Widget {
			return []layout.Widget{g.smallTip(&d.keyRows[i].b[0], "Rimuovi", "Toglie questa chiave: con essa non si entra piu' dal front-end", theme.warn)}
		}))
	return kids
}

// ---- system ----

func (d *manageDialog) systemPage(gtx layout.Context, g *gui, mode string) []layout.FlexChild {
	for i := range mgActions {
		a := mgActions[i]
		if !d.sysBtn[i].Clicked(gtx) || !a.avail(mode) {
			continue
		}
		if a.special == "frontend-listen" {
			d.openListenDialog()
			continue
		}
		r := mgRun{label: a.label, args: a.args, special: a.special, output: a.output, reload: a.reload}
		if a.danger {
			d.ask(a.label+": "+a.about+".", r)
		} else {
			d.run(r)
		}
	}
	// the sections side by side, two per row: a schematic board
	type sec struct {
		name string
		idx  []int
	}
	var secs []sec
	for i, a := range mgActions {
		if a.page != "sys" || !a.avail(mode) {
			continue
		}
		if len(secs) == 0 || secs[len(secs)-1].name != a.section {
			secs = append(secs, sec{name: a.section})
		}
		secs[len(secs)-1].idx = append(secs[len(secs)-1].idx, i)
	}
	card := func(s sec) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					paint.FillShape(gtx.Ops, theme.input, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(5)).Op(gtx.Ops))
					return layout.Dimensions{Size: gtx.Constraints.Min}
				},
				func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						ch := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Bottom: 6}.Layout(gtx, g.heading(s.name))
						})}
						for _, i := range s.idx {
							i := i
							a := mgActions[i]
							bg := theme.chrome
							if a.danger {
								bg = theme.warn
							}
							ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Bottom: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											gtx.Constraints.Min.X, gtx.Constraints.Max.X = gtx.Dp(170), gtx.Dp(170)
											tip := a.about
											if a.danger {
												tip += " (chiede conferma)"
											}
											return g.smallTip(&d.sysBtn[i], a.label, tip, bg)(gtx)
										}),
										layout.Rigid(layout.Spacer{Width: 8}.Layout),
										layout.Flexed(1, small(g, a.about)),
									)
								})
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
					})
				})
		}
	}
	var kids []layout.FlexChild
	for i := 0; i < len(secs); i += 2 {
		left := secs[i]
		var right *sec
		if i+1 < len(secs) {
			right = &secs[i+1]
		}
		kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			ch := []layout.FlexChild{layout.Flexed(1, card(left))}
			ch = append(ch, layout.Rigid(layout.Spacer{Width: 10}.Layout))
			if right != nil {
				ch = append(ch, layout.Flexed(1, card(*right)))
			} else {
				ch = append(ch, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }))
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx, ch...)
		}))
	}
	return kids
}

// ---- the small windows: a form, a message ----

func checkName(s string) error {
	if !nameRe.MatchString(s) {
		return errors.New("solo lettere, cifre, _ . - (al massimo 64)")
	}
	return nil
}

func checkCmd(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("scrivi il comando")
	}
	return nil
}

func checkPubKey(s string) error {
	f := strings.Fields(s)
	if len(f) < 2 || !strings.HasPrefix(f[1], "AAAA") || strings.ContainsAny(s, "\r\n") {
		return errors.New("non sembra una chiave pubblica (tipo, poi AAAA..., poi un commento facoltativo)")
	}
	return nil
}

type formField struct {
	label, hint, value string
	check              func(string) error
}

// formDialog asks a few values over the dialog below it; OK checks them and
// gives them to do.
type formDialog struct {
	head, about, okLabel string
	danger               bool
	fields               []formField
	eds                  []widget.Editor
	checks               []string
	boxes                []widget.Bool
	do                   func([]string, []bool)
	ok, can              widget.Clickable
	errText              string
	focused              bool
}

func newForm(head, about, okLabel string, danger bool, fields []formField, checks []string, do func([]string, []bool)) *formDialog {
	d := &formDialog{head: head, about: about, okLabel: okLabel, danger: danger, fields: fields, checks: checks, do: do,
		eds: make([]widget.Editor, len(fields)), boxes: make([]widget.Bool, len(checks))}
	for i := range d.eds {
		d.eds[i].SingleLine, d.eds[i].Submit = true, true
		d.eds[i].SetText(fields[i].value)
		d.eds[i].SetCaret(len([]rune(fields[i].value)), 0)
	}
	return d
}

func (d *formDialog) Cancel() {}

func (d *formDialog) Layout(gtx layout.Context, g *gui) layout.Dimensions {
	if d.can.Clicked(gtx) {
		g.closeDialog()
		return layout.Dimensions{}
	}
	submit := d.ok.Clicked(gtx)
	for i := range d.eds {
		for {
			ev, ok := d.eds[i].Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				submit = true
			}
		}
	}
	if submit {
		vals := make([]string, len(d.eds))
		d.errText = ""
		for i := range d.eds {
			vals[i] = strings.TrimSpace(d.eds[i].Text())
			if f := d.fields[i]; f.check != nil {
				if err := f.check(vals[i]); err != nil {
					d.errText = f.label + ": " + err.Error()
					break
				}
			}
		}
		if d.errText == "" {
			c := make([]bool, len(d.boxes))
			for i := range d.boxes {
				c[i] = d.boxes[i].Value
			}
			g.closeDialog()
			d.do(vals, c)
			return layout.Dimensions{}
		}
	}
	if !d.focused && len(d.eds) > 0 {
		d.focused = true
		focusEditor(gtx, &d.eds[0])
	}
	kids := []layout.FlexChild{g.row(gtx, g.title(d.head))}
	if d.about != "" {
		kids = append(kids, g.row(gtx, small(g, d.about)))
	}
	for i := range d.eds {
		i := i
		kids = append(kids, g.row(gtx, labeled(g, d.fields[i].label, g.field(&d.eds[i], d.fields[i].hint))))
	}
	for i := range d.boxes {
		kids = append(kids, g.row(gtx, material.CheckBox(g.th, &d.boxes[i], d.checks[i]).Layout))
	}
	if d.errText != "" {
		kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(g.th, 13, d.errText)
			l.Color = theme.warn
			return l.Layout(gtx)
		}))
	}
	bg := theme.accent
	if d.danger {
		bg = theme.warn
	}
	kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
			layout.Rigid(g.smallTip(&d.can, "Annulla", "Chiude senza fare nulla (Esc)", theme.input)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(g.smallTip(&d.ok, d.okLabel, "Esegue l'operazione con i dati inseriti (Invio)", bg)),
		)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

// msgDialog shows a result or an error over the dialog below it; the text
// can be selected and copied.
type msgDialog struct {
	head, sub string
	isErr     bool
	out       widget.Editor
	copyBtn   widget.Clickable
	ok        widget.Clickable
}

// showMessage opens the window (from the UI goroutine).
func (g *gui) showMessage(head, text, sub string, isErr bool) {
	d := &msgDialog{head: head, sub: sub, isErr: isErr}
	d.out.ReadOnly = true
	if strings.TrimSpace(text) == "" {
		text = "(nessun testo)"
	}
	d.out.SetText(text)
	g.stackDialog(d)
}

func (d *msgDialog) Cancel() {}

func (d *msgDialog) dialogWidth() int { return 700 }

func (d *msgDialog) Layout(gtx layout.Context, g *gui) layout.Dimensions {
	if d.ok.Clicked(gtx) {
		g.closeDialog()
		return layout.Dimensions{}
	}
	if d.copyBtn.Clicked(gtx) {
		setClipboard(gtx, d.out.Text())
		g.flashQuiet("testo copiato negli appunti")
	}
	kids := []layout.FlexChild{
		g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(g.th, 17, d.head)
			l.Font.Weight = font.Bold
			l.Color = theme.fg
			if d.isErr {
				l.Color = theme.warn
			}
			return l.Layout(gtx)
		}),
	}
	if d.sub != "" {
		kids = append(kids, g.row(gtx, small(g, d.sub)))
	}
	kids = append(kids,
		g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.Y = gtx.Dp(380)
			return g.fieldFont(&d.out, "", true)(gtx)
		}),
		g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
				layout.Rigid(g.smallTip(&d.copyBtn, "Copia", "Copia il testo negli appunti", theme.input)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(g.smallTip(&d.ok, "OK", "Chiude il messaggio", theme.accent)),
			)
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

// startHost starts the host of the profile without server and leaves it running.
func startHost(h *hub) error {
	bin, err := ptscryBinary(h.p)
	if err != nil {
		return err
	}
	conf, _, err := localConf()
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, "host")
	cmd.Env = append(cmdEnv(), "PTSCRY_STANDALONE=1", "PTSCRY_CONFIG="+conf)
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	detachProc(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done: // it ended at once: already running, or an error
		if err != nil {
			return errors.New("l'host non e' partito (forse c'e' gia')")
		}
	case <-time.After(1200 * time.Millisecond):
	}
	return nil
}

// runService drives the systemd unit of the monitor; without root it asks pkexec.
func runService(verb string) (string, error) {
	if runtime.GOOS != "linux" {
		return "", errors.New("solo su Linux")
	}
	args := []string{"systemctl", verb, "ptscry-monitor"}
	if verb == "status" {
		args = []string{"systemctl", "status", "--no-pager", "ptscry-monitor"}
	} else if os.Geteuid() != 0 {
		if _, err := exec.LookPath("pkexec"); err != nil {
			return "", errors.New("servono i privilegi di root: avvia la GUI con sudo oppure installa polkit (pkexec)")
		}
		args = append([]string{"pkexec"}, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if verb == "status" && err != nil && out.Len() > 0 {
		err = nil // "inactive" exits non-zero: the text says it
	}
	return out.String(), err
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)|\x1b[@-Z\\\\-_]")

// cleanOutput drops the colour codes and the control characters of a command's output.
func cleanOutput(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= ' ' && r != 0x7f {
			return r
		}
		return -1
	}, s)
}

// readSmall reads a small regular file (a public key), at most max bytes.
func readSmall(p string, max int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("non e' un file normale")
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("file troppo grande (oltre %d KiB): una chiave pubblica e' una riga", max>>10)
	}
	return b, nil
}
