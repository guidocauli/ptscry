// ptscry-gui - Guido Cauli <guido.cauli@gmail.com>
// SPDX-License-Identifier: AGPL-3.0-or-later
// listendlg.go: Gestione ptscry → Sistema → "Porta e indirizzi": where the SSH
// front-end of the server listens (frontend_listen). It reads "ptscry admin
// setup frontend show" (the setting, the addresses bound now, the network
// interfaces of the server) and writes with "... frontend listen LIST": the
// monitor checks the list, keeps the old file as .bak and reloads.

package main

import (
	"errors"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// feIface is a network interface of the server.
type feIface struct {
	Name  string
	Up    bool
	Addrs []string
}

// feShow is what "setup frontend show" printed.
type feShow struct {
	On     bool
	Listen string
	Bound  []string
	Notes  []string
	Ifaces []feIface
}

func parseFrontendShow(out string) (feShow, error) {
	var s feShow
	seen := false
	for _, l := range strings.Split(cleanOutput(out), "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), " ")
		v = strings.TrimSpace(v)
		switch k {
		case "frontend":
			s.On, seen = v == "yes", true
		case "listen":
			s.Listen = v
		case "bound":
			s.Bound = strings.Fields(v)
		case "note":
			s.Notes = append(s.Notes, v)
		case "iface":
			f := strings.Fields(v)
			if len(f) >= 2 {
				s.Ifaces = append(s.Ifaces, feIface{Name: f[0], Up: f[1] == "up", Addrs: f[2:]})
			}
		}
	}
	if !seen {
		return s, errors.New("risposta non riconosciuta dal server (ptscry troppo vecchio? serve la 0.7.9 o successiva)")
	}
	return s, nil
}

// feEntry is an item of frontend_listen as the GUI sees it.
type feEntry struct {
	host, iface, port string
}

func splitListen(v string) []feEntry {
	var out []feEntry
	for _, it := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if strings.HasPrefix(it, "%") {
			if i := strings.LastIndexByte(it, ':'); i > 0 {
				out = append(out, feEntry{iface: it[1:i], port: it[i+1:]})
			}
			continue
		}
		if h, p, err := net.SplitHostPort(it); err == nil {
			out = append(out, feEntry{host: h, port: p})
		}
	}
	return out
}

func (e feEntry) String() string {
	if e.iface != "" {
		return "%" + e.iface + ":" + e.port
	}
	return net.JoinHostPort(e.host, e.port)
}

func (e feEntry) wildcard() bool {
	return e.iface == "" && (e.host == "" || e.host == "0.0.0.0" || e.host == "::")
}

func checkFePort(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1024 || n > 65535 || strconv.Itoa(n) != s {
		return errors.New("la porta va da 1024 a 65535 (il front-end gira senza privilegi: niente porte sotto 1024)")
	}
	return nil
}

// buildListen is the frontend_listen of the choices: every address, or the
// interfaces and addresses ticked; extra (as written) is added at the end.
func buildListen(all bool, port string, ifaces, addrs []string, extra string) string {
	var items []string
	if all {
		items = append(items, ":"+port)
	} else {
		for _, i := range ifaces {
			items = append(items, "%"+i+":"+port)
		}
		for _, a := range addrs {
			items = append(items, net.JoinHostPort(a, port))
		}
	}
	for _, e := range splitListen(extra) {
		items = append(items, e.String())
	}
	return strings.Join(items, ",")
}

type listenDialog struct {
	md      *manageDialog
	prof    string
	loading bool
	loadErr string
	show    feShow

	port   widget.Editor
	mode   widget.Enum // "all", "some"
	ifBox  map[string]*widget.Bool
	adBox  map[string]*widget.Bool
	extra  widget.Editor
	apply  widget.Clickable
	cancel widget.Clickable
	reread widget.Clickable
	errTxt string
}

func (d *manageDialog) openListenDialog() {
	ld := &listenDialog{md: d, prof: d.prof, ifBox: map[string]*widget.Bool{}, adBox: map[string]*widget.Bool{}}
	ld.port.SingleLine, ld.extra.SingleLine = true, true
	ld.mode.Value = "all"
	ld.load()
	d.g.stackDialog(ld)
}

func (ld *listenDialog) Cancel() {}

func (ld *listenDialog) dialogWidth() int { return 660 }

func (ld *listenDialog) load() {
	ld.loading, ld.loadErr = true, ""
	g := ld.md.g
	go func() {
		out, err := g.hubFor(ld.prof).execCmd([]string{"admin", "setup", "frontend", "show"}, 30*time.Second)
		var s feShow
		if err != nil {
			err = cmdError(out, err)
		} else {
			s, err = parseFrontendShow(out)
		}
		g.runOnUI(func() {
			ld.loading = false
			if err != nil {
				ld.loadErr = err.Error()
				return
			}
			ld.fill(s)
		})
		g.invalidate()
	}()
}

// fill sets the controls from what the server has now.
func (ld *listenDialog) fill(s feShow) {
	ld.show = s
	ld.ifBox, ld.adBox = map[string]*widget.Bool{}, map[string]*widget.Bool{}
	for _, i := range s.Ifaces {
		ld.ifBox[i.Name] = new(widget.Bool)
		for _, a := range i.Addrs {
			ld.adBox[a] = new(widget.Bool)
		}
	}
	es := splitListen(s.Listen)
	port := "2222"
	for _, e := range es { // the port: of the first entry
		port = e.port
		break
	}
	ld.mode.Value = "some"
	var extra []string
	for _, e := range es {
		switch {
		case e.port != port:
			extra = append(extra, e.String()) // another port: kept as written
		case e.wildcard():
			ld.mode.Value = "all"
		case e.iface != "" && ld.ifBox[e.iface] != nil:
			ld.ifBox[e.iface].Value = true
		case e.iface == "" && ld.adBox[e.host] != nil:
			ld.adBox[e.host].Value = true
		default:
			extra = append(extra, e.String()) // a name, or an interface/address not there now
		}
	}
	ld.port.SetText(port)
	ld.extra.SetText(strings.Join(extra, ", "))
}

// value is the frontend_listen of the controls.
func (ld *listenDialog) value() string {
	var ifs, ads []string
	for _, i := range ld.show.Ifaces {
		if b := ld.ifBox[i.Name]; b != nil && b.Value {
			ifs = append(ifs, i.Name)
			continue
		}
		for _, a := range i.Addrs {
			if b := ld.adBox[a]; b != nil && b.Value {
				ads = append(ads, a)
			}
		}
	}
	sort.Strings(ifs)
	return buildListen(ld.mode.Value == "all", strings.TrimSpace(ld.port.Text()), ifs, ads, ld.extra.Text())
}

func (ld *listenDialog) Layout(gtx layout.Context, g *gui) layout.Dimensions {
	if ld.cancel.Clicked(gtx) {
		g.closeDialog()
		return layout.Dimensions{}
	}
	if ld.reread.Clicked(gtx) && !ld.loading {
		ld.load()
	}
	if ld.apply.Clicked(gtx) && !ld.loading && ld.loadErr == "" {
		ld.errTxt = ""
		v := ld.value()
		switch {
		case checkFePort(strings.TrimSpace(ld.port.Text())) != nil:
			ld.errTxt = checkFePort(strings.TrimSpace(ld.port.Text())).Error()
		case v == "":
			ld.errTxt = "scegli almeno una scheda o un indirizzo (oppure \"Tutti gli indirizzi\")"
		default:
			md := ld.md
			g.closeDialog()
			text := "Il front-end SSH ascoltera' su:\n" + strings.ReplaceAll(v, ",", ", ") +
				"\n\nIl front-end riparte: le connessioni aperte attraverso di esso si chiudono (le sessioni restano e si riprendono)." +
				" Se la porta cambia, aprila nel firewall del server e aggiorna la porta nei profili che lo raggiungono."
			g.stackDialog(&confirmDialog{head: "Cambiare l'ascolto del front-end?", text: text + "\n\nDove: " + md.whereLabel() + ".", okLabel: "Applica",
				do: func() {
					md.run(mgRun{label: "Ascolto del front-end", args: []string{"admin", "setup", "frontend", "listen", v}, output: true})
				}})
			return layout.Dimensions{}
		}
	}

	kids := []layout.FlexChild{g.row(gtx, g.title("Front-end SSH: porta e indirizzi di ascolto"))}
	kids = append(kids, g.row(gtx, small(g, "Il front-end SSH e' l'accesso di rete del server: da qui si collegano ptscry-gui, ptscry-tui e "+
		"\"ptscry\" da altri computer. Le sessioni locali e l'amministrazione via ssh non passano da qui.")))
	switch {
	case ld.loading:
		kids = append(kids, g.row(gtx, small(g, "Lettura della configurazione del server...")))
	case ld.loadErr != "":
		kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(g.th, 13, ld.loadErr)
			l.Color = theme.warn
			return l.Layout(gtx)
		}))
	default:
		kids = append(kids, ld.form(gtx, g)...)
	}
	if ld.errTxt != "" {
		kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(g.th, 13, ld.errTxt)
			l.Color = theme.warn
			return l.Layout(gtx)
		}))
	}
	kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
			layout.Rigid(g.smallTip(&ld.reread, "Rileggi", "Legge di nuovo la configurazione e le schede di rete del server", theme.input)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(g.smallTip(&ld.cancel, "Annulla", "Chiude senza cambiare nulla (Esc)", theme.input)),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(g.smallTip(&ld.apply, "Applica...", "Scrive frontend_listen nella configurazione del server e la ricarica (chiede conferma)", theme.accent)),
		)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (ld *listenDialog) form(gtx layout.Context, g *gui) []layout.FlexChild {
	s := ld.show
	state := "spento (frontend = no): la scelta vale quando lo si attiva (sudo ptscry setup frontend)"
	if s.On {
		if len(s.Bound) > 0 {
			state = "attivo, in ascolto su " + strings.Join(s.Bound, ", ")
		} else {
			state = "attivo ma non in ascolto: " + strings.Join(append([]string{"nessun indirizzo raggiungibile"}, s.Notes...), "; ")
		}
	}
	var kids []layout.FlexChild
	kids = append(kids, g.row(gtx, small(g, "Stato: "+state+".\nConfigurazione attuale: frontend_listen = "+s.Listen)))
	kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(200))
		return labeled(g, "Porta (1024-65535)", g.field(&ld.port, "2222"))(gtx)
	}))
	kids = append(kids, g.row(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(ld.radio(g, "all", "Tutti gli indirizzi del server (IPv4 e IPv6)")),
			layout.Rigid(ld.radio(g, "some", "Solo le schede di rete e gli indirizzi scelti")),
		)
	}))
	if ld.mode.Value == "some" {
		if len(s.Ifaces) == 0 {
			kids = append(kids, g.row(gtx, small(g, "Il server non ha riportato schede di rete.")))
		}
		for _, ifc := range s.Ifaces {
			ifc := ifc
			b := ld.ifBox[ifc.Name]
			lbl := ifc.Name + " - tutta la scheda (segue i cambi di indirizzo)"
			if !ifc.Up {
				lbl += " - spenta"
			}
			kids = append(kids, layout.Rigid(checkBox(g, b, lbl)))
			if b.Value {
				continue // the whole interface: its addresses are included
			}
			for _, a := range ifc.Addrs {
				ab := ld.adBox[a]
				kids = append(kids, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 28}.Layout(gtx, checkBox(g, ab, a))
				}))
			}
		}
		kids = append(kids, layout.Rigid(layout.Spacer{Height: 10}.Layout))
	}
	kids = append(kids, g.row(gtx, labeled(g, "Altri (HOST:PORTA, :PORTA o %SCHEDA:PORTA, separati da virgole; anche con un'altra porta)", g.field(&ld.extra, "facoltativo"))))
	v := ld.value()
	if v == "" {
		v = "(nulla scelto)"
	}
	kids = append(kids, g.row(gtx, small(g, "Sara' scritto: frontend_listen = "+strings.ReplaceAll(v, ",", ", "))))
	return kids
}

// checkBox and radio: the icons in the colour of the text (the default one is
// hardly visible on the dark background of the dialogs)
func checkBox(g *gui, b *widget.Bool, label string) layout.Widget {
	c := material.CheckBox(g.th, b, label)
	c.IconColor, c.Color = theme.chromeText, theme.fg
	return c.Layout
}

func (ld *listenDialog) radio(g *gui, key, label string) layout.Widget {
	r := material.RadioButton(g.th, &ld.mode, key, label)
	r.IconColor, r.Color = theme.chromeText, theme.fg
	return r.Layout
}
