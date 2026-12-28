# Regler for agenter i GeekTerm

Gælder hele repositoryet. Læs [VERSION.md](VERSION.md) før ændringer, der kan påvirke version, pakning eller udgivelse.

## Før du ændrer noget

1. Kontrollér arbejdsmappe, branch, HEAD, upstream, lokale ændringer og eventuelle andre arbejdstræer med `git status -sb`, `git branch -vv`, `git log -1 --oneline` og `git worktree list`. Sammenhold med GitHub, når opgaven afhænger af den aktuelle hovedbranch eller en release. En lokal `origin/main` kan være forældet.
2. Læs `README.md`, `TODO.md`, `docs/FEATURES.md`, `docs/KNOWN-ISSUES.md`, `docs/ARCHITECTURE.md`, `docs/SECURITY-ARCHITECTURE.md` og relevante vejledninger. Hvis en fil mangler, kontrollér branch og projektets eksisterende dokumentation, før du opretter en erstatning.
3. Undersøg eksisterende kode og tests. Genbrug funktioner og projektets mønstre. Bevar brugerdata og andres ændringer. Skift ikke branch, nulstil ikke filer og omskriv ikke historik for at rydde op i andres arbejde.
4. Beskriv mål, acceptkriterier, risici, afhængigheder og testplan. Vælg den mindste komplette ændring. Prioritér stabilitet, opgraderinger og daglig brug før nye værktøjer, integrationer og udvidelser.

## Arkitektur og sikkerhed

- Bevar den lokale desktopapp med Go, Wails, React, TypeScript, xterm.js og SQLite. Pak ressourcer lokalt. Indfør ingen obligatorisk server, konto, internetforbindelse, telemetri eller betaling.
- Lokale terminaler, sessioner, søgning, scripts, beregninger, historik, import og backup skal kunne bruges uden internet. Test med blokeret netværk. Angiv præcist, hvilke processer og forbindelser der var blokeret.
- Eksterne tjenester skal være valgfrie. Lad brugeren styre afsendelse og synkronisering. Vis utilgængelighed og tidspunkt for cachede data. Bevar lokale data ved fejl.
- Brug godkendte credential providers, OS-nøglering og etablerede kryptobiblioteker. Gem referencer. Hold hemmeligheder ude af logs, argumenter, URL'er, almindelig frontend-state, rapporter og eksport. Udskriv aldrig signeringsnøgler.
- Verificér SSH-værtsnøgler og TLS-certifikater. Kræv tydelig handling ved ukendte eller ændrede identiteter. Begræns ukrypterede protokoller og kræv aktivt tilvalg.
- Behandl terminaloutput og importerede data som upålidelige. Vis forhåndsvisning og kræv bekræftelse før konfigurationsændringer, kommandoer til flere sessioner og destruktive handlinger. Giv ikke scripts, plugins eller AI fri adgang til filer, netværk eller hemmeligheder.
- Bevar dansk og engelsk, tastaturbetjening, skærmlæserstøtte, temaer og platformens egne menuer og dialoger.

## Test og dokumentation

1. Tilføj automatiserede tests af normalforløb, grænsetilfælde og fejl. Kør relevante tests, builds, lint og sikkerhedstjek. Undersøg årsagen til fejl. Svæk aldrig kontroller eller testkrav for at få grønt resultat.
2. Test ændringer i brugerflade, OS-integration og installation i den pakkede app. Et åbent vindue dokumenterer ikke, at terminalen viser tekst. Kontrollér tastetryk og synligt resultat. Brug isolerede testdata og luk kun processer, testen selv startede.
3. Kontrollér opgradering, backup og gendannelse på kopier. Skeln mellem Windows-installation for én bruger, alle brugere med Setup og MSI. Se [VERSION.md](VERSION.md).
4. Skeln mellem enhedstest, mocks, browser, pakket app, virtuel lab og fysisk udstyr. Rapportér platform, arkitektur, beståede og fejlede tests samt det, der mangler. En krydskompilering dokumenterer kun et build.
5. Opdatér relevante dele af `TODO.md`, `docs/FEATURES.md`, `docs/KNOWN-ISSUES.md`, testvejledninger og `CHANGELOG.md`. Gennemgå `git diff --check` og `git status -sb`. Hold genererede filer og testdata ude af ændringen.
6. Afslut med en kort rapport om ændringer, genbrug, testbeviser, offlineadfærd, begrænsninger, dokumentation og næste prioritet.

## Udgivelse kræver en udtrykkelig bestilling

Et ønske om en plan, versionsanbefaling eller release notes giver ingen tilladelse til at udgive. Ændr kun versionsfiler eller release-workflows, når opgaven kræver det. Opret ikke commits, push, pull requests, merges, tags eller releases uden brugerens udtrykkelige anmodning om den pågældende handling. En merge til `main` kan automatisk udgive programmet. Følg altid [udgivelsesreglerne](VERSION.md).
