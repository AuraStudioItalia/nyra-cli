<div align="center">

# ✦ Nyra CLI

**L'assistente AI di Aura, direttamente nel terminale**

![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Licenza](https://img.shields.io/badge/Licenza-AGPLv3-8b7bff?style=for-the-badge)
![Open Source](https://img.shields.io/badge/Open%20Source-🩷-c26bff?style=for-the-badge)

[🤖 Nyra web](https://nyra.aurastudioitalia.it/app/) •
[🌐 Aura Studio Italia](https://aurastudioitalia.it) •
[💬 Supporto](https://support.aurastudioitalia.it)

</div>

```
  ✦ Nyra CLI
  Ciao, Luca! Scrivi un messaggio oppure /help per i comandi.

❯ spiega @main.go
  ⎿ allegato: main.go

✦ Questo file è il punto di ingresso del programma...

────────────────────────────────────────────────────────────
❯ Chiedi a Nyra…  (/ comandi, @ file)
────────────────────────────────────────────────────────────
  GPT-6 Luna · ricerca web
```

> [!NOTE]
> 🩷 **Nyra è gratuita per tutti.** Proprio per questo, se ti è utile, ti chiediamo per favore di sostenere lo sviluppo con una donazione: ci aiuta a portarla avanti e a mantenerla gratuita. **[Dona ora](https://aurastudioitalia.it/dona.html)**

## Cosa sa fare

- **Un solo account**: accedi con il tuo account Aura. Chat, memoria e preferenze sono le stesse dell'app web.
- **Risposte in streaming**, con Markdown e codice colorato.
- **Slash command** con completamento: `/clear`, `/chats`, `/model`, `/memory` e altri.
- **Allegati**: scrivi `@percorso` per far leggere a Nyra testo, codice, PDF o immagini.
- **File generati**: salva `.txt`, `.md`, `.pdf`, `.docx` e `.adxe` sul computer o in Aura Docs.
- **Comandi sul computer**: «scaricami questa repo nella mia home». Nyra propone il comando, tu lo approvi, lei legge il risultato e prosegue.
- **Script e pipe**: `git diff | nyra -p "scrivi un messaggio di commit"`.

> [!NOTE]
> Nyra non esegue nulla da sola: ogni comando viene mostrato per intero e parte solo se lo approvi.

## Installazione

Su Linux e macOS basta un comando, senza `sudo`:

```bash
curl -fsSL https://cli.aurastudioitalia.it/nyra/install.sh | sh
```

Poi scrivi `nyra` in qualsiasi cartella. Lo script mette il programma in `~/.local/share/nyra-cli` e il collegamento in `~/.local/bin/nyra`. Scarica il programma già pronto dall'ultima [release](https://github.com/AuraStudioItalia/nyra-cli/releases/latest) e ne verifica l'integrità.

### Aggiornamenti

All'avvio Nyra controlla se c'è una nuova release e ti avvisa. Per aggiornare:

- **nella chat**: `/update` scarica la nuova versione, poi `/restart` riavvia Nyra e riprende la chat;
- **dal terminale**: `nyra update`.

Il programma scaricato viene verificato con `checksums.txt` e sostituisce quello in uso solo se si avvia correttamente. Funziona con `install.sh`, con i programmi delle release e con `go install ...@latest`; una copia compilata da te si aggiorna con `git pull` e `go build`. La versione 1.0.1 non ha ancora questa funzione: per passare alla successiva rilancia `install.sh`.

### Disinstallazione

```bash
curl -fsSL https://cli.aurastudioitalia.it/nyra/uninstall.sh | sh

# Rimuove anche l'accesso salvato su questo computer
curl -fsSL https://cli.aurastudioitalia.it/nyra/uninstall.sh | sh -s -- --purge
```

### Installazione manuale

Nella pagina delle [release](https://github.com/AuraStudioItalia/nyra-cli/releases/latest) trovi i programmi pronti per Linux, macOS e Windows (`nyra-windows-amd64.exe`). Per compilarla da te serve [Go](https://go.dev/dl/) 1.26 o successivo.

```bash
git clone https://github.com/AuraStudioItalia/nyra-cli
cd nyra-cli
go build -o nyra ./cmd/nyra
./nyra
```

Oppure, per installarla direttamente in `$(go env GOPATH)/bin`:

```bash
go install github.com/AuraStudioItalia/nyra-cli/cmd/nyra@latest
```

### Usare `nyra` da qualsiasi cartella

Con `install.sh` funziona già. Dopo un'installazione manuale, per scrivere solo `nyra`, senza `./` e ovunque ti trovi, collega il programma a una cartella del `PATH`. Dalla cartella `nyra-cli`, su Linux e macOS:

```bash
mkdir -p ~/.local/bin
ln -sf "$PWD/nyra" ~/.local/bin/nyra
```

Se il terminale risponde «command not found», aggiungi la cartella al `PATH` e riapri il terminale:

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc    # con bash: ~/.bashrc
```

Con fish basta `fish_add_path ~/.local/bin`. Su Windows usa `go install`, come indicato sopra: l'installer di Go aggiunge già la sua cartella al `PATH`.

Nyra lavora nella cartella da cui la avvii:

```bash
cd ~/progetti/mio-sito
nyra
```

Qui `@index.html` allega il file di `mio-sito`, i comandi che approvi partono da lì e `/save` ci salva i file generati.

Il collegamento punta al programma compilato: quando lo ricompili è già aggiornato, ma se sposti la cartella `nyra-cli` va ricreato. Per toglierlo: `rm ~/.local/bin/nyra`.

## Accesso

Al primo avvio Nyra chiede email e password del tuo account Aura. Puoi farlo anche con:

```bash
nyra login     # accede
nyra whoami    # mostra l'account in uso
nyra logout    # esce da questo computer
```

Per creare un account o recuperare la password vai su [account.aurastudioitalia.it](https://account.aurastudioitalia.it/). L'email deve essere verificata.

## Uso

```bash
nyra                            # apre la chat
nyra "spiegami i puntatori"     # apre la chat con un primo messaggio
nyra -c                         # riprende l'ultima chat
nyra -r                         # sceglie una chat dall'elenco
nyra -t                         # chat temporanea, non salvata
```

### Slash command

| Comando | Cosa fa |
|---|---|
| `/help` | Mostra comandi e scorciatoie |
| `/clear` | Pulisce lo schermo e inizia una nuova chat (quella precedente resta salvata) |
| `/chats [ricerca]` | Sfoglia, riprendi, fissa o elimina le chat |
| `/temp` | Inizia una chat temporanea |
| `/retry` | Rigenera l'ultima risposta |
| `/compact` | Riassume la chat nei punti principali |
| `/model [nome]` | Cambia il modello |
| `/temperature [0-1]` | Mostra o cambia la creatività |
| `/web` | Attiva o disattiva la ricerca web |
| `/commands` | Permette o impedisce a Nyra di proporre comandi, per questa sessione |
| `/instructions [testo\|reset]` | Mostra o cambia le istruzioni personali |
| `/memory [add testo\|rm n\|clear]` | Gestisce ciò che Nyra ricorda di te |
| `/attach <file>`, `/detach` | Aggiunge un allegato al prossimo messaggio, o li toglie tutti |
| `/files` | Elenca i file generati nella chat |
| `/save [n] [percorso]` | Salva un file generato, senza mai sovrascriverne altri |
| `/docs [n]` | Salva un file generato in Aura Docs |
| `/copy` | Copia l'ultima risposta |
| `/export [percorso]` | Esporta la chat in Markdown |
| `/pin`, `/delete` | Fissa o elimina la chat corrente |
| `/account`, `/status` | Mostra l'account e lo stato dei servizi |
| `/open` | Apre Nyra nel browser |
| `/dona` | Apre la pagina per sostenere lo sviluppo di Nyra |
| `/update`, `/restart` | Scarica l'ultima versione, riavvia Nyra riprendendo la chat |
| `/login`, `/logout`, `/exit` | Cambia account, esce dall'account, chiude Nyra |

Molti comandi hanno anche un nome italiano: `/nuova`, `/salva`, `/memoria`, `/esci`...

### Scorciatoie

| Tasto | Cosa fa |
|---|---|
| `Invio` | Invia |
| `Shift+Invio`, `Alt+Invio`, `Ctrl+J` | Va a capo (`Shift+Invio` solo nei terminali che lo supportano) |
| `Tab` | Completa comandi e file |
| `↑` `↓` | Richiama i messaggi già scritti |
| `Esc` | Interrompe la risposta |
| `Ctrl+C` due volte, `Ctrl+D` | Esce |

### Allegati

Fino a 5 file per messaggio: `@src/main.go`, `@"file con spazi.pdf"`. Dei PDF si invia il testo, fino a 120.000 caratteri per file. Le immagini grandi vengono ridotte prima dell'invio. Gli allegati non vengono salvati nella cronologia; finché la chat resta aperta Nyra ricorda il testo dei più recenti.

### Comandi sul computer

```
❯ Scaricami questa repo nella mia home: https://github.com/utente/progetto.git

✦ Certo! Clono il repository nella tua cartella personale.

  Nyra vuole eseguire un comando in /home/luca/lavoro
  │ git clone https://github.com/utente/progetto.git /home/luca/progetto

  Non eseguire
❯ Esegui
```

- Scegli con `↑` `↓` e conferma con `Invio`. La scelta iniziale è **Non eseguire** e non esiste un'approvazione automatica.
- Il comando ha gli stessi permessi del tuo utente: **leggilo prima di approvarlo**, soprattutto se Nyra ha letto file o pagine scritti da altri.
- Il comando usa il tuo terminale: puoi inserire una password (per esempio per `sudo`) o fermarlo con `Ctrl+C`.
- L'output viene inviato a Nyra, che può proporre il passo successivo. Anche quello va approvato.
- Ogni comando parte dalla cartella in cui hai avviato Nyra, con `sh` (PowerShell su Windows).
- Con `-p` non si esegue mai nulla. I comandi già presenti in una chat riaperta o in una risposta interrotta non vengono riproposti.

### Negli script

Con `-p` Nyra stampa la risposta ed esce. Lo standard output contiene solo la risposta; avvisi ed errori vanno sullo standard error.

```bash
nyra -p "tre idee per un nome di progetto"
cat errore.log | nyra -p "cosa è andato storto?"
nyra -p -f schema.png "descrivi questo schema"
nyra -p -o ./documenti "crea un README per un'app di ricette"
nyra -p --json "ciao" | jq -r .reply
```

Queste chat non vengono salvate, a meno di aggiungere `--save` o di riprenderne una con `-c` o `-r ID`. Tutte le opzioni: `nyra --help`.

## Idee utili

Qualche esempio di cosa puoi fare, da copiare e adattare.

### Chiedile di agire sul computer

Nella chat interattiva Nyra propone i comandi e tu li approvi uno per uno.

| Obiettivo | Cosa scrivere |
|---|---|
| Scaricare un progetto | `Scaricami questa repo nella mia home: https://github.com/utente/progetto.git` |
| Avviare un progetto appena scaricato | `Guarda il README in ~/progetto e installa le dipendenze` |
| Liberare spazio | `Quali sono le 10 cartelle più pesanti nella mia home? Non eliminare nulla` |
| Ritrovare un file | `Trova i PDF modificati questa settimana in ~/Documenti` |
| Riordinare | `Dividi i file in ~/Scaricati in sottocartelle per tipo: prima mostrami il piano` |
| Convertire | `Converti tutti i PNG di questa cartella in WebP` |
| Capire un problema | `La porta 3000 è occupata: scopri da quale programma` |
| Lavorare con Git | `Riassumi gli ultimi 20 commit di questo progetto` |
| Controllare il sistema | `Quanta RAM e quanto disco ho liberi?` |

> [!TIP]
> Per le operazioni delicate chiedi prima un piano o una prova a vuoto: «mostrami cosa cambierebbe, senza modificare nulla».

### Programmare

```text
spiega @src/main.go come se fossi alle prime armi
trova i bug in @server.js e proponi le correzioni
scrivi i test per @utils.py
confronta @vecchio.json e @nuovo.json
cosa c'è che non va in questa schermata? @errore.png
```

```bash
# Prepara il messaggio di commit e aprilo nell'editor per controllarlo
git commit -e -m "$(git diff --staged | nyra -p 'Scrivi solo il messaggio di commit, senza virgolette né blocchi di codice')"

# Revisione delle modifiche prima di una pull request
git diff main | nyra -p "Fai una revisione: bug, sicurezza, casi limite"

# Note di rilascio dagli ultimi commit
git log --oneline -30 | nyra -p "Scrivi le note di rilascio in italiano" > NOTE.md

# Spiega perché i test falliscono
go test ./... 2>&1 | nyra -p "Perché falliscono questi test?"
```

### Studiare e scrivere

```text
riassumi @dispensa.pdf in 10 punti
fammi 5 domande su @appunti.md, una alla volta, e correggi le risposte
crea un file docx con una lettera formale per chiedere un ricevimento
crea un PDF con il piano di studio per la prossima settimana
```

Poi `/save` mette il file sul computer e `/docs` lo salva in Aura Docs. Con `/export` conservi tutta la conversazione in Markdown.

### Automatizzare

```bash
# Un riassunto per ogni PDF della cartella
for f in *.pdf; do nyra -p -f "$f" "Riassumi in 5 punti" > "${f%.pdf}.md"; done

# Traduce un file
nyra -p -f README.md "Traduci in inglese, mantenendo il Markdown" > README.en.md

# Spiega gli errori recenti del sistema (Linux con systemd)
journalctl -p err -n 50 --no-pager | nyra -p "Spiega questi errori e quali sono importanti"

# Una conversazione in più passaggi dentro uno script
id=$(nyra -p --save --json "Proponi un nome per un'app di ricette" | jq -r .chat_id)
nyra -p -r "$id" "Ora scrivi uno slogan"
```

Una scorciatoia per le domande al volo, da mettere in `~/.bashrc` o `~/.zshrc`:

```bash
chiedi() { nyra -p -t "$*"; }
# chiedi come si estrae un file tar.gz
```

### Personalizzarla

- `/instructions rispondi in modo breve e con esempi in Go`: vale per tutte le chat, anche nell'app web.
- `/memory add uso Arch Linux e zsh`: Nyra ne terrà conto nelle risposte e nei comandi.
- `/temperature 0.2` per risposte più precise, `/temperature 0.9` per idee più creative.
- `/temp` per una conversazione che non deve lasciare traccia nella cronologia.
- `/compact` quando una chat diventa lunga: Nyra ne riassume i punti principali.

> [!IMPORTANT]
> Prima di inviare log, diff o file controlla che non contengano password, chiavi o dati personali.

## Dati e privacy

- La **password non viene mai salvata**. Su disco restano solo i token di accesso, in un file leggibile soltanto da te: `~/.config/nyra/session.json` su Linux, `~/Library/Application Support/nyra/` su macOS, `%AppData%\nyra\` su Windows.
- Chat, memoria e preferenze sono nel tuo account Aura, le stesse dell'app web. Eliminare una chat qui la elimina ovunque.
- L'app web elimina da sola le chat ferme da più di 90 giorni.
- Messaggi e allegati passano dal server di Nyra a [OpenRouter](https://openrouter.ai), che li inoltra al modello scelto. Non inviare password o dati sensibili.
- All'avvio la chat interattiva chiede a GitHub qual è l'ultima versione: non invia dati dell'account, solo la versione in uso.
- Con i comandi attivi Nyra riceve anche sistema operativo, cartella corrente e cartella personale. L'**output dei comandi** approvati viene inviato come gli allegati (fino a circa 30.000 caratteri) e non si salva nella cronologia, dove restano invece il comando proposto e il codice di uscita. Non far stampare segreti.
- Nyra è un'AI e può commettere errori: verifica le informazioni importanti.

Vedi anche la [Privacy Policy di Aura](https://privacy.aurastudioitalia.it/privacypolicy).

## Come funziona

```
            email e password
 nyra ────────────────────────▶ Firebase Auth ──▶ ID token
   │
   ├── POST /nyra + ID token ──▶ worker di Nyra ──▶ OpenRouter
   │
   └── REST + ID token ────────▶ Firestore (chat, memoria, preferenze)
```

Il worker è quello pubblico di [open-server](https://github.com/AuraStudioItalia/open-server): la CLI usa la stessa API dell'app web e non contiene chiavi segrete. La chiave Firebase nel codice è un identificatore pubblico, già presente in tutte le pagine Aura.

| Cartella | Contenuto |
|---|---|
| `cmd/nyra` | Riga di comando, accesso, modalità `-p` |
| `internal/aura` | Client di account, Firestore e worker |
| `internal/chat` | Conversazioni, memoria, preferenze, prompt |
| `internal/files` | Allegati e creazione dei file |
| `internal/update` | Ricerca e installazione degli aggiornamenti |
| `internal/ui` | Interfaccia interattiva e slash command |
| `internal/fakeaura` | Servizi Aura simulati per i test |

## Sviluppo

```bash
go test ./...
go vet ./...
go build -ldflags "-X github.com/AuraStudioItalia/nyra-cli/internal/aura.Version=v1.0.0" -o nyra ./cmd/nyra
```

Ogni push su `main` avvia il [workflow di release](.github/workflows/release.yml): se i test passano, pubblica una nuova versione con i binari per Linux, macOS e Windows. Per non pubblicare, aggiungi `[skip ci]` al messaggio di commit.

| Variabile | A cosa serve |
|---|---|
| `NYRA_API_URL` | Usa un altro worker, per esempio `http://localhost:8787` con Wrangler |
| `NYRA_AUTH_EMULATOR` | Host dell'emulatore di Firebase Auth, per esempio `127.0.0.1:9099` |
| `NYRA_FIRESTORE_EMULATOR` | Host dell'emulatore di Firestore, per esempio `127.0.0.1:8080` |
| `NYRA_CONFIG_DIR` | Cartella della sessione |

Il token viaggia con ogni richiesta: imposta `NYRA_API_URL` solo su server di cui ti fidi. HTTP senza cifratura è ammesso solo verso il tuo computer.

## Licenza

Distribuito con licenza **GNU Affero General Public License v3.0**: vedi [LICENSE](LICENSE).
