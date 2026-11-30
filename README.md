# ptscry - Guido Cauli <guido.cauli@gmail.com>

Sessioni PTY persistenti e **auditate**: detach, reattach, replay dell'output, registrazione delle sessioni e
registro di audit con manomissioni **rilevabili**. Nome: **pt**(y) + **scry** (divinare, osservare a distanza).

## ptscry e le norme ISO/IEC 27000: che cosa fa e che cosa non fa

**1. Natura e limiti di questa nota.**
- **ptscry non è "certificato" né "conforme" a ISO/IEC 27001, e nessun software può esserlo.**
  - La norma ISO/IEC 27001:2022 stabilisce i requisiti di un *sistema di gestione* della sicurezza delle informazioni (ISMS).
  - La certificazione la rilascia un organismo di certificazione a un'organizzazione, per il campo di applicazione del suo ISMS.
- ptscry è una **misura tecnica**. Un'organizzazione può sceglierla, nella propria valutazione e nel proprio trattamento del rischio (punti 6.1.2 e 6.1.3 della norma), per attuare *in parte* alcuni controlli dell'Appendice A.
  - L'Appendice A conta 93 controlli in quattro temi.
  - La scelta, la sua giustificazione e i limiti accettati vanno nella Dichiarazione di Applicabilità (SoA).
  - Le indicazioni di attuazione dei controlli sono in ISO/IEC 27002:2022.
- Le affermazioni che seguono riguardano la versione 0.7.6. Il **sigillo** e la **seconda copia** del registro esistono solo dalla 0.7.6 e sono indicati come tali. Le affermazioni sono state verificate sul codice sorgente e, dove indicato, da test automatici che chiunque può rieseguire (`tests/`, `make test`, `make e2e`). I controlli sono citati con numero e titolo dell'edizione 2022.
- Questa nota **non è un parere legale** e non sostituisce la valutazione del responsabile della sicurezza, del DPO o di un consulente.

**2. Che cosa fa, controllo per controllo** (dettagli tecnici in [docs/ISO27001.md](docs/ISO27001.md)).

| Controllo (Appendice A, 2022) | Che cosa fa ptscry | Fin dove arriva |
|---|---|---|
| **5.15** Controllo degli accessi; **5.18** Diritti di accesso | Ammette solo i membri di `access_group` non esclusi (`enabled = no`). L'identità del chiamante la dà il kernel (`SO_PEERCRED`), non il client. La policy si riapplica alle sessioni in corso a ogni ricarica e almeno una volta al minuto: chi perde il diritto vede chiuse le sessioni (`policy_revoked`). | Non impedisce gli accessi al sistema che non passano da ptscry. Per imporlo servono la modalità bastion (`ForceCommand ptscry login`) e la chiusura degli altri accessi. Le sessioni personali (senza server) non passano dal monitor. |
| **8.2** Diritti di accesso privilegiati | Solo il monitor gira come root; host e shell girano con l'uid dell'utente. Ci sono due livelli di amministrazione: root e `admin_root_groups`; `admin_group` con limiti (niente account di sistema né root, niente nomina di amministratori). Ogni operazione è registrata. | Non limita ciò che l'utente fa *dentro* la propria sessione (compreso `sudo`). Con `admin_setup = keys`, `admin_group` può assegnare chiavi del front-end ed entrare come altri utenti non di sistema: va scelto con la fiducia che si dà a `sudo` ([docs/REDTEAM.md](docs/REDTEAM.md), R3). |
| **8.5** Autenticazione sicura | Dietro OpenSSH autentica sshd: in `contrib/` ci sono profili con certificati a breve durata, FIDO2 `verify-required` e TOTP. `ptscry check -u` verifica la configurazione *effettiva*. Con il front-end integrato si accettano solo chiavi ed25519 o FIDO2 (con presenza e verifica dell'utente) e certificati. Il TOTP lo verifica il monitor: codice monouso, blocco di 15 minuti dopo 5 errori. | Se sshd accetta la sola password ptscry non lo impedisce (`check` lo segnala come CRIT). La configurazione d'esempio del front-end parte con la sola chiave: FIDO2, TOTP e CA vanno attivati (`check` li segnala). Blocchi e anti-replay del TOTP sono in memoria e si azzerano al riavvio. |
| **8.15** Registrazione (logging) | Il registro lo scrive solo il monitor (root): JSON, un evento per riga, con numero di sequenza, orario UTC e SHA-256 del record precedente. Ogni record è scritto su disco (`fsync`) e copiato su syslog (`authpriv`). L'identità registrata (uid, login uid, sessione di audit) viene dal kernel. Cancellazioni, modifiche e riordini fatti senza ricalcolare la catena si rilevano con `ptscry audit-verify` (test in `tests/e2e_managed.py`). Se il registro non è scrivibile, il monitor non parte e rifiuta ogni nuova richiesta; alla ripresa scrive gli eventi in sospeso senza buchi nella catena e lo annota (`audit_delayed_records`). **Sigillo** (dalla 0.7.6, facoltativo, `ptscry audit-seal-init`): ogni record porta l'epoca e un HMAC-SHA256 con la chiave di quell'epoca. La chiave cambia a ogni epoca (15 minuti, configurabile) con una funzione a senso unico; sul server resta solo quella corrente. La prima chiave, che serve a verificare, viene stampata una sola volta e non resta sul server. `audit-verify -k` rileva le alterazioni, le rimozioni dal mezzo, i riordini e i record retrodatati delle epoche passate, anche se chi le fa è diventato root e ha ricalcolato la catena (test in `audit_extras_test.go` e `tests/e2e_audit_seal.py`). | Senza sigillo la catena non ha una chiave segreta: chi ottiene root la riscrive in modo coerente. Anche con il sigillo restano possibili, a chi è root: cancellare il registro o la sua parte finale; scrivere record falsi dal momento della compromissione; alterare i record dell'epoca in corso. La tolleranza sugli orari è di 5 minuti al massimo (metà epoca se più corta). Una chiave sovrascritta può restare leggibile con un'analisi forense del disco. Il sigillo è **simmetrico**: chi possiede la chiave di verifica potrebbe anche creare sigilli validi, quindi non dimostra da solo *chi* ha scritto un record e la chiave va custodita come una password. I record scritti in ritardo dopo un guasto del disco possono risultare fuori dalla loro epoca: lo segnala `audit_delayed_records`. Le sessioni già aperte continuano durante un errore di scrittura; gli eventi in eccesso sulla coda sono persi, ma la perdita è registrata (`audit_events_lost`). |
| **8.16** Attività di monitoraggio | Eventi strutturati pronti per un SIEM: accessi negati, limiti, sessioni, amministrazione, tentativi falliti sul front-end, revoche. Configurazioni per Wazuh ed Elastic in [docs/SIEM.md](docs/SIEM.md). | Correlazione, soglie e allarmi sono compito del SIEM e delle procedure dell'organizzazione. |
| **5.28** Raccolta di evidenze; **5.33** Protezione delle registrazioni | Registrazioni delle sessioni in formato asciicast (`record = output` o `all`), scritte dal monitor: root, 0600, in una directory 0700. Se la registrazione richiesta non si apre, la sessione non parte. La rotazione del registro non spezza la catena. La configurazione predefinita (`contrib/`) conserva il registro 104 settimane e le registrazioni 365 giorni. **Seconda copia del registro** (dalla 0.7.6, facoltativa, `audit_backup_dir`): gli stessi record, byte per byte, in un'altra posizione, a segmenti che non vengono mai riaperti in scrittura. Ogni segmento completato viene riletto dallo storage; il suo SHA-256 è scritto accanto (`NOME.sha256`) e nel registro principale (`audit_backup_segment`), e i due file sono resi di sola lettura. Dopo un riavvio o un guasto la copia riprende senza duplicati; un buco è registrato (`audit_backup_lost`, `audit_backup_gap`). Con `audit_backup_required = yes`, finché la copia non riesce, il monitor rifiuta le nuove richieste. `ptscry audit-verify -k CHIAVE DIRECTORY` verifica segmenti, hash e sigilli (test in `audit_extras_test.go` e `tests/e2e_audit_seal.py`). | L'idoneità come prova dipende dalla catena di custodia e dalle procedure dell'organizzazione, non dal solo software. Registro, copia e registrazioni **non sono cifrati** a riposo. La seconda copia è *esterna* e *non modificabile* solo se lo è lo storage su cui la si mette: su un file system normale root rimette la scrittura con `chmod`; su storage WORM (per esempio SmartLock in modalità compliance) la sola lettura lo rende definitivo. ptscry non verifica quale dei due sia. Le registrazioni delle sessioni non hanno né sigillo né seconda copia. |
| **5.34** Privacy e protezione dei dati personali | La registrazione è disattivata per impostazione predefinita (`record = off`). `record = all` registra anche la tastiera, e quindi può contenere password: il file di configurazione lo dice. | Registro e registrazioni sono dati personali: base giuridica, informativa e tempi di conservazione spettano al titolare (§ 4). |
| **8.6** Gestione della capacità; **8.9** Gestione della configurazione | Limiti per utente e globali, durata massima, inattività, rate limit, tetto alle registrazioni. Il monitor rifiuta programma e configurazione scrivibili da altri che root; una configurazione errata è rifiutata alla ricarica. | Non limita CPU e memoria dei processi dell'utente: per quello servono `pam_limits` e i cgroup del sistema. |
| **8.17** Sincronizzazione degli orologi | Gli orari sono in UTC; `ptscry check` verifica che l'orologio sia sincronizzato (NTP). | La sincronizzazione la fa il sistema, non ptscry. |
| **8.24** Uso della crittografia | SHA-256 per la catena; HMAC-SHA256 con chiavi a evoluzione unidirezionale per il sigillo (0.7.6); per il front-end SSH solo curve25519, chacha20-poly1305 o AES-GCM e chiavi ed25519 (anche FIDO2 `sk-ssh-ed25519`). Lo stato del sigillo deve essere di root, 0600, in una directory 0700 (il monitor rifiuta altrimenti); il percorso predefinito, `/var/lib/ptscry`, è fuori dalla directory del registro, che il gruppo `audit_group` può leggere. | La custodia della chiave di verifica (dove sta, chi la usa, come si recupera) è una misura organizzativa dell'utente, non di ptscry. |
| **8.20** Sicurezza delle reti | Il monitor non apre porte di rete. Il front-end, se attivato, è un processo separato e senza privilegi, confinato da seccomp (solo x86-64), con limiti di frequenza e senza inoltri di porte, X11 o agent. | Con il front-end attivo c'è una porta TCP esposta: firewall e segmentazione restano necessari. |

**3. Che cosa ptscry non fa.**
- Non sostituisce le misure organizzative: politica degli accessi, revisione periodica dei diritti, conservazione e riesame dei registri, gestione degli incidenti.
- Non garantisce da sé che una copia sia fuori dal computer e immodificabile. Il syslog e la seconda copia (0.7.6) vanno dove li manda la configurazione: un collettore remoto, un'esportazione NFS di un altro sistema o uno storage WORM, sotto il controllo di persone diverse dagli amministratori del server.
- Non controlla le attività svolte fuori dalle proprie sessioni.
- I rischi residui sono documentati in [docs/REDTEAM.md](docs/REDTEAM.md) (cap. 5) e in [docs/ISO27001.md](docs/ISO27001.md) (cap. 5).

**4. Ordinamento italiano: punti da verificare con il DPO e con un consulente del lavoro.**
- **Amministratori di sistema.** Il provvedimento generale del Garante del 27 novembre 2008 (modificato il 25 giugno 2009) chiede la registrazione degli accessi logici degli amministratori di sistema.
  - Le registrazioni devono essere complete e inalterabili, con integrità verificabile, riferimenti temporali e descrizione dell'evento, e vanno conservate almeno sei mesi.
  - Resta applicabile in quanto compatibile con il GDPR (art. 22, c. 4, D.Lgs. 101/2018).
  - ptscry registra con data, ora e descrizione gli accessi e le sessioni che passano da esso. Gli accessi che non passano da ptscry non li registra.
  - Gli amministratori registrati sono spesso root sullo stesso server: la tutela del registro va valutata proprio nei loro confronti.
    - Sul solo server il sigillo (0.7.6) rende *verificabile* l'integrità del passato, ma non impedisce di cancellare il registro.
    - L'inalterabilità in senso proprio richiede una copia fuori dal loro controllo: syslog verso un collettore di altri, oppure `audit_backup_dir` su storage WORM (controlli 8.15 e 5.33).
    - La conservazione per almeno sei mesi va impostata nella rotazione (predefinita 104 settimane) e sullo storage della copia.
- **Lavoratori.** Registrare le sessioni di lavoratori dipendenti può costituire controllo a distanza dell'attività (art. 4 della L. 300/1970). In tal caso possono servire un accordo sindacale o l'autorizzazione dell'Ispettorato.
  - Servono comunque un'informativa adeguata (art. 4, c. 3, L. 300/1970; artt. 13 e 14 GDPR) e, se ne ricorrono i presupposti, una valutazione d'impatto (art. 35 GDPR).

Versione 0.7.6 (GUI 0.9.4): sigillo forward-secure dell'audit (`audit-seal-init`, `audit-verify -k`) e seconda copia a segmenti con SHA-256 (`audit_backup_dir`); file PAM scritto per la distribuzione (anche Arch, openSUSE, Alpine); introduzione sulle norme ISO/IEC 27000. Dalla 0.7.5 (GUI 0.9.3): server solo di sistema, client e sessioni personali per l'utente; `install.sh` con procedura guidata e disinstallazione del server (`--uninstall-server`); Gestione ptscry piu' semplice e anche per i server remoti; `admin reexec` con esito. Dalla 0.7.4: al Server locale si assegnano porta e chiave privata, e dall'elenco delle chiavi si da' una chiave a qualunque server. Dalla 0.7.3: analisi red team con correzioni (`docs/REDTEAM.md`), `admin_root_groups`, pacchetti raccolti per sistema con una directory per architettura e GUI anche per Linux arm64. Dalla 0.7.2: la finestra della GUI come quella di RexDesk (barra dei server con gruppi, Preferiti e sessioni, import da RexDesk e ~/.ssh/config, Benvenuto, pannello Attività, impostazioni a schede) e Gestione ptscry riorganizzata. Dalla 0.7.1: cursore dei terminali come lo chiede il programma, Niri. Dalla 0.7.0: comandi stile tmux/zellij (`rename`, `notify`, `send-keys`, layout salvati sul server, tasti `Ctrl-B s ( ) L c $ f m w`), pannelli nella GUI 0.8.0 e su terminale con **ptscry-tui**. Modalita' di produzione con **monitor root + host per utente**, dietro OpenSSH oppure con il **front-end SSH integrato** (processo non privilegiato confinato da seccomp, FIDO2 + certificati a breve durata + TOTP, `docs/MANUALE.md` 3.5). Le shell
nascono da un **launcher root con sessione PAM** (`pam_loginuid`, `pam_limits`, HBAC FreeIPA sul servizio `ptscry`).
Dalla 0.6.0 il prefisso e' Ctrl-B (configurabile). Dalla 0.5: `ptscry run [-d]`/`wait`/`status` (job con exit code), limiti per utente con blocchi `Match` e `rate_limit`.
Manuale di amministrazione (installazione, scenari, **audit: conservazione e analisi**) in
[docs/MANUALE.md](docs/MANUALE.md); man page: `man ptscry`, `man ptscry.conf`.
Integrazione con Wazuh ed Elastic/Kibana: [docs/SIEM.md](docs/SIEM.md).
Modello di sicurezza e mappatura ISO/IEC 27001:2022 in [docs/ISO27001.md](docs/ISO27001.md).
Analisi red team (attacchi eseguiti, problemi corretti, rischi residui): [docs/REDTEAM.md](docs/REDTEAM.md).

## In breve

- `ptscry new -A -n main`: crea o riattacca la sessione `main` (come `tmux new-session -A -s main`).
  Detach: **Ctrl-B** poi **d** (come tmux; `Ctrl-B Ctrl-B` invia un Ctrl-B letterale; il tasto si cambia, vedi sotto). Piu' sessioni per utente; limite `max_sessions` per utente/gruppo,
  oppure `unlimited`.
- **Autenticazione forte** = quella di sshd (certificati SSH a breve durata, FIDO2 `verify-required`,
  TOTP via PAM, FreeIPA/HBAC): configurazioni pronte in `contrib/sshd_config.d`, verifica con
  `ptscry check`. ptscry non reimplementa l'autenticazione.
- **Audit** scritto solo dal monitor (root): JSON con numero di sequenza e hash del record
  precedente, `ptscry audit-verify`, copia su syslog per l'inoltro fuori host. Se l'audit non e' scrivibile il monitor
  rifiuta le nuove richieste. Dalla 0.7.6:
  - **sigillo forward-secure** (`ptscry audit-seal-init`, verifica con `audit-verify -k`): chi diventa root non puo'
    piu' alterare senza farsi scoprire i record gia' scritti;
  - **seconda copia** a segmenti con SHA-256 (`audit_backup_dir`), adatta a storage WORM.

  Procedure nel manuale, cap. 6.5.
- **Registrazioni** asciicast v2 scritte dal monitor (root:root 0600), mai dall'utente.
- Modalita' **bastion**: `ForceCommand ptscry login` confina un gruppo dentro ptscry.

## Interfaccia grafica (ptscry-gui)

Multiplexer grafico di sessioni con tab: terminale accelerato, Wayland nativo e X11 (anche su Niri, Hyprland e Sway), Windows e
macOS; finestra come quella di RexDesk (barra dei server con gruppi, Preferiti, colori e sessioni di ogni server, import da
RexDesk e da `~/.ssh/config`, pagina di benvenuto, pannello Attività, impostazioni a schede); scrollback regolabile o illimitato, workspace con nome, gestore delle sessioni (elenco, sola lettura, termina), directory e
variabili d'ambiente per sessione, menu contestuale e clipboard di sistema. Si usa con le **sessioni personali** di questo computer
(senza server, nessun root), sul server di questo computer (front-end `127.0.0.1:2222`) o su un server remoto.
Il **server ptscry e' solo di sistema** (lo installa e lo amministra root); un utente installa client e sessioni personali
in `~/.local/bin` senza toccarlo (MANUALE.md 1.1). Moduli e sorgenti in `gui/`, manuale in
[docs/GUIDA-GUI.md](docs/GUIDA-GUI.md) (guida all'uso), [docs/GUI.md](docs/GUI.md) (riferimento), `man ptscry-gui`, compilazione con `./build-gui.sh` (o `make gui`, `make gui-dist`, `make gui-test`).
Dipendenze di compilazione su Linux (Debian/Ubuntu, RedHat, Arch) nel capitolo 1 del manuale e nell'intestazione dello script.
Dalla 0.8.0 ogni tab si divide in **pannelli** (anche su server diversi), con input sincronizzato, zoom, disposizioni pronte e
disposizioni salvate sul server.

## Pannelli su terminale (ptscry-tui, dalla 0.7.0)

`ptscry tui [sessione...]`, `ptscry attach -l DISPOSIZIONE` o `ptscry-tui -H server`: pannelli come in tmux su un terminale di
testo (Linux e macOS), ogni pannello una sessione ptscry; copy mode con ricerca e OSC 52, mouse, barra di stato, stesse
disposizioni della GUI. Modulo a parte in `tui/` (il binario del server non contiene un emulatore di terminale); `man ptscry-tui`.

## Client per macOS e Windows (0.6.1)

`ptscry -H utente@server[:2222] [comando]` (macOS, Windows e Linux): client statico verso il front-end SSH, con chiavi
da ssh-agent (anche FIDO2), certificati, TOTP, verifica della chiave del server e riconnessione automatica.
`make dist` produce i binari in `dist/`. Vedi `docs/MANUALE.md` 3.6 e `contrib/client.conf`.

## Installazione

Pacchetti del server (`./build-server.sh`, in `dist-server/`): `sudo apt install ./ptscry_*.deb` oppure
`sudo dnf install ./ptscry-*.rpm`; poi `/etc/ptscry/ptscry.conf`, `usermod -aG ptscry UTENTE`,
`systemctl enable --now ptscry-monitor`, `ptscry check` (manuale 2.1). Il pacchetto della GUI (`ptscry-gui`, deb/rpm)
contiene anche il server e prende il posto del pacchetto `ptscry`. Dai sorgenti:

    make build        # cgo: necessario per utenti FreeIPA/SSSD (NSS)
    sudo make install # binario, config di esempio, unit systemd, logrotate, tmpfiles
    sudoedit /etc/ptscry/ptscry.conf
    # make install crea i gruppi ptscry e ptscry-admins se non esistono (anche in FreeIPA); poi:
    sudo usermod -aG ptscry UTENTE            # chi puo' usare ptscry; gli admin anche in ptscry-admins
    # make install imposta anche kernel.yama.ptrace_scope = 1 (persistente) e fa daemon-reload; poi:
    sudo make enable                          # abilita e avvia il monitor (o: sudo make install ENABLE=1)
    sudo ptscry check

## Comandi

    ptscry new [-d] [-A] [-n nome] [comando...]   crea (e attacca) una sessione
    ptscry attach [-r] [-c] [nome]                attacca (-r sola lettura, -c crea se manca)
    ptscry list | kill <nome> | freeze <nome> | thaw <nome> | stop | config | version
    ptscry admin list | kill <utente> <sessione> | stop <utente>     (root o admin_group)
    ptscry audit-verify [file...]    verifica la catena (piu' file = rotazione, in ordine)
    ptscry check [-u utente]         controlla la distribuzione e un utente (default: tu); vecchio nome: doctor
    ptscry monitor [-c file]         il monitor (servizio systemd)
    ptscry login [-n nome]           ForceCommand di sshd
    ptscry totp-init [-f] utente     registra il TOTP di un utente (front-end SSH)

## Configurazione

`/etc/ptscry/ptscry.conf`, sezioni `[global]`, `[group:X]`, `[user:X]` applicate in
quest'ordine; chiavi sconosciute = errore; il file deve essere di root e non scrivibile da altri.
Riferimento completo e commentato in `contrib/ptscry.conf`:
`access_group`, `admin_group`, `enabled`, `session_lifecycle` (`exit_on_last_shell` |
`persistent_per_user`), `max_sessions` (N | `unlimited`), `idle_timeout`, `max_lifetime`,
`replay_bytes`, `shell`, `allow_command`, `record` (`off` | `output` | `all`), `record_max_bytes`,
`max_total_sessions`, `pam_service`, `frontend*`, `audit_log`,
`audit_syslog`, `record_dir`, `monitor_socket`.

## Architettura

Il monitor (root) autentica i client con `SO_PEERCRED`, applica la policy, avvia **un host per
utente** con le credenziali dell'utente e un ambiente pulito su un canale privato (socketpair
ereditato), e gli **passa la connessione del client** (`SCM_RIGHTS`): non e' mai nel percorso dei
dati. L'host e' non-dumpable (niente ptrace, niente `/proc/PID/mem`), tiene la PTY e il buffer di
replay, e invia al monitor eventi e registrazione; l'identita' negli eventi la scrive il monitor.
Se il canale col monitor cade, l'host termina le sessioni (nessuna sessione senza audit).

La modalita' *standalone* (`PTSCRY_STANDALONE=1`, host avviato dall'utente, audit scritto
dall'utente) resta solo per sviluppo e uso senza privilegi: **non** e' a prova di manomissione.

## Test

    make test    # gofmt, vet, test unitari
    make e2e     # pseudoterminali reali; la parte "managed" va eseguita come root

## Limiti e prossimi passi

Elencati con precisione in docs/ISO27001.md (sez. 5). I principali: i processi che escono dal
gruppo di processi con `setsid` (demoni) sopravvivono alla chiusura della sessione (serve uno scope
`pam_systemd`, non ancora provato); niente utmp/wtmp; riavviare il monitor (`systemctl restart`) termina le sessioni, mentre `ptscry admin reexec` lo sostituisce sul posto senza chiuderle (0.5.4);
solo Linux; non ancora provato con utenti FreeIPA reali.
Dalla 0.5.3 il front-end e' confinato da seccomp (x86-64); dalla 0.5.4 il monitor si aggiorna sul posto senza chiudere le sessioni.

## Struttura del codice (dalla 0.6.0)

Un solo modulo, un solo `package main`, separato per piattaforma con i build tag:

- **Comune a tutte le piattaforme** (compila statico, senza cgo, su Linux, macOS e Windows): `version.go`,
  `keys.go` (prefisso, `client.conf`, filtro dei tasti), `keys_unix.go` / `keys_windows.go` (controllo del file),
  `main_other.go` (punto d'ingresso dei sistemi diversi da Linux).
- **Client remoto** (`remote.go`, `agent_client.go`, `knownhosts.go`, `term_unix.go`, `term_windows.go`): dalla 0.6.1, statico e senza cgo su Linux, macOS e Windows.
- **`tui/`** (modulo `ptscry/tui`, Linux e macOS): ptscry-tui, pannelli su terminale (ultraviolet + x/vt, creack/pty).
- **`gui/`** (modulo `ptscry/gui`): ptscry-gui.
- **Solo Linux** (`//go:build linux`): tutto il resto, cioe' client locale, monitor, host, launcher PAM, front-end SSH,
  seccomp, audit. `make cross` verifica che la parte comune compili per macOS e Windows.

## Release

`git tag vX.Y.Z && git push origin vX.Y.Z` (o **Actions → release → Run workflow**) avvia `.github/workflows/release.yml`:
compila su GitHub server (deb/rpm/tar amd64 e arm64), GUI (Linux, setup Windows amd64/arm64, dmg macOS) e sorgenti, e li
allega a una **bozza** di release, da pubblicare a mano. Le note vengono da `docs/release-notes/<tag>.md`.

## Licenza ed esclusione di responsabilita'

Copyright (C) 2026 Guido Cauli <guido.cauli@gmail.com>. ptscry, ptscry-gui e ptscry-tui sono software libero
sotto **GNU Affero General Public License v3.0 o successiva** ([LICENSE](LICENSE)): chi distribuisce una versione
modificata, o la offre come servizio in rete, deve pubblicarne il sorgente con la stessa licenza.

Il software e' fornito **"cosi' com'e'", senza alcuna garanzia**: l'autore non risponde di danni di alcun tipo
derivanti dal suo uso (compresi perdita di dati, interruzioni di servizio, violazioni della sicurezza). Installazione,
configurazione, uso in produzione e verifica di sicurezza e conformita' sono responsabilita' di chi lo gestisce.
Testo completo, versione inglese e componenti di terzi in [NOTICE.md](NOTICE.md).
Sorgente (anche per la sezione 13 della AGPL, uso via rete): <https://github.com/guidocauli/ptscry>.
