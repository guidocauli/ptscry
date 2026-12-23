# ptscry - Guido Cauli <guido.cauli@gmail.com>

Sessioni di terminale **persistenti e auditate** per server Linux: ci si stacca e ci si ricollega (anche da un altro
computer) ritrovando la sessione; ogni accesso e ogni sessione sono scritti da un processo di root in un registro di audit
con manomissioni rilevabili, e le sessioni possono essere registrate. Con un client grafico (ptscry-gui: Linux, Windows,
macOS), uno su terminale (ptscry-tui) e uno a riga di comando. Nome: **pt**(y) + **scry** (osservare a distanza).

Versione corrente: **0.7.11** (GUI 0.9.9, TUI 0.7.11). Le note di ogni versione sono al cap. 7.
Manuale: [docs/MANUALE.md](docs/MANUALE.md) · GUI: [docs/GUIDA-GUI.md](docs/GUIDA-GUI.md), [docs/GUI.md](docs/GUI.md) ·
sicurezza: [docs/ISO27001.md](docs/ISO27001.md), [docs/REDTEAM.md](docs/REDTEAM.md) · SIEM: [docs/SIEM.md](docs/SIEM.md) ·
`man ptscry`, `man ptscry.conf`, `man ptscry-gui`, `man ptscry-tui`.

**Indice**: 1. Che cosa fa (tecnicamente; sul piano normativo) · 2. Che cosa non fa · 3. Installazione · 4. Uso ·
5. Architettura · 6. Test e release · 7. Note di versione · 8. Licenza

## 1. Che cosa fa

### 1.1 Capacità tecniche

**Sessioni**
- Sessioni di terminale che sopravvivono alla disconnessione: `ptscry new -A -n main` crea o riattacca (come
  `tmux new -A`); stacco con **Ctrl-B d** (prefisso configurabile); al ricollegamento l'output recente viene ripetuto.
  Più sessioni per utente, anche in sola lettura per un secondo client.
- Job staccati con il loro codice di uscita (`ptscry run -d`, `wait`, `status`); comandi stile tmux/zellij
  (`rename`, `notify`, `send-keys`, disposizioni dei pannelli salvate sul server); congelamento (`freeze`/`thaw`).
- **Sessioni personali** senza server e senza root (installazione per l'utente): persistenti come le altre, ma il loro
  registro è dell'utente e non ha valore di audit.

**Server di sistema** (lo installa e lo gestisce root)
- Un **monitor** di root identifica ogni client dal kernel (`SO_PEERCRED`), applica la configurazione e avvia per ogni
  utente un **host** con i suoi privilegi; le shell nascono da un **launcher** con una sessione **PAM** completa
  (`pam_loginuid`, `pam_limits`, HBAC di FreeIPA sul servizio `ptscry`).
- Accesso con **OpenSSH** (anche in modalità *bastion*, `ForceCommand ptscry login`, che confina un gruppo dentro
  ptscry) oppure con il **front-end SSH integrato**: processo separato senza privilegi, confinato da seccomp (x86-64),
  con chiavi ed25519 o FIDO2, certificati a breve durata e TOTP verificato dal monitor; in ascolto su tutti gli
  indirizzi o solo su quelli e sulle schede di rete scelti (`frontend_listen`, anche dalla GUI).
- Politica per utente e gruppo (`access_group`, `enabled`, limiti di sessioni, inattività, durata massima, comandi
  consentiti), riapplicata alle sessioni in corso almeno una volta al minuto.
- Amministrazione senza sudo per i gruppi delegati (`admin_group`, `admin_root_groups`): sessioni di tutti, utenti,
  chiavi del front-end; **aggiornamento del monitor senza chiudere le sessioni** (`ptscry admin reexec`).
- `ptscry check` verifica installazione, configurazione, sshd, PAM, audit e un utente, con il riferimento al controllo
  ISO 27001 di ogni riga.

**Audit e registrazioni**
- Registro JSON scritto solo dal monitor: numero di sequenza, orario UTC, identità dal kernel, SHA-256 del record
  precedente (catena), `fsync` a ogni record, copia su syslog per l'inoltro fuori dal server. Senza registro il monitor
  non parte; se la scrittura fallisce rifiuta le nuove richieste.
- **Sigillo forward-secure** (dalla 0.7.6): HMAC con una chiave che cambia ogni 15 minuti; sul server resta solo quella
  corrente, la chiave di verifica sta fuori. `ptscry audit-verify -k` rileva alterazioni, rimozioni, riordini e record
  retrodatati delle epoche passate, anche se fatti da chi è diventato root.
- **Seconda copia** del registro (dalla 0.7.6) in un'altra posizione (altro disco, NFS, storage WORM come PowerScale
  SmartLock), a segmenti riletti dallo storage, con il loro SHA-256 accanto e nel registro principale.
- **Registrazione delle sessioni** (asciicast v2) scritta dal monitor, solo root la legge; se la registrazione richiesta
  non si apre la sessione non parte.

**Client**
- **ptscry-gui** (Linux Wayland/X11, Windows, macOS): tab e pannelli (anche su server diversi, con input sincronizzato),
  barra dei server con gruppi e Preferiti, import da RexDesk e `~/.ssh/config`, chiavi private, **Gestione ptscry** per
  sessioni, utenti, chiavi e sistema, anche su server remoti.
- **ptscry-tui**: pannelli su un terminale di testo (Linux, macOS), copy mode, mouse, stesse disposizioni della GUI.
- **ptscry -H**: client a riga di comando (Linux, macOS, Windows) verso il front-end o via ssh, con ssh-agent (anche
  FIDO2), certificati, TOTP, verifica della chiave del server e riconnessione automatica.

**Installazione**
- Pacchetti deb/rpm (amd64, arm64), tar.gz con `install.sh` (procedura guidata, server di sistema o installazione per
  l'utente, disinstallazione anche del server), installer Windows, dmg per macOS. Il file PAM è scritto per la
  distribuzione in uso.

### 1.2 Profilo normativo (ISO/IEC 27000 e ordinamento italiano)

**Natura di questa sezione.**
- **ptscry non è "certificato" né "conforme" a ISO/IEC 27001, e nessun software può esserlo.**
  - ISO/IEC 27001:2022 stabilisce i requisiti di un *sistema di gestione* della sicurezza delle informazioni (ISMS).
  - La certificazione la rilascia un organismo di certificazione a un'organizzazione, per il campo di applicazione del suo ISMS.
- ptscry è una **misura tecnica**. Un'organizzazione può sceglierla, nella propria valutazione e nel proprio trattamento del rischio (punti 6.1.2 e 6.1.3), per attuare *in parte* alcuni controlli dell'Appendice A (93 controlli in quattro temi).
  - La scelta, la sua giustificazione e i limiti accettati vanno nella Dichiarazione di Applicabilità (SoA).
  - Le indicazioni di attuazione sono in ISO/IEC 27002:2022.
- Le affermazioni riguardano la versione 0.7.11. Sono verificate sul codice e, dove indicato, da test automatici che chiunque può rieseguire (`tests/`, `make test`, `make e2e`). I controlli sono citati con numero e titolo dell'edizione 2022.
- Non è un parere legale e non sostituisce la valutazione del responsabile della sicurezza, del DPO o di un consulente.
- **Che cosa ptscry *non* fa per gli stessi controlli è al cap. 2.2**: le due parti vanno lette insieme.

**Che cosa fa, controllo per controllo** (dettagli in [docs/ISO27001.md](docs/ISO27001.md)):

| Controllo (Appendice A, 2022) | Che cosa fa ptscry |
|---|---|
| **5.15** Controllo degli accessi; **5.18** Diritti di accesso | Ammette solo i membri di `access_group` non esclusi (`enabled = no`). L'identità del chiamante la dà il kernel (`SO_PEERCRED`), non il client. La policy si riapplica alle sessioni in corso a ogni ricarica e almeno una volta al minuto: chi perde il diritto vede chiuse le sessioni (`policy_revoked`). |
| **8.2** Diritti di accesso privilegiati | Solo il monitor gira come root; host e shell girano con l'uid dell'utente. Due livelli di amministrazione: root e `admin_root_groups`; `admin_group` con limiti (niente account di sistema né root, niente nomina di amministratori). Ogni operazione è registrata. |
| **8.5** Autenticazione sicura | Dietro OpenSSH autentica sshd: in `contrib/` ci sono profili con certificati a breve durata, FIDO2 `verify-required` e TOTP. `ptscry check -u` verifica la configurazione *effettiva*. Con il front-end integrato si accettano solo chiavi ed25519 o FIDO2 (con presenza e verifica dell'utente) e certificati. Il TOTP lo verifica il monitor: codice monouso, blocco di 15 minuti dopo 5 errori. |
| **8.15** Registrazione (logging) | Il registro lo scrive solo il monitor (root): JSON, un evento per riga, con numero di sequenza, orario UTC e SHA-256 del record precedente. Ogni record è scritto su disco (`fsync`) e copiato su syslog (`authpriv`). L'identità registrata (uid, login uid, sessione di audit) viene dal kernel. Cancellazioni, modifiche e riordini fatti senza ricalcolare la catena si rilevano con `ptscry audit-verify` (test in `tests/e2e_managed.py`). Senza registro il monitor non parte; se la scrittura fallisce rifiuta le nuove richieste, poi scrive gli eventi in sospeso senza buchi e lo annota (`audit_delayed_records`). **Sigillo** (0.7.6, facoltativo, `ptscry audit-seal-init`): ogni record porta l'epoca e un HMAC-SHA256 con la chiave di quell'epoca; la chiave cambia a ogni epoca (15 minuti, configurabile) con una funzione a senso unico e sul server resta solo quella corrente; la chiave di verifica viene stampata una sola volta. `audit-verify -k` rileva alterazioni, rimozioni dal mezzo, riordini e record retrodatati delle epoche passate, anche fatti da chi è diventato root e ha ricalcolato la catena (test in `audit_extras_test.go` e `tests/e2e_audit_seal.py`). |
| **8.16** Attività di monitoraggio | Eventi strutturati pronti per un SIEM: accessi negati, limiti, sessioni, amministrazione, tentativi falliti sul front-end, revoche, guasti dell'audit e della copia. Configurazioni per Wazuh ed Elastic in [docs/SIEM.md](docs/SIEM.md). |
| **5.28** Raccolta di evidenze; **5.33** Protezione delle registrazioni | Registrazioni delle sessioni (asciicast, `record = output` o `all`) scritte dal monitor: root, 0600, in una directory 0700; se la registrazione richiesta non si apre, la sessione non parte. La rotazione del registro non spezza la catena; la configurazione predefinita conserva il registro 104 settimane e le registrazioni 365 giorni. **Seconda copia** (0.7.6, facoltativa, `audit_backup_dir`): gli stessi record, byte per byte, in un'altra posizione, a segmenti mai riaperti in scrittura; ogni segmento completato è riletto dallo storage, il suo SHA-256 è scritto accanto e nel registro principale, e i due file sono resi di sola lettura. Riprende senza duplicati dopo un riavvio o un guasto; i buchi sono registrati. Con `audit_backup_required = yes` il monitor rifiuta nuove richieste finché la copia non riesce. `ptscry audit-verify -k CHIAVE DIRECTORY` verifica segmenti, hash e sigilli. |
| **5.34** Privacy e protezione dei dati personali | La registrazione delle sessioni è spenta per impostazione predefinita (`record = off`); il file di configurazione avverte che `record = all` registra anche la tastiera. Il registro di audit è leggibile solo da root e, se configurato, da un gruppo dedicato (`audit_group`). |
| **8.6** Gestione della capacità; **8.9** Gestione della configurazione | Limiti per utente e globali, durata massima, inattività, rate limit, tetto alle registrazioni. Il monitor rifiuta programma e configurazione scrivibili da altri che root; una configurazione errata è rifiutata alla ricarica e prima di un aggiornamento sul posto. |
| **8.17** Sincronizzazione degli orologi | Gli orari sono in UTC; `ptscry check` verifica che l'orologio sia sincronizzato (NTP). |
| **8.24** Uso della crittografia | SHA-256 per la catena; HMAC-SHA256 con chiavi a evoluzione unidirezionale per il sigillo; per il front-end SSH solo curve25519, chacha20-poly1305 o AES-GCM e chiavi ed25519 (anche FIDO2). Lo stato del sigillo deve essere di root, 0600, in una directory 0700 (il monitor rifiuta altrimenti); il percorso predefinito, `/var/lib/ptscry`, è fuori dalla directory del registro. |
| **8.20** Sicurezza delle reti | Il monitor non apre porte di rete. Il front-end, se attivato, è un processo separato e senza privilegi, confinato da seccomp (solo x86-64), con limiti di frequenza e senza inoltri di porte, X11 o agent. Gli indirizzi e le schede di rete su cui ascolta si limitano con `frontend_listen`; `ptscry check` segnala l'ascolto su tutte le interfacce. |

**Ordinamento italiano: che cosa offre.**
- **Amministratori di sistema** (provvedimento generale del Garante del 27 novembre 2008, modificato il 25 giugno 2009,
  applicabile in quanto compatibile con il GDPR: art. 22, c. 4, D.Lgs. 101/2018). Il provvedimento chiede registrazioni
  degli accessi logici complete, inalterabili e verificabili, con riferimenti temporali e descrizione dell'evento,
  conservate almeno sei mesi.
  - ptscry registra con data, ora e descrizione gli accessi e le sessioni che passano da esso.
  - L'integrità è verificabile: catena e, dalla 0.7.6, sigillo.
  - La conservazione predefinita è di 104 settimane.
  - Con la copia esterna (syslog verso un collettore di altri, o `audit_backup_dir` su storage WORM) supporta
    l'inalterabilità anche nei confronti degli amministratori stessi.
- **Dati personali e lavoratori.** La registrazione delle sessioni è spenta per impostazione predefinita e si attiva per
  utente o gruppo: l'organizzazione può limitarla a ciò che ha deciso e comunicato.

## 2. Che cosa non fa

### 2.1 Limiti tecnici
- **Non impedisce gli accessi che non passano da ptscry.** Per imporlo servono la modalità bastion
  (`ForceCommand ptscry login`) e la chiusura degli altri accessi. Le sessioni personali (senza server) non passano dal
  monitor e il loro registro, scritto dall'utente, non ha valore di audit.
- **Root sul server resta root.** Può cancellare il registro locale o la sua parte finale e scrivere record falsi dal
  momento in cui lo è diventato; con il sigillo può alterare anche i record dell'epoca in corso. Lo rileva solo il
  confronto con una copia fuori dal suo controllo.
- **Non controlla ciò che l'utente fa dentro la propria sessione** (compreso `sudo`): lo registra, se `record` è attivo.
- **Non cifra** registro, copia e registrazioni a riposo; le registrazioni delle sessioni non hanno né sigillo né
  seconda copia.
- I processi che lasciano il gruppo con `setsid` (demoni) sopravvivono alla chiusura della sessione (servirebbe uno
  scope `pam_systemd`, non ancora provato).
- Niente utmp/wtmp.
- Non limita CPU e memoria dei processi dell'utente: per quello servono `pam_limits` e i cgroup del sistema.
- Un riavvio del monitor (`systemctl restart`) chiude tutte le sessioni; `ptscry admin reexec` lo aggiorna senza
  chiuderle.
- Blocchi e anti-replay del TOTP e i rate limit sono in memoria e si azzerano al riavvio del monitor.
- Il server gira solo su Linux; non è ancora stato provato con utenti FreeIPA reali (solo con utenti locali e PAM).
- Il seccomp del front-end c'è solo su x86-64.
- Rischi residui e attacchi provati: [docs/REDTEAM.md](docs/REDTEAM.md) cap. 5, [docs/ISO27001.md](docs/ISO27001.md) cap. 5.

### 2.2 Limiti normativi

| Controllo (Appendice A, 2022) | Fin dove arriva ptscry |
|---|---|
| **5.15**, **5.18** | Non governa gli accessi esterni a ptscry (cap. 2.1); la revisione periodica dei diritti resta una procedura dell'organizzazione. |
| **8.2** | Con `admin_setup = keys`, `admin_group` può assegnare chiavi del front-end ed entrare come altri utenti non di sistema: va scelto con la fiducia che si dà a `sudo` ([docs/REDTEAM.md](docs/REDTEAM.md), R3). |
| **8.5** | Se sshd accetta la sola password ptscry non lo impedisce (`check` lo segnala come CRIT). La configurazione d'esempio del front-end parte con la sola chiave: FIDO2, TOTP e CA vanno attivati (`check` li segnala). |
| **8.15** | Senza sigillo la catena non ha una chiave segreta: chi ottiene root la riscrive in modo coerente. Anche con il sigillo restano possibili, a chi è root: cancellare il registro o la sua parte finale; scrivere record falsi dal momento della compromissione; alterare i record dell'epoca in corso. Altri limiti: tolleranza sugli orari di 5 minuti al massimo (metà epoca se più corta); una chiave sovrascritta può restare leggibile con un'analisi forense del disco. Il sigillo è **simmetrico**: chi possiede la chiave di verifica potrebbe anche creare sigilli validi, quindi da solo non dimostra *chi* ha scritto un record, e la chiave va custodita come una password. Gli eventi in eccesso sulla coda durante un guasto lungo del disco sono persi (la perdita è registrata, `audit_events_lost`). |
| **8.16** | Correlazione, soglie e allarmi sono compito del SIEM e delle procedure dell'organizzazione. |
| **5.28**, **5.33** | L'idoneità come prova dipende dalla catena di custodia e dalle procedure dell'organizzazione, non dal solo software. La seconda copia è *esterna* e *non modificabile* solo se lo è lo storage: su un file system normale root rimette la scrittura con `chmod`; su storage WORM (es. SmartLock in modalità compliance) la sola lettura è definitiva. ptscry non verifica quale dei due sia, e non garantisce da solo che syslog o copia finiscano sotto il controllo di persone diverse dagli amministratori del server. |
| **5.34** | Registro e registrazioni sono dati personali: base giuridica, informativa, minimizzazione e tempi di conservazione spettano al titolare. |
| **8.6**, **8.9** | Le risorse dei processi dell'utente si limitano con `pam_limits` e cgroup, non con ptscry. |
| **8.17** | La sincronizzazione dell'orologio la fa il sistema, non ptscry. |
| **8.24** | La custodia della chiave di verifica (dove sta, chi la usa, come si recupera) è una misura organizzativa, non di ptscry. |
| **8.20** | Con il front-end attivo c'è una porta TCP esposta: firewall e segmentazione restano necessari. |

**Misure che restano dell'organizzazione**: politica degli accessi, revisione periodica dei diritti, custodia delle chiavi,
conservazione e riesame dei registri, verifica periodica dell'audit (manuale, cap. 6.5, procedura C), gestione degli
incidenti.

**Ordinamento italiano: punti da verificare con il DPO e con un consulente del lavoro.**
- **Amministratori di sistema.** Gli amministratori registrati sono spesso root sullo stesso server, quindi la tutela del
  registro va valutata proprio nei loro confronti.
  - Sul solo server il sigillo rende *verificabile* l'integrità del passato, ma non impedisce di cancellare il registro.
  - L'inalterabilità in senso proprio richiede una copia fuori dal loro controllo.
  - Gli accessi che non passano da ptscry non sono registrati.
  - La conservazione minima di sei mesi va garantita anche sullo storage della copia.
- **Lavoratori.** Registrare le sessioni di lavoratori dipendenti può costituire controllo a distanza dell'attività
  (art. 4 della L. 300/1970); in tal caso possono servire un accordo sindacale o l'autorizzazione dell'Ispettorato.
  - Servono comunque un'informativa adeguata (art. 4, c. 3, L. 300/1970; artt. 13 e 14 GDPR) e, se ne ricorrono i
    presupposti, una valutazione d'impatto (art. 35 GDPR).

## 3. Installazione

Pacchetti del server (`./build-server.sh`, in `dist-server/`): `sudo apt install ./ptscry_*.deb` oppure
`sudo dnf install ./ptscry-*.rpm` oppure (Arch) `sudo pacman -U ./ptscry-*.pkg.tar.zst`; poi `/etc/ptscry/ptscry.conf`, `usermod -aG ptscry UTENTE`,
`systemctl enable --now ptscry-monitor`, `ptscry check` (manuale 2.1). Il pacchetto della GUI (`ptscry-gui`, deb/rpm/Arch)
contiene anche il server e prende il posto del pacchetto `ptscry`. Dai sorgenti:

    make build        # cgo: necessario per utenti FreeIPA/SSSD (NSS)
    sudo make install # binario, config di esempio, unit systemd, logrotate, tmpfiles
    sudoedit /etc/ptscry/ptscry.conf
    # make install crea i gruppi ptscry e ptscry-admins se non esistono (anche in FreeIPA); poi:
    sudo usermod -aG ptscry UTENTE            # chi puo' usare ptscry; gli admin anche in ptscry-admins
    # make install imposta anche kernel.yama.ptrace_scope = 1 (persistente) e fa daemon-reload; poi:
    sudo make enable                          # abilita e avvia il monitor (o: sudo make install ENABLE=1)
    sudo ptscry check

Client e GUI: pacchetti nella release (Linux deb/rpm/tar.gz con `install.sh`, Windows setup/zip, macOS dmg), oppure dai
sorgenti con `./build-gui.sh` (o `make gui`, `make gui-dist`, `make gui-test`; dipendenze per Debian/Ubuntu, RedHat e
Arch nel cap. 1 del manuale e nell'intestazione dello script), `make dist` per il client `ptscry -H`. Un utente installa
client e sessioni personali in `~/.local/bin` senza root (`./install.sh`); il server lo installa root
(`sudo ./install.sh --system` o `--server-only`; MANUALE.md 1.1). Disinstallazione: `./install.sh --uninstall`, il server
con `sudo ./install.sh --uninstall-server [--purge]` (MANUALE.md 8.3).

## 4. Uso

### 4.1 Comandi

    ptscry new [-d] [-A] [-n nome] [comando...]   crea (e attacca) una sessione
    ptscry attach [-r] [-c] [nome]                attacca (-r sola lettura, -c crea se manca)
    ptscry list | kill <nome> | freeze <nome> | thaw <nome> | stop | config | version
    ptscry admin list | kill <utente> <sessione> | stop <utente> | reexec | setup ...   (root, admin_root_groups, admin_group)
    ptscry -H [utente@]server[:porta] [comando...]     gli stessi comandi su un altro server
    ptscry audit-verify [-k chiave] [file|dir...]   catena (piu' file = rotazione), sigilli con -k, copia (dir)
    ptscry audit-seal-init [-o file]                avvia il sigillo dell'audit (root; chiave di verifica fuori dal server)
    ptscry check [-u utente]         controlla la distribuzione e un utente (default: tu); vecchio nome: doctor
    ptscry monitor [-c file]         il monitor (servizio systemd)
    ptscry login [-n nome]           ForceCommand di sshd
    ptscry totp-init [-f] utente     registra il TOTP di un utente (front-end SSH)

### 4.2 Configurazione

`/etc/ptscry/ptscry.conf`, sezioni `[global]`, `[group:X]`, `[user:X]` applicate in
quest'ordine; chiavi sconosciute = errore; il file deve essere di root e non scrivibile da altri.
Riferimento completo e commentato in `contrib/ptscry.conf`:
`access_group`, `admin_group`, `enabled`, `session_lifecycle` (`exit_on_last_shell` |
`persistent_per_user`), `max_sessions` (N | `unlimited`), `idle_timeout`, `max_lifetime`,
`replay_bytes`, `shell`, `allow_command`, `record` (`off` | `output` | `all`), `record_max_bytes`,
`max_total_sessions`, `pam_service`, `frontend*`, `audit_log`,
`audit_syslog`, `audit_group`, `audit_seal`, `audit_seal_state`, `audit_backup_dir`, `audit_backup_segment`,
`audit_backup_required`, `record_dir`, `monitor_socket`, `admin_root_groups`, `admin_setup`. Pagina di manuale: `man ptscry.conf`.

Guida all'uso della GUI: [docs/GUIDA-GUI.md](docs/GUIDA-GUI.md); procedure di amministrazione e audit: [docs/MANUALE.md](docs/MANUALE.md).

## 5. Architettura

### 5.1 Architettura

Il monitor (root) autentica i client con `SO_PEERCRED`, applica la policy, avvia **un host per
utente** con le credenziali dell'utente e un ambiente pulito su un canale privato (socketpair
ereditato), e gli **passa la connessione del client** (`SCM_RIGHTS`): non e' mai nel percorso dei
dati. L'host e' non-dumpable (niente ptrace, niente `/proc/PID/mem`), tiene la PTY e il buffer di
replay, e invia al monitor eventi e registrazione; l'identita' negli eventi la scrive il monitor.
Se il canale col monitor cade, l'host termina le sessioni (nessuna sessione senza audit).

La modalita' *standalone* (`PTSCRY_STANDALONE=1`, host avviato dall'utente, audit scritto
dall'utente) resta solo per sviluppo e uso senza privilegi: **non** e' a prova di manomissione.

### 5.2 Struttura del codice

Un solo modulo, un solo `package main`, separato per piattaforma con i build tag:

- **Comune a tutte le piattaforme** (compila statico, senza cgo, su Linux, macOS e Windows): `version.go`,
  `keys.go` (prefisso, `client.conf`, filtro dei tasti), `keys_unix.go` / `keys_windows.go` (controllo del file),
  `main_other.go` (punto d'ingresso dei sistemi diversi da Linux).
- **Client remoto** (`remote.go`, `agent_client.go`, `knownhosts.go`, `term_unix.go`, `term_windows.go`): dalla 0.6.1, statico e senza cgo su Linux, macOS e Windows.
- **`tui/`** (modulo `ptscry/tui`, Linux e macOS): ptscry-tui, pannelli su terminale (ultraviolet + x/vt, creack/pty).
- **`gui/`** (modulo `ptscry/gui`): ptscry-gui.
- **Solo Linux** (`//go:build linux`): tutto il resto, cioe' client locale, monitor, host, launcher PAM, front-end SSH,
  seccomp, audit. `make cross` verifica che la parte comune compili per macOS e Windows.

## 6. Test e release

### 6.1 Test

    make test    # gofmt, vet, test unitari
    make e2e     # pseudoterminali reali; la parte "managed" va eseguita come root

### 6.2 Release

`git tag vX.Y.Z && git push origin vX.Y.Z` (o **Actions → release → Run workflow**) avvia `.github/workflows/release.yml`:
compila su GitHub server (deb/rpm/tar amd64 e arm64), GUI (Linux, setup Windows amd64/arm64, dmg macOS) e sorgenti, e li
allega a una **bozza** di release, da pubblicare a mano. Le note vengono da `docs/release-notes/<tag>.md`.

## 7. Note di versione (dalla più recente)

Note complete di ogni versione in [docs/release-notes/](docs/release-notes/).

- **0.7.11** (GUI 0.9.9, TUI 0.7.11, 23 dicembre 2026): i pacchetti Arch, che nella 0.7.10 pubblicata mancavano; release solo
  per Linux. [Note](docs/release-notes/v0.7.11.md)
- **0.7.10** (GUI 0.9.8, TUI 0.7.10, 22 dicembre 2026): pacchetti Arch (`.pkg.tar.zst`) del server e della GUI; su Arch
  il monitor resta attivo quando `ptscry-gui` prende il posto di `ptscry` o viceversa. [Note](docs/release-notes/v0.7.10.md)
- **0.7.9** (GUI 0.9.7, TUI 0.7.9, 7 dicembre 2026): front-end SSH in ascolto su più indirizzi e su schede di rete (`%eth0:2222`), da
  `ptscry setup frontend listen` o dalla GUI (Gestione ptscry → Sistema → Porta e indirizzi). [Note](docs/release-notes/v0.7.9.md)
- **0.7.8** (GUI 0.9.6, TUI 0.7.8, 6 dicembre 2026): ptscry-tui molto più veloce (output 3 volte più rapido, eco dei tasti senza attesa del
  frame, quasi nessuna CPU a riposo; anche la GUI con scrollback lungo); Gestione ptscry con indicatori di stato del
  server e delle sessioni e tooltip su pulsanti e indicatori; voci dei menu che non vanno più a capo; errori del server
  non più mostrati come "nessuna sessione". [Note](docs/release-notes/v0.7.8.md)
- **0.7.7** (GUI 0.9.5, TUI 0.7.7, 30 novembre 2026): file PAM con la riga `auth` per `pam_setcred`. Senza, le sessioni fallivano su Arch,
  Fedora, RHEL, AlmaLinux e Rocky ("cannot set up the session"). I file esistenti vengono riparati; il messaggio di
  errore dice quale passo è fallito. [Note](docs/release-notes/v0.7.7.md)
- **0.7.6** (GUI 0.9.4, TUI 0.7.6, 30 novembre 2026):
  - sigillo forward-secure dell'audit (`audit-seal-init`, `audit-verify -k`) e seconda copia a segmenti con SHA-256
    (`audit_backup_dir`);
  - file PAM scritto per la distribuzione (`ptscry-pam.sh`);
  - arresto ordinato del monitor completato prima dell'uscita;
  - introduzione sulle norme ISO/IEC 27000.

  [Note](docs/release-notes/v0.7.6.md)
- **0.7.5** (GUI 0.9.3, 30 novembre 2026):
  - server solo di sistema, client e sessioni personali per l'utente;
  - `install.sh` con procedura guidata e disinstallazione del server;
  - Gestione ptscry più semplice, anche per i server remoti;
  - `admin reexec` con esito;
  - sessioni che ignoravano SIGHUP e SIGPIPE corrette.

  [Note](docs/release-notes/v0.7.5.md)
- **0.7.4** (GUI 0.9.2, 30 novembre 2026): al Server locale si assegnano porta e chiave privata; dall'elenco delle chiavi si
  dà una chiave a qualunque server. [Note](docs/release-notes/v0.7.4.md)
- **0.7.3** (GUI 0.9.1, 28 novembre 2026): analisi red team con correzioni (`docs/REDTEAM.md`), `admin_root_groups`,
  pacchetti raccolti per sistema con una directory per architettura, GUI anche per Linux arm64.
  [Note](docs/release-notes/v0.7.3.md)
- **0.7.2** (GUI 0.9.0): finestra della GUI come quella di RexDesk (barra dei server con gruppi, Preferiti e sessioni,
  import da RexDesk e `~/.ssh/config`, Benvenuto, pannello Attività, impostazioni a schede); i pacchetti della GUI
  contengono il server. [Note](docs/release-notes/v0.7.2.md)
- **0.7.1** (GUI 0.8.1): cursore dei terminali come lo chiede il programma; window manager a tasselli (Niri).
  [Note](docs/release-notes/v0.7.1.md)
- **0.7.0** (GUI 0.8.0): comandi stile tmux/zellij (`rename`, `notify`, `send-keys`, disposizioni salvate sul server,
  tasti `Ctrl-B s ( ) L c $ f m w`); pannelli nella GUI; **ptscry-tui**; licenza AGPL-3.0-or-later.
  [Note](docs/release-notes/v0.7.0.md)
- **0.6.1**: client `ptscry -H` statico per macOS, Windows e Linux verso il front-end SSH.
- **0.6.0**: prefisso Ctrl-B configurabile; codice separato per piattaforma.
- **0.5.4**: `ptscry admin reexec`, aggiornamento del monitor senza chiudere le sessioni.
- **0.5.3**: front-end SSH confinato da seccomp (x86-64).
- **0.5**: job (`ptscry run [-d]`, `wait`, `status`), limiti per utente con blocchi `Match`, `rate_limit`.
- **0.4.0**: front-end SSH integrato (FIDO2, certificati a breve durata, TOTP).
- **0.3.0**: shell avviate da un launcher root con sessione PAM (`pam_loginuid`, `pam_limits`, HBAC).

## 8. Licenza ed esclusione di responsabilita'

Copyright (C) 2026 Guido Cauli <guido.cauli@gmail.com>. ptscry, ptscry-gui e ptscry-tui sono software libero
sotto **GNU Affero General Public License v3.0 o successiva** ([LICENSE](LICENSE)): chi distribuisce una versione
modificata, o la offre come servizio in rete, deve pubblicarne il sorgente con la stessa licenza.

Il software e' fornito **"cosi' com'e'", senza alcuna garanzia**: l'autore non risponde di danni di alcun tipo
derivanti dal suo uso (compresi perdita di dati, interruzioni di servizio, violazioni della sicurezza). Installazione,
configurazione, uso in produzione e verifica di sicurezza e conformita' sono responsabilita' di chi lo gestisce.
Testo completo, versione inglese e componenti di terzi in [NOTICE.md](NOTICE.md).
Sorgente (anche per la sezione 13 della AGPL, uso via rete): <https://github.com/guidocauli/ptscry>.
