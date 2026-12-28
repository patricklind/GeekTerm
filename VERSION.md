# GeekTerm · Versionsstyring og udgivelse

Denne fil beskriver reglerne. Find den aktuelle version i kildekoden, og bekræft den udgivne version på GitHub. Hold ikke et separat versionsnummer i denne fil.

## 1. Vælg version efter ændringernes virkning

Brug Semantic Versioning. Skriv offentlige versioner og Git-tags som `vMAJOR.MINOR.PATCH`. Brug tre heltal uden foranstillede nuller. Formater som `v1`, `v.0.2.0` og `0.2` er ugyldige.

| Ændring | Regel | Eksempel |
|---|---|---|
| Brud på kompatibilitet | Hæv MAJOR og nulstil MINOR og PATCH | v1.2.3 → v2.0.0 |
| Bagudkompatibel funktion | Hæv MINOR og nulstil PATCH | v1.2.3 → v1.3.0 |
| Bagudkompatibel fejlrettelse eller lille sikker rettelse | Hæv PATCH | v1.2.3 → v1.2.4 |
| Kun dokumentation, tests eller interne ændringer uden brugereffekt | Behold versionen | Ingen release |

Vælg det højeste relevante niveau i den samlede ændring. Vurdér kompatibilitet for sessionsdata, konfiguration, CLI, scripts, eksportformater og opdateringer. Udgiv aldrig alene for at rette et versionsnummer.

**Før v1.0.0** er GeekTerm under udvikling. API og funktioner kan ændre sig hurtigere. Brug PATCH til kompatible rettelser og MINOR til nye funktioner. Et nødvendigt kompatibilitetsbrud i v0-serien kræver særskilt vurdering, mindst et nyt MINOR-nummer, tydelig advarsel og dokumenteret migration og gendannelse. Overgangen til v1.0.0 kræver en bevidst stabilitetsbeslutning med dokumenterede kompatibilitetsløfter, sikkerhed, platformstests og gennemprøvet opgradering.

**Repositoryets format undtager interne værdier fra v-præfikset.** Go, npm, installationspakker og changelog bruger eksempelvis `1.2.3`. Tagget er `v1.2.3`. Scripts tilføjer eller fjerner præfikset. Bevar konventionen, så pakning, versionskontrol og udtræk af release notes virker. Eventuelle testudgaver med suffix følger projektets særskilte prerelease-flow i `docs/RELEASING.md`.

## 2. Undersøg grundlaget før et forslag

Kør læsekommandoer i det relevante arbejdstræ. Brug en opdateret klon med fuld historik og tags til sammenligningen.

```sh
git status -sb
git branch -vv
git log -1 --oneline
git tag --sort=-v:refname
git ls-remote --heads --tags origin
gh release list --repo patricklind/GeekTerm --limit 20
gh api repos/patricklind/GeekTerm/releases/latest --jq '.tag_name'
gh run list --repo patricklind/GeekTerm --workflow build.yml --limit 10
```

- Sammenhold GitHubs seneste offentliggjorte normale release, tags, `main`, changelog og versionsfiler. Et tag kan eksistere, mens releasejobbet stadig kører. Drafts og prereleases tæller ikke som seneste normale release.
- Sammenlign det verificerede release-tag med den påtænkte commit via `git log --oneline TAG..HEAD` og `git diff --stat TAG..HEAD`. Erstat TAG med det faktiske tag. Gennemgå også diffen, staged filer og usporede filer separat. Lokale forslag indgår ikke i et offentliggjort tag.
- Klassificér brud, nye funktioner, rettelser og interne ændringer. Angiv manglende oplysninger frem for at gætte. Kontrollér, at nummeret er ledigt på GitHub. Genbrug eller flyt aldrig et tag.

## 3. Forbered ændringen på en arbejdsbranch

1. Tag udgangspunkt i den verificerede `main`. Brug en afgrænset arbejdsbranch og en gennemgået pull request. Projektets releasebranch er `main`.
2. Ved en bestilt versionsændring skal `const Version` i `internal/app/services.go`, `version` i `frontend/package.json` og både topniveau og `packages[""].version` i `frontend/package-lock.json` stemme overens. Undgå utilsigtede afhængighedsændringer.
3. Skriv en ikke-tom sektion som `## 1.2.3` i `CHANGELOG.md`. Brug skabelonen nedenfor. Inden valget er godkendt, behold udkast under `## Unreleased`. Brug underoverskrifter på niveau tre, da scripts afgrænser versioner ved niveau to.
4. Gennemgå `packaging/release/notes.md`, downloadlinks og installationsvejledning. `packaging/release/notes.sh` kombinerer skabelon og changelog. Teksten skal passe til den faktiske installationsform.
5. Kontrollér `docs/RELEASING.md`, `packaging/release/tag.sh` og `.github/workflows/build.yml` i den aktuelle revision. Stop ved en uafklaret forskel mellem regler, versioner og workflow.

## 4. Krav før tag og publicering

Lokale kontroller fra repositoryets rod, når afhængighederne er tilgængelige:

```sh
git diff --check
DRY_RUN=1 sh packaging/release/tag.sh
make test
make scan
make sbom
```

Dry-run opretter intet tag og ser kun lokale tags. Sikkerhedsscanning kan kræve internet. Kør platformsspecifikke tests på de relevante maskiner.

- Kontrollér review og GitHub Actions for præcis den commit, der skal udgives. Kræv versionskontrol, changelog, formatering, workflow-lint, Go vet, Go-tests med race-detektor på macOS, TypeScript, frontendtests, produktionsbuild, relay-tests, sårbarhedsscanning og komponentlister.
- Kontrollér macOS-pakker og Windows AMD64/ARM64-builds, opstart samt relevante installationer. Test terminalinput og synligt output ved terminalændringer. Test offlineopstart og gendannelse med isolerede data. Dokumentér platforme og manglende bevis. Lov ikke Linux-pakker uden verificerede builds.
- For Windows gælder nedenstående matrix. Brug rene testmaskiner og separate datamapper. Kontrollér åbning efter opdatering, version, brugerdata og afinstallation. Ved fejl skal den eksisterende installation fortsat kunne åbnes.

| Installation | Forventet opdatering | Testbevis |
|---|---|---|
| Setup for én bruger | Opdater den skrivbare app uden administratorrettigheder | Kontrollér den installerede kopi, HKCU, ny binær og genstart. En portabel opdatering og en separat installationstest beviser ikke hele forløbet |
| Setup for alle brugere | Samme Setup-type med administratorgodkendelse | Kontrollér HKLM, afvisning af forkert checksum, opdatering og genstart |
| MSI | MSI til korrekt arkitektur med administratorgodkendelse | Kontrollér registreret pakke, afvisning af forkert checksum, versionsskift og genstart |

Test også afvist UAC på en interaktiv Windows-maskine. En allerede privilegeret CI-runner beviser ikke denne dialog. Windows-installationer for alle brugere fra før v0.10.0 kræver først en manuel opgradering til v0.10.0 eller nyere.

## 5. Udgiv via GitHub Actions

**Kun ved udtrykkelig godkendelse af udgivelsen.** En merge med nyt versionsnummer kan være sidste manuelle trin. Kontrollér beskyttelsesreglerne for miljøet `release` før merge. Antag ikke, at en reviewer stopper processen.

1. Efter godkendt review og beståede checks merges den godkendte ændring til `main`. Kontrollér igen commit og workflowresultat. Ved fejl skal årsagen afklares før fortsættelse.
2. Workflowets tag-job kalder `packaging/release/tag.sh`. Det kontrollerer versionsrækkefølge og changelog, opretter og pusher det nye tag og starter `build.yml` på tagget. Kør ikke en parallel manuel tagning.
3. Tagbygningen gentager kontrollerne. Release-jobbet bruger GitHub-miljøet `release`. Godkend kun en eventuel deployment efter kontrol af tag, commit og builds. Signeringsnøglen `UPDATE_KEY` må ikke vises eller kopieres ind i repositoryet.
4. Jobbet genererer tekst, signerer opdateringsmanifestet for normale releases, attesterer filer, beregner checksums og opretter GitHub Release med `gh release create` og `--verify-tag`. En eksisterende release må ikke overskrives.
5. Rapportér faktisk tag, commit, GitHub-link, jobresultat og verificerede filer. Skeln tydeligt mellem forslag, oprettet tag, igangværende build og offentliggjort release.

## 6. Kontrollér downloads

For en normal release forventes 12 filer. Her står X.Y.Z for versionen uden v.

- macOS har `GeekTerm-X.Y.Z.dmg`, `GeekTerm-X.Y.Z.pkg` og `GeekTerm-X.Y.Z-macos.zip`.
- Windows har `GeekTerm-X.Y.Z-setup.exe`, `GeekTerm-X.Y.Z-x64.msi`, `GeekTerm-X.Y.Z-arm64.msi`, `GeekTerm-X.Y.Z-windows-amd64.exe` og `GeekTerm-X.Y.Z-windows-arm64.exe`.
- Komponentlisterne er `GeekTerm-X.Y.Z-core.cdx.json` og `GeekTerm-X.Y.Z-interface.cdx.json`.
- Kontrollér også `update.json` og `SHA256SUMS`.

Eksempel på efterkontrol på macOS. Sæt TAG til den verificerede udgivelse. Kommandoerne læser GitHub og skriver kun downloadede filer i en ny midlertidig mappe.

```sh
set -eu
TAG=v0.10.0
repo=patricklind/GeekTerm
dir=$(mktemp -d)
gh release view "$TAG" --repo "$repo"
gh release download "$TAG" --repo "$repo" --dir "$dir"
cd "$dir"
shasum -a 256 -c SHA256SUMS
hdiutil verify "GeekTerm-${TAG#v}.dmg"
gh attestation verify "GeekTerm-${TAG#v}.dmg" --repo "$repo"
```

Sammenhold filnavne, størrelser, alle 11 checksumlinjer og downloadlinks. Verificér oprindelsen af de relevante artefakter og manifestets signatur med projektets opdateringskode. Prøv installering og opgradering fra den foregående udgave på testmaskiner. En checksum alene dokumenterer hverken signatur eller fungerende installation.

## 7. Fejl og gendannelse

- Stop ved fejlede checks eller uafklaret versionskonflikt. Ved midlertidig infrastrukturfejl kan samme job genkøres på det uændrede tag efter godkendelse.
- Ved kodefejl i et tag skal rettelsen gennem review og have et nyt nummer. Brug PATCH til en kompatibel rettelse. Flyt aldrig et eksisterende tag, og erstat aldrig filer under det samme versionsnummer.
- Ved risiko for datatab skal berørte brugere advares, og videre udrulning afklares. Test gendannelse fra en backup i en separat mappe. Åbn ikke en migreret database med en ældre app uden verificeret kompatibilitet.
- Dokumentér berørte versioner, konsekvens, midlertidig løsning, regressionstest og verificeret rettelse.

## 8. Skabelon til release notes

```markdown
## X.Y.Z

### Nye funktioner
- Beskriv den konkrete brugerværdi eller skriv Ingen.

### Fejlrettelser
- Beskriv symptomet og rettelsen.

### Kompatibilitetsbrud
- Angiv berørte brugere, migration og mulighed for gendannelse eller skriv Ingen.

### Kendte begrænsninger
- Angiv berørte platforme, manglende test og eventuelle løsninger.

### Installation og opgradering
- Angiv korrekt pakke, krav til administratorrettigheder, backup og eventuelle manuelle trin.
```
