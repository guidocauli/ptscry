# ptscry-gui - Guido Cauli <guido.cauli@gmail.com>

# Manuale di ptscry-gui (multiplexer grafico di sessioni)

`ptscry-gui` e' un terminale grafico con schede (tab) che usa le sessioni di ptscry: ogni tab e' una sessione
persistente. Chiudere la finestra, uscire dal desktop o perdere la rete **non** ferma i programmi: restano nella
sessione, e alla riapertura il tab si riattacca. Si usa sullo stesso computer o su un server remoto, ed e' un'applicazione
nativa Wayland e X11 (anche su window manager a tasselli come Niri, Hyprland e Sway), Windows e macOS.

E' un programma a parte (`gui/`, modulo `ptscry/gui`) che condivide con il client a riga di comando il codice di
connessione (`internal/rclient`). Il server non cambia, salvo un campo in piu' (`cwd`) nell'elenco delle sessioni.

**Server e uso personale.** ptscry-gui e' un client: si collega al **server ptscry** di sistema (di questo computer, il
"Server locale", o remoto), che solo root installa e amministra; senza server offre le **Sessioni personali** (persistenti,
solo per te, senza audit a prova di manomissione). Installata per l'utente non tocca il server (MANUALE.md 1.1).

## 1. Installazione

Compilazione (serve Go; la prima volta scarica i moduli, quindi la rete):

```
./build-gui.sh            # Linux (e Windows in cross-compilazione); su un Mac: macOS e Windows
./build-gui.sh linux      # un solo target: linux, windows, macos
./build-gui.sh -t all     # prima i test (go vet + go test -race)
./build-gui.sh -c         # solo controllo delle dipendenze
make gui                  # solo ptscry-gui nella cartella corrente
```

Con gli strumenti presenti, `build-gui.sh` prepara anche gli installer: `ptscry-gui-setup-windows-<arch>.exe` (NSIS, `apt install nsis`), `.deb` e `.rpm` (nfpm), `.dmg` (solo su un Mac); `-I` li salta. I pacchetti finiscono in `dist-gui/` (`ptscry-gui-linux-amd64.tar.gz`, `ptscry-gui-windows-amd64.zip`, `...-arm64.zip`,
`SHA256SUMS`) e contengono `ptscry-gui`, il comando `ptscry` e la documentazione. I `.deb` e `.rpm` contengono anche il
**server** (gli stessi file del pacchetto `ptscry`, preparati da `install/server/stage.sh`) e sostituiscono il pacchetto
`ptscry` (MANUALE.md 2.1); su Linux `ptscry` e' compilato con cgo come per il server.

**Dipendenze di compilazione su Linux** (la GUI usa cgo per Wayland, X11 e OpenGL/Vulkan):

| Distribuzione | Pacchetti |
|---|---|
| Debian/Ubuntu | `gcc pkg-config libwayland-dev libxkbcommon-dev libx11-xcb-dev libxkbcommon-x11-dev libx11-dev libxcursor-dev libxfixes-dev libegl1-mesa-dev libvulkan-dev` |
| RedHat/Alma | `gcc pkgconf-pkg-config wayland-devel libxkbcommon-devel libxkbcommon-x11-devel libX11-devel libXcursor-devel libXfixes-devel mesa-libEGL-devel vulkan-loader-devel` |
| Arch | `gcc pkgconf wayland libxkbcommon libxkbcommon-x11 libx11 libxcursor libxfixes mesa vulkan-headers` |

A runtime su Linux servono `libwayland-client`, `libxkbcommon` e `libEGL` (c'e' gia' su ogni desktop). Su Windows non serve
nulla (nessun cgo). Su macOS va compilata su un Mac (cgo e framework Apple): copia i sorgenti e lancia
`./build-gui.sh macos`.

## 2. Dove ci si collega: i profili

Ogni tab appartiene a un **profilo**. Ce ne sono tre tipi:

| Profilo | Cosa fa | Serve |
|---|---|---|
| **Sessioni personali** (profilo "senza server", predefinito su Linux/macOS) | esegue `ptscry` in modo standalone su questo computer, come te | solo il comando `ptscry` accanto a `ptscry-gui` o nel PATH |
| **terminale locale** (predefinito su Windows) | apre una shell di questo computer su una pseudoconsole: PowerShell 7 (`pwsh`), Windows PowerShell o `cmd` su Windows (serve Windows 10 1809 o successivo), la shell di login su Linux/macOS. La shell si sceglie in Impostazioni (predefinita) e per ogni tab nel dialogo del "+": l'elenco mostra quelle installate (Linux/macOS: `/etc/shells`, cioe' bash, zsh, fish...; Windows: PowerShell 7, Windows PowerShell, cmd, Git Bash, MSYS2, Cygwin, WSL) piu' "Un altro comando" (es. `/usr/bin/fish -l`) | niente. **Non e' persistente**: chiudere il tab termina la shell (niente distacco ne' congelamento) |
| **locale** | si collega al front-end SSH di questo computer, `127.0.0.1:2222` | server ptscry con `frontend = yes` (manuale 3.5) |
| **remoto** | si collega a `[utente@]host[:porta]` | un server ptscry raggiungibile |

Per avere sessioni che sopravvivono alla finestra serve un server ptscry (profilo locale o remoto): su Windows, per esempio, si collega la GUI a un server Linux. **Nuova sessione** (pulsante "+", `Ctrl+Maiusc+T`) chiede prima il tipo, con quattro pulsanti: **Terminale locale** (una shell; su
Linux e macOS con "Sessione persistente" diventa una sessione ptscry senza server), **Server locale** (front-end di questo computer),
**SSH** (terminale su un server SSH qualsiasi: indirizzo, porta, utente; accesso con agente, file di chiave o password; nelle opzioni
avanzate jump host come `ssh -J` e comando da eseguire) e **ptscry** (server ptscry remoto). Per i tipi con sessioni si sceglie
"Nuova sessione" (nome, variabili d'ambiente) o "Collegati a una sessione esistente", con l'elenco letto dal server. Le connessioni
SSH e ptscry si salvano con un nome e si ritrovano in un elenco ricercabile (si scrive per filtrare, ▾ lo apre); "Elimina" toglie
quella scelta. Password, passphrase e codici TOTP non vengono mai salvati. Il predefinito si sceglie nelle impostazioni. In passato "Un altro server" nel dialogo creava e salvava un
profilo remoto, con eventuale file della chiave privata (vuoto = ssh-agent, comprese le chiavi FIDO2).

**Senza server.** Nessun root, nessun SSH, nessuna porta aperta: la GUI lancia `ptscry new -A -n NOME` su un terminale locale con
`PTSCRY_STANDALONE=1`; l'host per utente si avvia da solo e tiene le sessioni, che sopravvivono alla finestra. Configurazione in
`~/.config/ptscry/local.conf`, dati (socket, audit, registrazioni) in `~/.local/state/ptscry`. L'audit lo scrive l'utente
stesso: non e' a prova di manomissione (vedi manuale 3.4), quindi e' per uso personale. Non disponibile su Windows.

**Locale e remoto** usano il front-end SSH: autenticazione con chiave (file o ssh-agent), certificati e TOTP, che la GUI chiede in
un dialogo. La chiave del server si accetta al primo uso (come SSH) e si salva in `~/.config/ptscry/known_hosts`; se cambia il
collegamento viene rifiutato. Una chiave diversa dalla salvata non viene mai accettata in silenzio.

## Installazione

Ogni pacchetto contiene l'installatore e le icone (l'icona e' anche dentro `ptscry-gui.exe`).

| Sistema | Per l'utente (senza privilegi) | Per tutti gli utenti |
|---|---|---|
| Linux | `./install.sh` (in `~/.local`: `ptscry-gui`, `ptscry` e `ptscry-tui` in `bin`, voce di menu e icone in `share`; niente fuori dalla home) | `sudo ./install.sh --system` (in `/usr/local`) |
| macOS | `./install.sh` (crea `~/Applications/ptscry-gui.app`) | `sudo ./install.sh --system` (`/Applications`) |
| Windows | doppio clic su `install.bat` (in `%LOCALAPPDATA%\Programs\ptscry-gui`, menu Start dell'utente) | `install.bat -System` (chiede i privilegi di amministratore; `Program Files`, menu Start di tutti) |

Lanciato in un terminale senza opzioni, `./install.sh` e' una **procedura guidata**: mostra cosa c'e' sul computer (ptscry
per te, server di sistema, versione del pacchetto) e chiede cosa fare (per me; per tutti con il server; solo il server;
disinstallare per me; rimuovere il server di sistema e il monitor; rimuovere tutto), poi, per un server nuovo, propone `ptscry setup` e l'avvio del servizio, e chiude con i prossimi passi.
Con le opzioni (o `--no-wizard`) non chiede nulla.

L'installazione per l'utente non esce dalla home: il `ptscry` delle sessioni senza server e' quello in `~/.local/bin`; se
l'host di quelle sessioni gira ancora con il programma vecchio lo dice (passa al nuovo quando finisce, o con `ptscry stop`).
Se il **server ptscry** del computer (il monitor di root) e' di un'altra versione, lo segnala e basta: si aggiorna con
`sudo ./install.sh --server-only`. L'installazione `--system` (da root) invece lo aggiorna nello stesso percorso, chiedendo
prima, e passa il monitor alla nuova versione senza chiudere le sessioni (`ptscry admin reexec`); `--server` lo installa
anche dove non c'e', `--no-server` lo lascia stare. `--uninstall` per l'utente toglie tutti i programmi ptscry da
`~/.local/bin`.

Disinstallare: `./install.sh --uninstall [--user|--system]` (il server: `sudo ./install.sh --uninstall-server [--purge]`,
che ferma il monitor e chiude tutte le sessioni; audit e registrazioni restano, MANUALE.md 8.3), `install.bat -Uninstall [-System]`, oppure da "App e funzionalita'" di Windows.
Le impostazioni dell'utente non vengono mai toccate. Su Linux `--prefix DIR` sceglie un'altra destinazione; su Windows
`-AddToPath` mette la cartella nel PATH. Il comando `ptscry` usato dal profilo "senza server" resta accanto a `ptscry-gui`, in
una cartella privata, e non sostituisce un `ptscry` che hai gia' nel PATH.

## Disconnessione e congelamento

Valgono per ogni sessione: locale senza server, locale con server e remota.

- **Disconnetti** stacca il tab dalla sessione senza chiuderlo: la sessione resta viva e `Invio` la riattacca. Chiudere il tab o la
  finestra stacca allo stesso modo.
- **Congela** ferma (SIGSTOP) tutti i processi della sessione dove si trovano; **Scongela** li fa ripartire (SIGCONT). Ci si puo'
  disconnettere e riconnettere mentre e' congelata: lo stato resta (`[II]` nel titolo, `[congelata]` in Sessioni). Un "Termina" la
  scongela prima di chiuderla. Alla ripartenza la shell puo' scrivere `Stopped` per il programma in primo piano: e' solo la sua notifica.
  Sui server serve ptscry 0.6.11 o piu' recente (`ptscry freeze|thaw NOME` si usa anche da riga di comando).

## 2.1 La finestra: barra dei server, Benvenuto, Attività

La finestra ha la stessa struttura di RexDesk: a sinistra la **barra dei server**, a destra i tab con i terminali, in basso
il pannello **Attività** e la barra di stato.

**Barra dei server** (`Ctrl+Maiusc+B` la mostra o nasconde; il bordo destro si trascina per allargarla). In alto le icone:
aggiungi server, nuovo gruppo, modifica, elimina, importa, aggiorna le sessioni, apri (il nome compare tenendoci sopra il
mouse); sotto, il filtro (`Ctrl+F`; cerca in nomi, indirizzi, descrizioni e gruppi: un gruppo trovato mostra tutto il suo
contenuto; la **×** lo svuota). L'albero contiene:

- **Questo computer**: il terminale locale, le Sessioni personali (senza server) e il Server locale (il server di sistema);
- **Preferiti**: i server segnati come preferiti (restano anche nei loro gruppi);
- i **gruppi**, anche uno dentro l'altro, con i loro server; poi i server senza gruppo.

Sotto un server ptscry (freccia, `→` o clic sulla freccia) compaiono le sue **sessioni**, lette dal server (e riaggiornate
ogni 10 secondi finche' il nodo e' aperto; `F5` subito). Lo stato: ● verde collegato, ● arancione in connessione, ○ tab aperto
ma non collegato; per una sessione ● verde = mostrata in un tab, ○ verde = collegata da un altro client.

| Azione | Come |
|---|---|
| Aprire | doppio clic o `Invio`: su un server ptscry una **nuova sessione**, su un server SSH il login, sul terminale locale una shell; su una sessione il suo tab (o un tab nuovo collegato a lei) |
| Menu | tasto destro: per il server nuova sessione con nome, sessioni, Preferiti, modifica, duplica, elimina; per la sessione apri, sola lettura, in un nuovo pannello, rinomina (sul server), congela/scongela, termina; per il gruppo aggiungi server, sottogruppo, apri/chiudi tutti, modifica, elimina |
| Spostare | trascinare un server su un gruppo (lo sposta), su **Preferiti** (lo aggiunge) o nello spazio vuoto (lo toglie dai gruppi) |
| Tastiera | frecce, `PagSu`/`PagGiu`, `Home`/`Fine`; `←`/`→` chiude/apre; `F2` modifica; `Canc` elimina (sempre con conferma; per una sessione = termina); `Esc` svuota il filtro |

La tastiera va alla barra quando ci si clicca, e torna al terminale cliccando nel terminale, su un tab o aprendo qualcosa.

**Server e gruppi.** *Aggiungi server* (anche `Ctrl+Maiusc+N`, menu **Server**) chiede tipo (ptscry o SSH), nome,
indirizzo, porta e utente, accesso (agente, chiave, password per SSH; chiave per ptscry), jump host e comando (SSH),
**gruppo** (scrivendo un nome nuovo il gruppo viene creato), **descrizione**, **colore** (dieci pronti o `#RRGGBB`; vuoto =
quello del gruppo) e **Preferiti**. Il colore compare nell'albero e come banda sul tab. Rinominare un server aggiorna i tab
aperti, i workspace e la connessione predefinita. Un gruppo ha nome, gruppo superiore, descrizione e colore; eliminandolo i
suoi server e sottogruppi passano al gruppo superiore (non vengono eliminati). Eliminare un server lo toglie solo
dall'elenco: le sue sessioni sul server restano.

**Importa server** (icona, menu File o Server): da **RexDesk** (il suo `config.json`: gruppi con i genitori, utente, porta,
metodo di accesso, chiave e certificato, jump host anche indicato col nome di un altro server, colore, Preferiti, ereditati
dai gruppi come fa RexDesk; i server RDP, VNC, FTP e quelli disattivati si saltano) o da **~/.ssh/config** (blocchi `Host`
con `HostName`, `User`, `Port`, `IdentityFile`, `ProxyJump`, `Include`; i modelli con `*` `?` `!` e i blocchi `Match` non
sono server), oppure da un altro file. Si importano come server SSH o come server ptscry (front-end sulla porta 2222).
L'anteprima mostra cosa entra: un server con lo stesso indirizzo non viene importato due volte, un nome gia' usato
diventa "nome (2)". I file vengono solo letti; password e passphrase non ci sono e non vengono chieste.

**Benvenuto.** All'avvio, se non ci sono tab da riaprire, e dopo aver chiuso l'ultimo tab compare la pagina di benvenuto:
cosa fa il programma, come cominciare, i tasti utili e i pulsanti **Aggiungi server**, **Importa**, **Nuova sessione…**,
**Guida rapida** (`F1` fuori dal terminale). La casetta a sinistra dei tab la riporta in primo piano. In Impostazioni si puo'
invece aprire la connessione predefinita come prima.

**Attività** (`Ctrl+Maiusc+J`; il bordo superiore si trascina): connessioni, connessioni perse (una riga per caduta, non
una per tentativo), errori, avvisi, server aggiunti, modificati, importati, sessioni terminate o rinominate; le piu' recenti
in alto, al massimo 500. Un clic copia la riga; *Copia tutto*, *Pulisci*, *Nascondi*.

## 3. Uso

| Azione | Come |
|---|---|
| Nuova sessione | pulsante **+**, `Ctrl+Maiusc+T`, menu File |
| Riconoscere i tab | le sessioni ptscry hanno il prefisso **[PTS]** e una linea azzurra alla base, le connessioni SSH **[SSH]** e una linea rossa, i terminali di questo computer il nome della shell (`bash`, `zsh`, `pwsh`...; con la sessione persistente anche il suo nome) e una linea verde |
| Chiudere il tab | **x** (la sessione resta viva, si stacca soltanto; con piu' pannelli `Ctrl+Maiusc+W` chiude solo quello attivo); chiuso l'ultimo, torna il Benvenuto |
| Cambiare tab | clic, `Ctrl+PagGiu` / `Ctrl+PagSu`, `Ctrl+Tab` / `Ctrl+Maiusc+Tab` |
| Copiare / incollare | selezionare col mouse (copia da solo), `Ctrl+Maiusc+C` / `Ctrl+Maiusc+V`, `Ctrl+Ins` / `Maiusc+Ins`, click centrale, menu col tasto destro |
| Scorrere lo storico | rotella, `Maiusc+PagSu` / `PagGiu`, `Maiusc+Home` / `Fine` |
| Ingrandire / ridurre / ripristinare il carattere | `Ctrl` (anche con `Maiusc`) e `+` / `-` / `0`, `Ctrl`+rotella; funziona con qualunque tastiera (anche quella italiana) |
| Menu a tendina | barra dei menu in alto, visibile di default: **File**, **Server**, **Tab**, **Pannelli**, **Sessione**, **Modifica**, **Vista**, **Finestra**, **Aiuto**, con le scorciatoie accanto (con la barra nascosta resta il pulsante **☰**, che li riunisce tutti) |
| Sessioni del server | menu, `Ctrl+Maiusc+S` |
| Workspace | menu, `Ctrl+Maiusc+O` |
| Variabili d'ambiente del tab | menu, `Ctrl+Maiusc+E` |
| Rinominare il tab | `Ctrl+Maiusc+R` |
| Disconnettersi dalla sessione (il tab resta, la sessione continua; Invio riattacca) | menu, `Ctrl+Maiusc+D` |
| Congelare / scongelare la sessione (ferma tutti i suoi processi, `[II]` nel titolo del tab) | menu, `Ctrl+Maiusc+F`, pulsante **Congela** in Sessioni |
| Impostazioni | menu |
| Ridurre a icona / ingrandire-ripristinare / chiudere la finestra | i tre pulsanti a destra della barra dei tab (su tutte le piattaforme, quando la finestra non ha la barra del titolo di sistema), oppure il menu; doppio clic sulla zona libera della barra = ingrandisci/ripristina, trascinarla = sposta la finestra |
| Schermo intero | `F11`, menu |

Il distacco e' quello di ptscry: `Ctrl-B` poi `d` (o il prefisso di `client.conf`). Dopo un distacco o la fine della sessione il
tab mostra un messaggio: **Invio** riattacca, `Ctrl+Maiusc+W` chiude. Se la connessione cade il tab si ricollega da solo (fino a
20 tentativi) e riattacca la stessa sessione. Doppio clic seleziona una parola, triplo una riga, `Alt`+trascinamento un blocco
rettangolare. Con un programma che usa il mouse (vim, htop...) i clic vanno a lui; con **Maiusc** premuto si seleziona come al solito.

Tutti i campi di testo hanno il menu contestuale (tasto destro): Taglia, Copia, Incolla, Seleziona tutto.

### 3.1 Pannelli (dalla 0.8.0)

Un tab si divide in pannelli come in tmux o zellij; ogni pannello e' un terminale a se', con la sua sessione e la sua
connessione: i pannelli di un tab possono stare anche su server diversi (**Dividi con un'altra connessione…**).

| Azione | Come |
|---|---|
| Dividi a destra / sotto | `Alt+Maiusc++` / `Alt+Maiusc+-`, menu **Pannelli**, tasto destro nel terminale; il nuovo pannello apre una nuova sessione sulla stessa connessione, nella stessa cartella |
| Spostarsi | clic, `Alt`+frecce, `Alt+Maiusc+O` (successivo) |
| Ridimensionare | trascinare la linea di divisione, `Alt+Maiusc`+frecce |
| Ingrandire il pannello a tutto il tab e tornare | `Alt+Maiusc+Z` |
| Disposizioni pronte (affiancati, impilati, principale a sinistra/in alto, griglia) | `Alt+Maiusc+Spazio` |
| Input sincronizzato (cio' che si scrive va a tutti i pannelli) | `Alt+Maiusc+S`; bordi rossi e **INPUT SINCRONIZZATO** nella barra di stato; i pannelli in sola lettura sono esclusi; non viene mai ripristinato all'avvio |
| Chiudere un pannello | `Ctrl+Maiusc+W`: solo distacco, la sessione continua |
| Disposizioni sul server | `Alt+Maiusc+L`: salva i pannelli del tab sul server (`ptscry layout`) e li riapre, anche da un altro computer o dal client a riga di comando |
| Avvisi di attivita' / silenzio (30 s) | menu Pannelli, per il terminale attivo: un punto **●** sul tab e un messaggio quando quel terminale, non in vista, scrive (o tace) |

La disposizione dei pannelli si salva con il workspace. Un programma nella sessione puo' chiedere un pannello con
`ptscry split` (o una disposizione salvata con `ptscry layout apply NOME`): la richiesta viaggia nell'output (OSC 7799),
quindi la GUI la accetta solo dal pannello che ha la tastiera (mai da un altro pannello o tab, e senza mai spostare
la tastiera o portare un tab in primo piano), fa solo cio' che si potrebbe fare con un tasto (nuova sessione sulla
stessa connessione; disposizione dal proprio server, senza i pannelli di altre connessioni, al massimo una ogni 10 s),
al massimo una richiesta al secondo, mai nei primi secondi dopo un riattacco (il server la toglie anche dal replay) e
mai eseguendo comandi; al massimo 16 pannelli per tab. L'annuncio del client ptscry che ha cambiato sessione
(`Ctrl-B s` e simili) vale solo poco dopo che si e' premuto il prefisso in quel terminale.

La **barra di stato** in basso mostra connessione, sessione e pannello attivo, gli avvisi (input sincronizzato, zoom,
congelata, sola lettura) e l'ora; **Vista → Nascondi la barra di stato** la toglie.

## 4. Gestire le sessioni

**Sessioni** elenca le sessioni del server del profilo scelto: nome, dimensione, quanti client sono agganciati e la directory.
Per ognuna: **Apri** (apre un tab, o passa a quello gia' aperto), **Sola lettura** (`attach -r`: il tab e' marcato `[ro]`, si guarda
senza poter digitare, per affiancare un collega), **Termina** (chiede conferma con un secondo clic ed equivale a `ptscry kill`).
**Aggiorna** rilegge l'elenco. Si possono vedere e terminare solo le sessioni dell'utente collegato.

**Workspace.** Alla chiusura la GUI salva i tab aperti (profilo, sessione, directory, nome, variabili) e al successivo avvio li
riapre, se l'opzione "Riapri i tab dell'ultima volta" e' attiva. In piu' si possono salvare **workspace con nome**: "Salva i tab
attuali con il nome", poi **Apri** (i tab aperti ora si staccano, le loro sessioni continuano) o **Elimina**. Un workspace e' un
elenco di tab, non il contenuto delle sessioni: quello e' nel server.

**Rinomina tab** cambia soltanto l'etichetta nella GUI; il nome della sessione sul server resta lo stesso.

## 5. Directory e variabili d'ambiente

**Directory.** Il server comunica la directory di lavoro di ogni sessione (`ptscry list -j`, campo `cwd`, letta da `/proc`: solo Linux). La GUI
la aggiorna ogni 20 secondi e alla chiusura, e la salva col workspace. Quando un tab si riattacca e la sessione **non esiste piu'**
(server riavviato, sessione terminata, `exit`), la GUI ne crea una nuova e vi scrive ` cd -- 'directory'`.

**Variabili d'ambiente per sessione.** Ogni tab ha le proprie, impostabili nel dialogo del "+" (elenco scorrevole di righe
NOME/valore, "+ Aggiungi variabile", "x" per togliere) e modificabili poi con **Ambiente**. Nessuna variabile = ambiente standard.
Il nome segue le regole della shell (lettere, cifre, `_`, non iniziale cifra), il valore e' su una sola riga, al massimo 100 variabili.
Il valore e' preso alla lettera (spazi, apici e `$` compresi). **Salva** le tiene per quando la sessione verra' creata; **Salva e applica
ora** le scrive anche nella shell aperta: usalo al prompt, non dentro un programma.

**Comandi di avvio.** Nelle impostazioni, "Comandi da scrivere in ogni sessione creata di nuovo" (uno per riga: alias, `export`, ecc.).

Sia la directory sia le variabili e i comandi di avvio sono **scritti nella shell come se li digitassi** (con uno spazio iniziale, che
tiene la riga fuori dalla cronologia delle shell che lo prevedono): funzionano con le shell POSIX (bash, zsh, sh), non con fish o csh.
Valgono solo per le sessioni create dalla GUI; non toccano quelle che esistono gia'.

**Cosa non si puo' ripristinare.** I processi in esecuzione non tornano dopo un riavvio del server: tornano la sessione, la directory
e l'ambiente, non i programmi. Finche' il server resta acceso, invece, tutto continua a girare.

## 6. Impostazioni

A schede, come in RexDesk, ciascuna con una riga che ne dice il contenuto; riapre l'ultima usata. **Generale**: connessione
predefinita, riapertura dei tab, Benvenuto o connessione predefinita all'avvio, comandi per le sessioni nuove, shell del
terminale locale. **Aspetto**: dimensione dell'interfaccia, barra dei server, pannello Attività, barra dei menu, barra del
titolo e pulsanti della finestra. **Terminale**: carattere, scrollback, cursore. Nel dettaglio:

Dimensione e nome del carattere (a spaziatura fissa; vuoto = Go Mono incluso; i simboli mancanti li prende dai font di sistema; **Scegli dall'elenco...** mostra i font a spaziatura fissa installati (OpenType/TrueType: i font Type 1 e bitmap non si possono usare), con filtro e **anteprima** disegnata con il file del font stesso, quindi uguale su Linux, Windows e macOS; il font scelto viene caricato dal suo file, non cercato per nome; lo stesso elenco e' in **Vista → Scegli il carattere del terminale...**, che applica la scelta subito a tutti i tab),
righe di scrollback (1000, 10000, 100000, illimitato = un milione), **cursore del terminale** (come lo chiede il programma, predefinito: forma blocco/sottolineato/barra e lampeggio con DECSCUSR, come vim o la shell; oppure sempre lampeggiante o sempre fisso, mantenendo la forma chiesta), barra del titolo, profilo predefinito, comandi di avvio, riapertura dei tab.
Il file e' `~/.config/ptscry/gui.json` (Windows: `%AppData%\ptscry`, macOS: `~/Library/Application Support/ptscry`), permessi 0600.
**Non contiene password ne' codici TOTP.** Le impostazioni non valide vengono corrette alla lettura. Piu' finestre aperte insieme
condividono il file: vale quello dell'ultima che si chiude.

## 7. Wayland, X11 e window manager a tasselli

La GUI parla direttamente con Wayland (xdg-shell) e X11. Su Niri, Hyprland, Sway, i3 e simili rileva il window manager
(`NIRI_SOCKET`, `HYPRLAND_INSTANCE_SIGNATURE`, `SWAYSOCK`, `XDG_CURRENT_DESKTOP`...) e toglie la propria barra del titolo, che
il compositor gestisce da se': la finestra riempie la tassella e i tab, il menu e le righe/colonne seguono ogni ridimensionamento,
comunicato anche al server (`stty size`). Su Linux la barra del titolo si regola nelle impostazioni e cambia subito:
**automatica** (nessuna con un gestore a tasselli, altrimenti quella che sceglie il compositor), **sempre** (su Wayland la
disegna il programma: alcuni compositor, come Niri con `prefer-no-csd`, accettano di decorare la finestra e poi non
disegnano niente), **mai**. Su Windows e macOS c'e' sempre quella di sistema e le opzioni non compaiono. I pulsanti
riduci/ingrandisci/chiudi nella barra dei tab ("solo senza barra del titolo", sempre, mai) si applicano subito anche loro.

Ingrandire: pulsante, menu Finestra o doppio clic sulla barra (del titolo o dei tab). La finestra prende lo stato che
il compositor dichiara: se non la ingrandisce (gestori a tasselli; Niri lo fa dalla 25.11, prima ci sono `Mod+F` per
allargare la colonna e `Mod+Maiusc+F` per lo schermo intero) un messaggio lo dice.
L'identificativo dell'applicazione (`app_id`) e', di norma, il nome del file (`ptscry-gui`), utile per le regole di finestra.

La scala viene dal sistema: scala dello schermo Wayland, `Xft.dpi` su X11 e, su GNOME, `text-scaling-factor`. La dimensione del
carattere nelle impostazioni e' in punti logici e si moltiplica per quella scala; per cambiare solo il testo usa `Ctrl+Maiusc+` `+` / `-`.

## 8. Problemi comuni

| Sintomo | Causa e rimedio |
|---|---|
| "il front-end di questo computer non risponde su 127.0.0.1:2222" | il profilo "locale" richiede il front-end attivo (manuale 3.5): attivalo, oppure usa il profilo "senza server" |
| "il comando ptscry non e' stato trovato" | metti `ptscry` accanto a `ptscry-gui`, nel PATH, oppure indica il percorso nel profilo |
| "ssh: unable to authenticate" | chiave non autorizzata sul server o `ssh-agent` senza chiavi (`ssh-add`); controlla l'utente nel profilo |
| "HAS CHANGED" sulla chiave del server | il server ha cambiato chiave (o non e' lui): verifica l'impronta, poi togli la riga da `known_hosts` |
| tab con "!" o "x" | connessione persa o sessione terminata: Invio riattacca |
| un tab in secondo piano ha una dimensione piu' piccola sul server | si adegua appena lo si attiva |
| compilazione: `Package wayland-client was not found` | mancano i pacchetti della tabella del capitolo 1 |

## 9. Limiti noti

Su macOS la GUI non e' stata provata (cgo: va compilata su un Mac) e su Windows e' solo compilata, non eseguita. La clipboard e' provata
su X11; su Wayland usa le stesse chiamate di Gio ma non e' ancora stata verificata a mano. Provata su sway (Wayland nativo e a tasselli);
Niri e Hyprland non ancora. La directory delle sessioni si legge solo su Linux. Non c'e' ancora un tema scuro/chiaro scelto dalle
impostazioni (la GUI e' scura). Nel modo "senza server" non ci sono audit a prova di manomissione ne' autenticazione: la sicurezza e'
quella dell'account locale.


## Dimensione dell'interfaccia e DPI

I DPI dello schermo sono presi in considerazione: la GUI usa la scala del compositor su Wayland, `Xft.dpi` su X11, il DPI per
monitor su Windows e il fattore Retina su macOS. Sopra a questi, **Impostazioni → Dimensione dell'interfaccia** (60-300 %, 100 =
normale) o **Vista → Ingrandisci / Riduci l'interfaccia** regolano menu, tab e finestre di dialogo. Il carattere del terminale e'
separato (`Ctrl` `+` / `-` / `0`, `Ctrl`+rotella, o Impostazioni).

## Chiavi private

**File → Chiavi private** (o "Elenco delle chiavi…" nel dialogo Nuova sessione, che si apre sopra di esso e poi torna li') e'
un elenco ricercabile delle chiavi, con nome, tipo, impronta e "con passphrase". Sulla chiave scelta: **Usa questa chiave**
(dal dialogo Nuova sessione), **Copia la chiave pubblica** (da incollare sul server: `ptscry setup keys add UTENTE -`),
**Rinomina**, **Rimuovi** (conferma con un secondo clic). Aperto dal menu, **Usala per … → Assegna** da' la chiave scelta a un
server (Server locale, ptscry o SSH; un server SSH passa a "File di chiave"): vale dalla connessione successiva. Sotto:
**Importa da file…** e **Genera una nuova chiave…** (ed25519, con passphrase facoltativa; viene salvata anche la `.pub`).

Il **Server locale** (sotto "Questo computer") si modifica con F2 o dal menu contestuale: porta del front-end su 127.0.0.1,
chiave, descrizione, colore, Preferiti; nome e posizione restano quelli predefiniti.

### Come era prima

**File → Chiavi private** gestisce le chiavi usate per i server remoti. **Importa una chiave** apre il selettore di file di
sistema (zenity o kdialog su Linux, il pannello nativo su macOS e Windows; senza selettore si scrive il percorso a mano): la chiave
viene controllata (deve essere privata, anche con passphrase) e copiata in `~/.config/ptscry/keys` con modo 0600; l'originale non
si tocca. Nel dialogo "Nuovo tab → Un altro server" **Sfoglia** importa e seleziona la chiave in un passo, e i pulsanti con il nome
delle chiavi gia' importate la scelgono. Una chiave con passphrase la chiede alla connessione.


## Gestione ptscry

**File → Gestione ptscry** (o **Gestione ptscry…** nel menu di un server della barra laterale). In alto, accanto al titolo,
il server su cui agire (questo computer o un server ptscry; parte da quello selezionato nella barra o da quello del tab);
sotto, le schede che valgono per quel server (le altre non compaiono). Ogni scheda è una **tabella** con le azioni sulla
riga e pochi pulsanti sopra; quello che un'azione deve sapere si chiede in un piccolo modulo. Ogni pulsante, ogni
scheda e ogni indicatore ha un **tooltip** (fermo il puntatore mezzo secondo) che dice che cosa fa o che cosa significa.

**Stato del server.** Sotto le schede una barra di **indicatori** (pallino colorato e parola), verificata all'apertura,
a ogni Aggiorna e poi ogni 15 secondi, con il colore complessivo sul bordo sinistro:

| Colore | Significato |
|---|---|
| verde | attivo, risponde |
| grigio | inattivo o non raggiungibile (il monitor non gira, la porta rifiuta la connessione) |
| rosso | errore (accesso negato, autenticazione fallita, risposta d'errore) |
| arancione | sconosciuto o in verifica |

Per **questo computer** gli indicatori sono tre: *Monitor* (il socket locale, come il tuo utente), *Front-end* (la porta
SSH del profilo, di solito 127.0.0.1:2222) e *Servizio* (`systemctl is-active ptscry-monitor`); per un **server remoto**
uno, *Server*, con l'indirizzo. Il tooltip di ogni indicatore riporta il messaggio esatto del server.

**Stato delle sessioni.** Ogni riga della scheda Sessioni ha un pallino: **verde** in uso (client collegati), **blu**
staccata, **arancione** congelata, **grigio** job terminato con successo (il risultato aspetta di essere letto),
**rosso** job terminato con errore (codice diverso da 0). Il tooltip dice i dettagli (collegati, ultima attività,
codice e motivo di uscita); la legenda è in basso. I **job terminati** compaiono nell'elenco con *Risultato* (legge il
risultato e lo toglie dal server) e *Scarta*.

**Server remoti.** Su un server ptscry remoto valgono le stesse schede: le sessioni (tue e, se sei amministratore li',
di tutti), utenti, chiavi, verifiche e Sostituisci il monitor passano via SSH con le credenziali del profilo, e decide il
monitor remoto, come se lavorassi su quel computer. L'amministrazione (`admin`, `check`, `config`, `audit-verify`)
funziona solo se il profilo entra con un **ssh normale, con una shell**: il front-end SSH di ptscry e il login ristretto
(`ForceCommand ptscry login`) la rifiutano per progetto (chi ruba la chiave di un amministratore non amministra ptscry
dalla rete) e la GUI lo dice. Il TOTP (segreti scritti da root) e il servizio systemd restano solo per questo computer.

| Scheda | Tabella e azioni | Dove vale |
|---|---|---|
| Sessioni | sessione, stato, cartella; sulla riga **Apri** (in una scheda), **Stato**, **Risultato** (di un job), **Congela/Scongela**, **Termina**. Sopra: **+ Nuova sessione** (con "Aprila subito in una scheda"), **Esegui un job** (nome e comando in un modulo). Con un monitor (locale o remoto) **Le mie / Di tutti**: tutte le sessioni del server (utente, sessione, collegati, creata, comando) con **Termina** e **Ferma l'host** dell'utente | ovunque; *Di tutti* con root, `admin_root_groups` o `admin_group` |
| Utenti | utente, ruolo, numero di chiavi, note; sulla riga **Chiavi** (apre la scheda Chiavi su di lui), **Rendi/Togli admin**, **TOTP** (nuovo segreto), **Verifica** (`check -u`), **Togli**. Sopra: **+ Aggiungi utente** (con "anche amministratore") | server locale o remoto (TOTP solo locale) |
| Chiavi | l'utente in alto; #, tipo, impronta, commento; **Rimuovi** sulla riga. Sopra: **+ Da file .pub** (letto qui), **+ Incolla** (una riga di authorized_keys), **+ Dal suo ~/.ssh/authorized_keys** | server locale o remoto |
| Sistema | riquadri: **Controlli** (Verifica l'installazione, Configurazione in uso, Verifica l'audit), **Host** (Avvia, Ferma), **Front-end SSH** (Porta e indirizzi: `frontend_listen`, con la porta, "tutti gli indirizzi" oppure le schede di rete e gli indirizzi del server da spuntare e altre voci a mano; legge `admin setup frontend show`, scrive con `admin setup frontend listen` dopo una conferma), **Monitor** (Sostituisci il monitor: `admin reexec`), **Servizio ptscry-monitor** (Stato, Avvia, Rileggi la configurazione, Riavvia, Ferma; senza root con `pkexec`) | ognuno dove ha senso |

Utenti e chiavi passano da `ptscry admin setup` senza sudo (MANUALE.md, "Senza sudo, per gli amministratori").

**Risultati.** Un **errore** apre una finestra con il messaggio del comando (e il comando, da copiare); un'azione che
produce qualcosa da leggere (Stato, Verifica, Configurazione, TOTP...) apre una finestra con il testo; un'azione riuscita
è un avviso in basso e finisce nel pannello Attività. Le azioni rosse fermano o cancellano qualcosa e chiedono conferma
dicendo cosa succede e dove; dopo ogni modifica la tabella e la barra laterale si aggiornano da sole.

**Verifica l'installazione** (`ptscry check`) per le sessioni senza server controlla un'installazione per un solo utente:
binario e configurazione possono essere dell'utente (installazione in `~/.local`), purché nessun altro possa modificarli;
poi la cartella delle sessioni (0700), l'host e il registro di audit (dell'utente, senza la catena di hash del monitor di
root).

## Prestazioni e componenti modificati

Con molto output (`cat` di un file grande, `seq 1 1000000`) l'emulatore e' il collo di bottiglia: lo scorrimento copiava ogni cella
di ogni riga a ogni riga stampata. La GUI usa percio' una copia patchata di `charmbracelet/ultraviolet` (`gui/third_party/ultraviolet`,
licenza originale inclusa; modifica: lo scorrimento sposta le righe invece di copiare le celle, 5 volte piu' veloce) e passa
l'output all'emulatore a pezzi da 4 KB, cosi' la finestra e i tasti restano reattivi anche durante un flusso continuo.

Anche il server ha ora una tolleranza: se un client e' momentaneamente piu' lento dell'output (un `cat` enorme), la shell aspetta fino a
5 secondi invece di scollegarlo subito con "client too slow"; un client fermo piu' a lungo viene comunque staccato.

**Tasti Ctrl.** Nel profilo "senza server" la GUI avvia il client con `PTSCRY_NO_PREFIX=1`: il prefisso di distacco (Ctrl-B, o quello di
`client.conf`) non intercetta nulla e tutti i tasti (Ctrl+A, Ctrl+B, Ctrl+E...) vanno alla shell. Il distacco e' `Ctrl+Maiusc+D`.
