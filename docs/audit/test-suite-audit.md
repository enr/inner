# Audit della test suite: `inner`

Data: 2026-12-07 · Commit analizzato: `c1b6d84`

Perimetro:

- **Unit/integration Go**: 76 file `*_test.go`, ~22.2k righe, 980 funzioni `Test*`.
- **E2E bash**: `.sdlc/e2e` (1369 righe, 69 check) e `.sdlc/e2e-security` (511 righe, 35 check).
- **Manuali**: `manual-tests/` (fuori CI, non valutati nel punteggio).

Verifiche eseguite:

- `go test -cover`, poi `-coverpkg=./...` (copertura cross-package).
- `-race`, poi `-count=3 -shuffle=on`: tutto verde, nessun test instabile osservato.
- 4 mutation test manuali mirati, riportati sotto.

---

## 0. Stato delle correzioni (2026-12-08)

Tutte le 18 issue sono state risolte.

| ID | Correzione |
|---|---|
| T-01 | Aggiunti i sentinel `config.ErrInvalidProfileName` e `config.ErrProfileNotFound`, che `errors.Is` riconosce e che lasciano invariati i messaggi per l'utente. Aggiunto un test a tabella diretto su `ValidateProfileName`. Nei test di traversal il file bersaglio ora esiste davvero, così un "not found" non può nascondere una validazione mancante. Con la validazione disattivata, tutti i casi ora falliscono. |
| T-02 | Nuovi test per `readSubIDRange` e `buildIDMapArgs` (`idmap_test.go`), per `mergeResourceLimits` (merge campo per campo lungo `extends`), per `InitLocal` e per `runScope` (exit 127). `expandAliases` è stata separata nella funzione pura `aliasArgs`, testata a tabella. |
| T-03 | Gli e2e di rete ora usano un server HTTP locale sul loopback dell'host, quindi non dipendono più da google.com. Un check negativo passa solo se la sandbox è partita (sentinella `SANDBOX_UP`) e curl esce con codice 6 o 7. |
| T-04 | Asserzioni `errors.Is` sui sentinel e su `fs.ErrNotExist`, oppure sul messaggio specifico, in circa 30 test che prima verificavano solo `err != nil`. Il test `extends_traversal_bareNameSlash` dichiarava un comportamento opposto alla documentazione e passava per caso: è stato sostituito da un test del comportamento documentato (un valore con `/` è un path di file). |
| T-05 | Introdotto il seam `clock` in `cmd/inner`. I test in `boundary_test.go` coprono i boundary di token, retention dei log e dimensione degli args file. Le 5 mutazioni `>`/`>=` che prima sopravvivevano ora vengono rilevate. |
| T-06 | Margini temporali allargati: idle timeout di 1 s con pause da 100 ms (10x), RequestTimeout lontano dalla finestra di probe, child del relay che vive 2 s. |
| T-07 | Helper `testutil.TempHome` nei test. La suite passa anche con `HOME` non impostata. Il test del gitconfig ora usa un `.gitconfig` controllato e verifica davvero cosa viene rimosso. |
| T-08 | CI: `go test` gira con `-race -shuffle=on` e con copertura cross-package, con una soglia minima dell'80% (`MIN_COVERAGE`). Il job `ci` ora installa `dbus` e `xdg-dbus-proxy`. Gli e2e hanno una modalità `E2E_STRICT`: uno skip che non corrisponde a `E2E_ALLOWED_SKIPS` fa fallire il job. |
| T-09 | Aggiunti gli helper `testutil.ReadFile` e `testutil.WriteFile`. Le chiamate `os.WriteFile`, `MkdirAll`, `Symlink` e `Chmod` usate nell'Arrange ora controllano sempre l'errore. |
| T-10 | Tutti i test a tabella usano `t.Run`. |
| T-11 | `wrapWithLimits` è verificato sul vettore di argomenti esatto (`slices.Equal`), non su sottostringhe. |
| T-12 | Lo skip condizionato sulla precondizione è diventato `t.Fatal`. Anche `git init` fallito è ora un fallimento del test, non uno skip. |
| T-13 | Ogni file temporaneo è creato in `t.TempDir()`. Le directory create dal codice di produzione vengono rimosse con `t.Cleanup`. Il `defer os.Setenv` ridondante è stato eliminato. I test su token e log usano il clock fissato invece di `time.Now()`. |
| T-14 | Nuovo package `internal/testutil`, importato solo dai test, con `TempHome`, `ReadFile`, `WriteFile`, `WriteText`, `WriteProfile`, `IndexSeq`, `HasSeq` e `LastIndexSeq`. Sostituisce le copie per package e i duplicati `hasSeq`/`indexSeq`. Nei test di `cmd/inner` il setup di systemd-run è centralizzato in `withFakeSystemdRun` e quello delle credenziali in `writeCredsJSON`. `WriteProfile` elimina circa 176 ripetizioni del path dei profili. Il contenuto TOML resta volutamente inline: è il formato reale scritto dall'utente, e un builder lo nasconderebbe. |
| T-15 | `TestMain` di `cmd/inner` è stato spostato in `main_test.go`, con un commento che documenta ogni override. `t.Parallel()` è stato aggiunto a 471 test in `internal/*`: solo quelli che non toccano variabili d'ambiente, directory corrente o variabili di package, anche attraverso gli helper che chiamano. La suite resta stabile con `-race -shuffle=on` ripetuto. |
| T-16 | Convenzione di naming documentata in `docs/content/development.md` (sezione "Writing tests"). 28 test rinominati: i nomi generici (`_basic`, `_ok`, `_simple`), i suffissi in maiuscolo e i nomi che non dicevano né condizione né risultato atteso. |
| T-17 | I commenti con riferimenti storici sono stati riscritti per descrivere il comportamento. I numeri "issue #N" citati nei commenti non corrispondevano alle issue di GitHub e sono stati rimossi; resta solo un link completo alla #21, che corrisponde. Le sigle T3/T5/T6/T8 ora rimandano esplicitamente a `docs/tasks/java-pinning.md`. |
| T-18 | `TestVersionNotEmpty` è stato sostituito da tre test: il file `VERSION` è semver, i default senza ldflags sono valori segnaposto, e `inner version` stampa i metadati iniettati. Rimossi i metodi morti `Report.HasCriticalFailures` e `Report.HasHighFailures`. |

**CI su GitHub (2026-12-08).** Il primo run con `-race` è fallito per un data race reale in `TestRun_checksOverlap`. `dialFn` viene chiamata in parallelo dal probe di rete e dal check del docker socket. Il secondo caso si verifica solo sugli host che hanno Docker, come i runner GitHub: per questo il problema non era riproducibile in locale. Il flag è ora un `atomic.Bool`. `newChecker` fissa inoltre `DockerSocketPath` su un path che non esiste mai, così i test del checker non dipendono più dalla presenza di Docker sull'host.

## 1. Valutazione sintetica (stato iniziale)

**Score complessivo: 78 / 100**

| Area | Voto | Nota |
|---|---|---|
| Naming | 7/10 | Descrittivo ma con convenzione non uniforme |
| Descrizione / leggibilità | 8/10 | Commenti "perché" eccellenti, messaggi got/want quasi ovunque |
| Commenti | 8/10 | Coerenti; alcuni riferimenti storici opachi |
| Precisione verifiche | 6/10 | Path di errore spesso verificati solo con `err != nil` |
| Copertura semantica | 7/10 | 83.8% statement (cross-pkg), ma boundary e alcuni path di sicurezza scoperti |
| Determinismo | 8/10 | Seam iniettabili, fake resolver; restano clock reale, sleep, HOME reale e rete reale negli e2e |
| Manutenibilità | 7/10 | Helper con `t.Helper()`, ma duplicazioni e nessun builder per i profili |
| Anti-pattern | 7/10 | Alcuni test passano anche con la logica rotta (dimostrato) |

### Principali punti di forza
- **Volume e copertura alti**: 980 test e **83.8%** di statement coverage cross-package. `isolator` e `profile` sono al 92.7%, `sandbox` al 91%.
- **Determinismo progettato**: seam iniettabili (`statFn`, `evalSymlinksFn`, `ptmxUsableFn`, `fakeResolver`, `dialFn`) e `t.TempDir()` (387 usi) e `t.Setenv` (144 usi) usati in modo corretto. La suite è stabile con `-race` e con `-shuffle` ripetuto.
- **Assertion strutturali sugli argomenti bwrap**: helper come `hasSeq`, `indexSeq` e `lastIndexOfSeq` verificano sottosequenze **ordinate** (es. `TestBuild_tmpfsSlashTmp_comesAfter_rootBind`), non semplici substring.
- **Commenti che spiegano il "perché"** (es. `TestBuild_neverBindsDevPtmx`, `TestRun_checksOverlap`). Spesso dimostrano il comportamento con l'ordine degli eventi invece che con il wall-clock.
- **Test negativi di sicurezza numerosi**: denylist, fail-closed, metadata endpoint, loopback, git credentials.
- **E2E reali in CI**: una vera bwrap e un vero proxy, con un job dedicato.

### Principali criticità
1. **Alcuni test passano anche con la logica rotta.** Togliendo `ValidateProfileName` da `LoadProfile`, 3 dei 5 test di path traversal restano verdi (T-01).
2. **I test negativi di rete negli e2e danno PASS per qualsiasi errore**: curl assente, rete giù, inner che non parte (T-03).
3. **Funzioni rilevanti per la sicurezza o la correttezza hanno lo 0% di copertura**: `buildIDMapArgs`, `readSubIDRange`, `expandAliases`, `mergeResourceLimits` (T-02).
4. **Path di errore poco precisi**: 75 `if err == nil`, solo 5 `errors.Is/As` e nessun sentinel error in produzione (T-04).
5. **Boundary non testati**: le mutazioni `>` → `>=` sopravvivono; `time.Now()` non è iniettabile in produzione (T-05).

---

## 2. Analisi per categoria (sintesi)

### Naming
- Nomi prevalentemente nella forma `Test<Unit>_<condizione>[_<atteso>]`, per esempio `TestBuild_sshKeys_allowedNotHidden` e `TestClaudeTokenExpiresWithin_tokenExpiresSoon_returnsTrue`. Sono buoni.
- La convenzione non è uniforme:

  | Forma del nome | Test |
  |---|---|
  | Senza underscore (`TestExpandPathEnvVar`) | 61 |
  | Con un underscore | 606 |
  | Con due o più underscore | 313 |

  Anche il casing è misto: `_HasBothOpencodeMounts` accanto a `_hiddenByDefault`.
- 7 nomi usano suffissi generici (`_basic`, `_ok`, `_simple`) e non dicono quale risultato ci si aspetta.
- Fixture e helper hanno nomi chiari: `testIsolatorAllExist`, `danglingSSHIsolator`, `makeClaudeHome`.

### Descrizione e leggibilità
- Go non ha `@DisplayName`. L'equivalente qui è il commento sopra il test, presente in 228 test su 980 (23%): è presente dove serve di più (sicurezza, concorrenza).
- I messaggi delle assertion sono quasi sempre nella forma `got X, want Y` e includono gli args completi. È un ottimo livello per il debug.
- La struttura Arrange/Act/Assert è implicita ma riconoscibile. I test sono corti: il più lungo ha 110 righe e la mediana è sotto le 25.

### Commenti
- In generale i commenti sono coerenti con il comportamento del test. Non ho trovato commenti obsoleti evidenti.
- Alcuni rimandano a una storia che il lettore non vede: "without the fix", "used to", "#6:", "(T6)" (T-16).

### Precisione delle verifiche
- Nel package `isolator` la precisione è alta: verifica di sequenze ordinate e dei valori esatti di `--setenv`.
- In `cmd/inner` si usano 342 `strings.Contains`, spesso su args uniti con `strings.Join` (T-11).
- Sui path di errore prevale il solo `err != nil` (T-04).
- Le interazioni con le dipendenze si verificano con fake che registrano le chiamate (es. un `fakeDBusProxy` che scrive i propri args su file), non con un framework di mock. Non c'è over-mocking.

### Copertura semantica
- I casi nominali e i negativi di sicurezza sono ben coperti. La concorrenza è testata: `TestRun_checksOverlap`, `TestRun_orderIsStable`, il cap del proxy.
- I timeout sono testati: `TestLauncher_timeout_killsProcess`, idle tunnel.
- Restano dei buchi:
  - boundary (T-05);
  - funzioni a 0% (T-02);
  - `ValidateProfileName`, che non ha alcun test diretto.

### Determinismo e stabilità
- La suite non ha mostrato instabilità in 4 esecuzioni (1 con `-race`, 3 con `-shuffle`).
- Restano alcuni rischi:
  - **Clock reale.** `time.Now()` compare 33 volte nei test e non è iniettabile nel codice (`cmd_log.go:254`, `sandbox_claude.go:276`).
  - **Sleep con margini stretti.** Ci sono 10 `time.Sleep`, per esempio pause da 60 ms contro un idle timeout di 200 ms (T-06).
  - **HOME reale.** `os.UserHomeDir()` viene letto dall'ambiente con l'errore ignorato (T-07).
  - **Rete esterna.** Gli e2e contattano `www.google.com` (T-03).
- Non si usa `math/rand`, quindi il seed non è un problema.

### Manutenibilità
- Gli helper usano correttamente `t.Helper()` (62 occorrenze) e `t.Cleanup` (39 occorrenze).
- Ci sono duplicazioni (T-14), errori ignorati nella fase di Arrange (T-09), tabelle di test senza `t.Run` (T-10) e un `TestMain` globale "nascosto" (T-15).
- Manca un builder per profili e `RunConfig`: il TOML è scritto inline in molti test.

### Anti-pattern rilevati
- **Test che passano con la logica sbagliata**: T-01 (dimostrato), T-03, T-18.
- **Test negativi deboli**: T-03, T-04.
- **Test di implementazione**: pochi. Le assertion sugli args di bwrap sono di fatto il contratto del modulo e sono accettabili.
- **Snapshot o golden test**: nessuno, quindi non c'è rischio di snapshot troppo ampi.
- **Assertion multiple non correlate**: rare. I test sono generalmente mono-scenario.

---

## 3. Issue

Legenda priorità: **Alta** = un bug reale può passare inosservato; **Media** = rischio di instabilità o di diagnosi difficile; **Bassa** = igiene e manutenibilità.

### T-01 · I test di path traversal passano anche senza validazione · **Alta**
**Dove**: `internal/config/loader_test.go`: `TestLoadProfile_traversal_backslashInName`, `_dotdotName`, `_dotdotComponent`.

**Problema**: i test chiamano `LoadProfile` su una `t.TempDir()` vuota e verificano solo `err != nil`. Così l'errore arriva comunque, come "profile not found".

**Prova (mutation test)**: ho reso no-op `ValidateProfileName` alla riga `loader.go:349`. Il risultato:

| Test | Esito |
|---|---|
| `_slashInName` | FAIL |
| `_doesNotReachOutsideProfilesDir` | FAIL |
| `_backslashInName` | PASS |
| `_dotdotName` | PASS |
| `_dotdotComponent` | PASS |

Inoltre `ValidateProfileName` non ha alcun test diretto.

**Perché conta**: la protezione dal path traversal è una garanzia di sicurezza. Se la validazione regredisce, la suite resta verde.

**Fix**:
```go
var ErrInvalidProfileName = errors.New("invalid profile name") // in loader.go

func TestValidateProfileName(t *testing.T) {
    for _, tc := range []struct{ name string; wantErr bool }{
        {"claude", false}, {"my-prof_1", false},
        {"", true}, {"..", true}, {"../x", true}, {"foo/../bar", true},
        {`foo\bar`, true}, {"/abs", true}, {".", true},
    } {
        t.Run(tc.name, func(t *testing.T) {
            err := ValidateProfileName(tc.name)
            if gotErr := errors.Is(err, ErrInvalidProfileName); gotErr != tc.wantErr {
                t.Fatalf("ValidateProfileName(%q) err=%v, wantErr=%v", tc.name, err, tc.wantErr)
            }
        })
    }
}
// Nei test di LoadProfile: errors.Is(err, ErrInvalidProfileName),
// e creare il file bersaglio, così che "not found" non possa mascherare il bug.
```

### T-02 · Funzioni rilevanti per sicurezza e correttezza allo 0% di copertura · **Alta**
**Dove**: la copertura è misurata con `-coverpkg=./...`.

| Funzione | Copertura | Rischio |
|---|---|---|
| `cmd/inner/cmd_run.go` `buildIDMapArgs`, `readSubIDRange` | 0% | Mapping uid/gid passato a `newuidmap`/`newgidmap`. Il parsing di `/etc/subuid` (commenti, righe malformate, match per nome o per uid) non è verificato. |
| `cmd/inner/root.go` `expandAliases` | 0% | Il contratto documentato "un alias non oscura mai un comando built-in" non ha test. |
| `internal/config/merge.go` `mergeResourceLimits` | 0% | L'override di `[sandbox.limits]` tramite `extends` non è testato. Un errore qui fa perdere silenziosamente i limiti di memoria, CPU e pid. |
| `cmd/inner/cmd_scope.go` `runScope`, `internal/setup` `InitLocal` | 0% | Comandi esposti all'utente. |

**Fix**:
- `readSubIDRange` legge già un path passato come parametro: basta un test a tabella con file in `t.TempDir()`. Casi da coprire: match per nome, match per uid, commento, riga malformata, uid assente.
- `expandAliases` legge `os.Args`: va resa pura, per esempio `expandAliases(root, aliases, args []string) []string`, e poi testata a tabella. Casi: built-in con lo stesso nome dell'alias, flag, alias vuoto, argomenti in coda.
- `mergeResourceLimits`: test con un parent che ha `memory="2G"` e un child che ridefinisce solo `cpu`, verificando che `memory` venga ereditata.

### T-03 · I check negativi di rete negli e2e danno PASS per qualsiasi errore e dipendono da internet · **Alta**
**Dove**: `.sdlc/e2e`: "no-network profile: curl correctly blocked" (circa riga 379) e "allowlist: a direct connection bypassing the proxy fails" (circa riga 503). Il check positivo chiama `https://www.google.com`.

**Problema**: `if run_sandbox ... curl ...; then fail; else pass` dà PASS in tutti questi casi:
- curl non è installato;
- inner fallisce prima di avviare la sandbox (profilo non valido, bwrap mancante);
- il runner è offline.

In tutti questi casi l'isolamento non viene verificato. Il check positivo, inoltre, dipende da un servizio esterno.

**Perché conta**: se `--unshare-net` regredisse mentre il runner è offline, il check risulterebbe comunque verde. E un'interruzione di google.com fa fallire la CI senza che ci sia alcun bug.

**Fix**:
```bash
OUT=$(run_cmd "$NONET" 'echo SANDBOX_UP; curl -s --connect-timeout 3 http://example.invalid -o /dev/null; echo "rc=$?"' 2>&1)
grep -q SANDBOX_UP <<<"$OUT" || fail "no-network: sandbox did not start ($OUT)"
grep -qE 'rc=(6|7)' <<<"$OUT" && pass "no-network: resolve/connect fails" || fail "no-network: unexpected ($OUT)"
```
Per il caso positivo, conviene un server HTTP locale sull'host (`python3 -m http.server` su `127.0.0.1`) con un profilo `network=true`. Anche la condizione "la rete funziona" va verificata fuori dalla sandbox, come controllo.

### T-04 · I path di errore sono verificati solo con `err != nil` · **Media**
**Dove**: circa 75 `if err == nil`, solo 5 `errors.Is/As` in tutta la suite e nessun sentinel error esportato in produzione. Esempi:
- `TestLoadArgsFile_missing`
- `TestProfileShow_notFound`
- `TestWriteOverride_unknownManager`
- `TestParseMount_invalidMode`
- `TestProfileClone_*` (src mancante, dst esistente)
- `TestLoadProfile_traversal_*`

**Problema**: il test passa anche se l'errore nasce per un motivo diverso da quello dichiarato, per esempio un errore di I/O al posto di un errore di validazione. T-01 ne è un caso concreto.

**Fix**: introdurre sentinel o tipi di errore nei package `config`, `profile` e `cmd` (`ErrProfileNotFound`, `ErrInvalidProfileName`, `ErrArgsFileTooLarge` e simili) e verificarli con `errors.Is`. Come soluzione minima, verificare almeno un frammento del messaggio, come già fanno `TestLoadArgsFile_tooLarge` e `TestParseMount_modes`.

### T-05 · Boundary non testati e clock non iniettabile · **Media**
**Prova (mutation test)**: queste mutazioni lasciano la suite verde.

| Codice | Mutazione | Esito |
|---|---|---|
| `cmd_run.go:669/679` | `size > argsFileMaxSize/WarnSize` → `>=` | PASS |
| `sandbox_claude.go:276` | `time.Now().Unix() >= ts` → `>` | PASS |

**Problema**:
- I test usano solo `max+1`, oppure offset di ±1 ora rispetto a `time.Now()`. Mancano i casi `== limite`.
- `time.Now()` è chiamato direttamente in produzione (`cmd_log.go:254`, `sandbox_claude.go:276`): un test esatto sul limite è impossibile senza race contro il clock.

**Fix**:
```go
var now = time.Now // seam di package, oppure campo nowFn su App
// test:
now = func() time.Time { return fixed }; t.Cleanup(func(){ now = time.Now })
// casi: size == argsFileMaxSize (accettato), == max+1 (rifiutato);
// expiresAt == fixed.Unix() (scaduto), == fixed.Unix()+1 (valido);
// log ModTime == cutoff (non rimosso), cutoff-1ns (rimosso).
```

### T-06 · Test basati sul tempo con margini stretti · **Media**
**Dove**:
- `internal/netproxy/proxy_test.go`:
  - `TestConnect_oneWayTrafficKeepsTunnelAlive`: pause da 60 ms contro un idle timeout di 200 ms, circa 3x di margine;
  - `TestConnect_idleTunnelIsReclaimed`;
  - il test del cap: polling di 1 s.
- `internal/sandbox/checker_test.go` `TestRun_orderIsStable`: `sleep 0.2` e uno sleep di 100 ms.
- `internal/executor/launcher_test.go` `TestLauncher_timeout_killsProcess`: `sleep 30`, timeout 1 s, soglia 10 s.

**Problema**: sono stabili in locale, ma su runner saturi o in un'esecuzione con `-race` molto carica una pausa di 60 ms può superare i 200 ms. Il test di "one-way traffic" fallirebbe senza alcun bug.

**Fix**:
- Rendere `IdleTimeout` e le pause proporzionali: per esempio timeout di 1 s e pause di 100 ms (10x di margine).
- Meglio ancora, iniettare un timer o un clock nel proxy.
- Per `orderIsStable`, sincronizzare con i canali invece che con gli sleep (stesso pattern di `TestRun_checksOverlap`).

### T-07 · Dipendenza dalla HOME reale, con errore ignorato · **Media**
**Dove**:
- `home, _ := os.UserHomeDir()` in `internal/isolator/bwrap_test.go` (8 occorrenze), `bwrap_runtime_test.go:89`, `config/expand_test.go:12`, `config/untrusted_test.go:25`, `cmd/inner/remote_profile_test.go:460`.
- In `internal/profile` e `internal/setup` lo stesso caso è gestito con `t.Skip("no home directory")`.

**Problema**: il risultato dipende dalla macchina. Con `HOME` non impostata, `home` diventa `""` e i test verificano `"/.ssh"`, cioè un comportamento diverso da quello voluto, oppure vengono saltati in silenzio. Il package `isolator` ha già il seam `homeDir` (usato in `bwrap_home_test.go`), ma lo usa solo in parte.

**Fix**: in ogni test, `t.Setenv("HOME", t.TempDir())`, oppure il seam `homeDir` in tutto il package. Eliminare i `t.Skip` legati alla HOME.

### T-08 · I test negativi di rete e di dbus non vengono mai eseguiti in CI · **Media**
**Dove**: `.sdlc/ci` e `.github/workflows/ci.yml`.

**Problema**:
- Il job `ci` esegue `go test` senza `-race` e senza `-shuffle`, e non imposta una soglia di copertura.
- Il job `ci` non installa `xdg-dbus-proxy` e `dbus-daemon`, quindi `TestStartDBusProxy_real` viene saltato.
- `e2e-security` termina con exit 0 anche con molti `[SKIP]`: un runner degradato appare verde.

**Fix**:
- `go test -race -shuffle=on -count=1 ./...` nel job `ci`.
- Installare `dbus-daemon` e `xdg-dbus-proxy` anche nel job `ci`.
- Variabile `E2E_STRICT=1` in CI: se il numero di skip è maggiore di zero, exit 1, oppure una allowlist di skip attesi.
- Soglia di copertura (per esempio 80%) con `-coverpkg=./...`.

### T-09 · Errori ignorati nella fase di Arrange · **Media**
**Dove**:
- 24 chiamate `os.WriteFile`, `os.MkdirAll` o `os.Symlink` senza controllo dell'errore: `sandbox_dbus_test.go` (9), `sandbox_copy_test.go` (8), `checker_sensitive_test.go` (3), `cmd_log_test.go` (3).
- Circa 200 assegnazioni `, _ :=`, tra cui `p, _ := newTestProxy(...)` e `b, _ := os.ReadFile(path)` in `containers/conf_test.go:37`.

**Problema**: se la preparazione fallisce, il test continua su uno stato inatteso. Può dare un falso PASS (nei test negativi) oppure un errore lontano dalla causa.

**Fix**: helper `mustWriteFile(t, path, data)` e `mustMkdirAll(t, path)` con `t.Helper()` e `t.Fatal`. I costruttori di test devono restituire `(T)` e chiamare `t.Fatal` internamente.

### T-10 · Test a tabella senza `t.Run` · **Media**
**Dove**: 48 cicli su tabelle contro soli 35 `t.Run` in tutta la suite. Esempi: `TestSplitArgs`, `TestExpandPath`, `TestAllowsHost_patterns`, `TestDiagnoseBwrapError`, `TestParseConfig`.

**Problema**:
- Non si può eseguire un singolo caso con `-run`.
- Un `t.Fatal` dentro il ciclo interrompe tutti i casi successivi.
- I nomi dei casi non compaiono nel report di `go test -v` o di JUnit.

**Fix**:
```go
for _, tc := range cases {
    t.Run(tc.name, func(t *testing.T) { ... })
}
```

### T-11 · Assertion su substring di args uniti · **Media**
**Dove**: `cmd/inner/cmd_run_test.go` `TestWrapWithLimits_wrapsCorrectly` e `_cpuNormalization`. In `cmd/inner` ci sono molti `strings.Contains(strings.Join(args," "), ...)` (342 `strings.Contains` nella suite).

**Problema**:
- Un controllo su `"-- bwrap"` non verifica che gli args originali di bwrap restino intatti e nello stesso ordine.
- `"--property=MemoryMax=4G"` darebbe PASS anche su `"--property=MemoryMax=4G0"`.
- Non viene verificato l'ordine opzioni → `--` → comando.

**Fix**: riusare in `cmd/inner` gli helper `hasSeq` e `indexSeq` del package `isolator`, spostandoli in un package `internal/testutil`, e verificare `got.Args[len(got.Args)-len(bwrapArgs):]` con `slices.Equal(..., bwrapArgs)`.

### T-12 · `t.Skip` condizionato alle precondizioni del test stesso · **Media**
**Dove**: `cmd/inner/sandbox_prepare_test.go` `TestPrepareSandbox_rollsBackEarlierStepsOnFailure`:
```go
if rc.ShimDir == "" { t.Skip("shim step did not run; nothing to assert about rollback") }
```

**Problema**: se un refactor cambia l'ordine degli step, il test diventa SKIP invece di FAIL e la regressione sul rollback passa inosservata.

**Fix**: se lo step degli shim deve girare prima del mount `safe-rw`, sostituire lo skip con `t.Fatal("precondition: shim step must run before the failing step")`. In alternativa, costruire una configurazione che garantisca l'ordine.

### T-13 · Gestione dei file temporanei incoerente · **Bassa**
**Dove**:
- `os.CreateTemp("", ...)` con `defer os.Remove` in `sandbox_claude_test.go` (circa 4 test `claudeTokenExpiresWithin_*`).
- `defer os.RemoveAll(filepath.Dir(path))` in `containers/conf_test.go`, `git/sanitizer_test.go` e `shim/builder_test.go`.
- In `cmd_run_test.go:938-940`, `t.Setenv("PATH", ...)` è seguito da un `defer os.Setenv("PATH", orig)` ridondante, che mescola due meccanismi di ripristino.

**Problema**: se il test va in panic prima del `defer`, restano file in `/tmp`. Il pattern è incoerente con il resto della suite (387 `t.TempDir()`).

**Fix**: `t.TempDir()` ovunque sia possibile, e rimuovere `origPATH` e il `defer os.Setenv`. Dove la produzione crea la propria directory temporanea (`WriteOverride`), registrare la pulizia con `t.Cleanup`.

### T-14 · Duplicazione di helper e di setup · **Bassa**
**Dove**:
- `hasSeq` e `indexSeq` in `bwrap_test.go` si duplicano (`hasSeq` equivale a `indexSeq(...) != -1`).
- Il setup "fake systemd-run + override di `systemdUserSessionAvailableFn`" è ripetuto in `cmd_run_test.go` (≥2 volte).
- Il file di credenziali temporaneo con `expiresAt` è ripetuto in `sandbox_claude_test.go` (≥4 volte).
- Il TOML dei profili è scritto inline in molti test di `config`, `cmd` e `profile`.

**Fix**:
- `hasSeq := func(a, n) bool { return indexSeq(a, n...) >= 0 }`.
- Helper `withFakeSystemdRun(t, script)` e `writeClaudeCreds(t, expiresAt)`.
- Un builder per i profili:
```go
p := testprofile.New("x").Network(false).Mount("/a", "/b", "rw").Extends("base").TOML()
```

### T-15 · `TestMain` di package nascosto e seam globali che impediscono `t.Parallel` · **Bassa**
**Dove**: il `TestMain` di tutto il package `cmd/inner` è in `sandbox_claude_test.go` e sovrascrive `dbusProxyLookPath` e `landlockABI` per **tutti** i test del package. Nella suite non c'è nessun `t.Parallel()`.

**Problema**: è difficile da scoprire, perché chi lavora su altri file del package non sa che `landlockABI` vale 0. Le variabili globali mutabili usate come seam impediscono di eseguire i test in parallelo.

**Fix**:
- Spostare `TestMain` in `main_test.go` con un commento che elenca gli override.
- Nel medio periodo, trasformare i seam globali in campi di `App`, `Checker` o `Isolator`, come già fatto con `iso.statFn`, e abilitare `t.Parallel()` nei package puri (`config`, `profile`, `netproxy/policy`).

### T-16 · Naming non uniforme · **Bassa**
**Dove**: tre stili di nome convivono (vedi §2) e il casing del suffisso è misto. Ci sono nomi generici:
- `TestLoadProfile_basic`
- `TestLoadProfileFromPath_basic`
- `TestLoadArgsFile_basic`
- `TestProfileValidate_ok`
- `TestProfileClone_ok`
- `TestProfileInstallFromURL_basic`
- `TestParseEnvVar_simple`

**Fix**: convenzione `Test<Unit>_<condizione>_<risultatoAtteso>` in lowerCamel, da documentare in `docs/content/development.md`. Per esempio: `TestLoadProfile_basic` → `TestLoadProfile_validGlobalProfile_returnsParsedFields`.

### T-17 · Commenti con riferimenti storici opachi · **Bassa**
**Dove**:
- `loader_test.go:1570` ("without the fix")
- `sandbox_claude_test.go:974` ("#6: ... used to")
- `contrib_test.go:74` ("(T6) ... ad hoc script")
- `git/sanitizer_test.go:287` ("It used to be")

**Fix**: descrivere il comportamento richiesto invece della storia. Se il riferimento serve, usare un link completo all'issue o alla PR.

### T-18 · Test di basso valore e codice morto · **Bassa**
**Dove**:
- `TestVersionNotEmpty` verifica solo che una costante non sia vuota.
- `sandbox.Report.HasCriticalFailures` e `HasHighFailures` non hanno né chiamanti né test.

**Fix**:
- Rimuovere `HasCriticalFailures` e `HasHighFailures`, oppure testarle se fanno parte dell'API.
- Sostituire `TestVersionNotEmpty` con un test che verifichi il formato (semver) o l'iniezione via `-ldflags`.

---

## 4. Riepilogo e priorità

| ID | Titolo | Priorità | Stima |
|---|---|---|---|
| T-01 | I test di traversal passano senza validazione | **Alta** | S |
| T-02 | Funzioni critiche allo 0% (idmap, alias, limits merge) | **Alta** | M |
| T-03 | I check negativi di rete e2e passano con qualsiasi errore; uso di internet | **Alta** | S |
| T-04 | Errori verificati solo con `err != nil` | Media | M |
| T-05 | Boundary non testati, clock non iniettabile | Media | M |
| T-06 | Test temporali con margini stretti | Media | S |
| T-07 | Dipendenza dalla HOME reale | Media | S |
| T-08 | CI senza race/shuffle/soglie, skip silenziosi | Media | S |
| T-09 | Errori ignorati nella fase di Arrange | Media | S |
| T-10 | Test a tabella senza `t.Run` | Media | S |
| T-11 | Assertion su substring di args uniti | Media | S |
| T-12 | `t.Skip` sulla precondizione del test | Media | XS |
| T-13 | File temporanei e `Setenv` incoerenti | Bassa | XS |
| T-14 | Duplicazione di helper, assenza di builder | Bassa | M |
| T-15 | `TestMain` nascosto, seam globali, nessun `t.Parallel` | Bassa | M |
| T-16 | Naming non uniforme | Bassa | S |
| T-17 | Commenti storici opachi | Bassa | XS |
| T-18 | Test banali e codice morto | Bassa | XS |

### Appendice: mutation test eseguiti

Ogni mutazione è stata ripristinata subito dopo l'esecuzione; il working tree è pulito.

| # | Mutazione | Esito della suite | Esito atteso |
|---|---|---|---|
| 1 | `LoadProfile`: salto di `ValidateProfileName` | 2 FAIL, **3 PASS** | tutti FAIL |
| 2 | `loadArgsFile`: `>` → `>=` sulle soglie | **PASS** | FAIL |
| 3 | `claudeTokenExpired`: `>=` → `>` | **PASS** | FAIL |
| 4 | prune dei log: `Before` → `!After` | PASS | equivalente salvo il caso `==`, accettabile |

In futuro, per sistematizzare i mutation test: `go-mutesting` o `gremlins` sui package `config`, `isolator` e `netproxy`.
