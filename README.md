# Stim

Ett webgrensesnitt for alle torrentklientene dine. Stim samler torrentene fra flere
instanser – også av ulike klienttyper – i én liste, og snakker direkte med hver klient
over klientens eget API.

**Støttede klienter**

| Klient | Testet mot | Kobler til |
| --- | --- | --- |
| qBittorrent | 4.6.7 og 5.3.0 | WebUI-API-et (`/api/v2`) |
| Deluge | 2.2.0 | JSON-RPC i webgrensesnittet (`/json`) |
| Transmission | 4.0.5 | RPC (`/transmission/rpc`) |
| rTorrent | 0.9.8, direkte og bak ruTorrent | XML-RPC (`/RPC2`, eller ruTorrents httprpc-plugin) |

Adapterlaget er laget for at nye klienter kan legges til uten å røre resten av koden, se
[Legge til en ny klienttype](#legge-til-en-ny-klienttype).

## Status

Tidlig skjelett. Dette fungerer:

- legge til, endre og fjerne klienter, med tilkoblingstest
- samlet torrentliste på tvers av klienter, med søk, sortering og filter på klient og status
- justerbare kolonner: dra i kanten av en overskrift for å endre bredden, dobbeltklikk på kanten av Navn for
  å få plass til det lengste navnet, og høyreklikk på overskriftene (eller gå til Innstillinger → Visning) for
  å velge kolonner. Er listen for smal, viker de minst viktige kolonnene først. Valgene huskes i nettleseren.
- trackerfilter: huk av hvilke trackere som skal vises (valget huskes i nettleseren)
- trackerfeil og avregistrerte torrenter: egne filtre, markering i listen og trackerens egen melding
- søk på alle trackerne dine gjennom Prowlarr, og last ned rett til valgfri klient, med merking av det du
  allerede har og forslag om å seede samme utgivelse fra filene du har
- egen innstillingsside (tannhjulet ved navnet) for klienter, servere og visning, så forsiden bare har listen
- ledig plass per klient under Innstillinger, og i sidemenyen når det er under 50 GiB igjen
- filer uten torrent: finn og slett rester i nedlastingsmappene på en server (over SSH)
- detaljpanel med oversikt, filer, trackere og peers (klikk på navnet)
- kryss-seeds samlet: samme utgivelse på flere trackere vises som én rad med trackerne, summert opplastet og
  samlet ratio, og kan foldes ut (slås av under Innstillinger)
- hvor mye som er lastet opp: for utvalget i sidemenyen, og per tracker og klient under «Se statistikk»
- pause og gjenoppta, også på tvers av klienter i samme operasjon
- slette torrenter, med eller uten filene, med varsel når andre torrenter bruker de samme filene
- varsel om dobbeltseeding: samme torrent i flere klienter, med filter og hjelp til å fjerne kopiene
- flytte torrenter mellom klienter på samme server, med valgfri flytting av filene til en ny mappe
- flytte torrenter mellom servere: Stim kopierer filene over SSH, og kan slette dem på den gamle serveren
- laste opp det du seeder til NBy (NordicBytes) og TorrentLeech slik `devine upload` gjør, til én av dem eller
  begge i én omgang: Stim leser NFO-en, lager MediaInfo, laster opp og seeder sidens torrent fra de samme filene

Dette mangler foreløpig: legge til egne .torrent-filer og magnetlenker (utenom søket), endre
etikett/kategori, og **innlogging**.

> **Ingen innlogging ennå.** Alle som når porten kan pause og gjenoppta torrenter og
> endre klientoppsettet. Hold Stim på lokalnettet eller bak en revers proxy med
> autentisering (f.eks. Authelia). Passordene til klientene sendes aldri til
> nettleseren, men ligger i klartekst i `config/instances.json` (filrettighet 0600).

## Kjøre med Docker

```sh
git clone https://github.com/ungerdas/stim.git
cd stim
mkdir -p config          # må eies av brukeren containeren kjører som (UID 1000)
docker compose up -d --build
```

Åpne `http://<server>:7846` og velg **Legg til klient**. Senere legger du til og endrer klienter under
**Innstillinger** (tannhjulet ved navnet øverst i sidemenyen, eller `/#innstillinger`).

For å oppdatere: `git pull && docker compose up -d --build`. Vent til ingen flytting eller opplasting
kjører: de lever i Stim og blir borte når Stim starter på nytt (det som var gjort, står seg). En side som
var åpen fra før, sier fra om at Stim er oppdatert, og ber deg laste den på nytt.

- **qBittorrent:** adressen til WebUI-et, f.eks. `http://192.168.1.10:8080`, pluss brukernavn og passord.
- **Deluge:** adressen til webgrensesnittet, f.eks. `http://192.168.1.10:8112`, pluss passordet til
  webgrensesnittet. Stim kobler webgrensesnittet til første daemon i Connection Manager hvis det
  ikke allerede er tilkoblet.
- **Transmission:** adressen til serveren, f.eks. `http://192.168.1.10:9091`, pluss brukernavn og passord
  fra `rpc-username`/`rpc-password` hvis innlogging er slått på. Adressen til webgrensesnittet
  (`…/transmission/web/`) eller RPC-adressen virker også.
- **rTorrent:** adressen til ruTorrent (f.eks. `https://server/brukernavn/rutorrent`), og Stim bruker
  ruTorrents httprpc-plugin. Eller en XML-RPC-adresse rett mot rTorrent (`…/RPC2`). Brukernavn og passord er
  innloggingen i nettleseren foran ruTorrent, hvis det er en.
- **Seedboks bak HTTP-innlogging** (nettleseren spør om brukernavn/passord før du ser klienten):
  for qBittorrent og Deluge fyller du det ut under «Bak revers proxy eller med selvsignert sertifikat». For
  Transmission og rTorrent er det selve brukernavnet og passordet.

## Flytte torrenter mellom klienter

Velg torrenter, trykk **Flytt til …** og velg målklient. Stim flytter én torrent av gangen:

1. henter `.torrent`-filen fra kildeklienten og sjekker at den hører til riktig torrent
2. legger den til **stoppet** i målklienten, pekt på filene der de ligger
3. lar målklienten sjekke filene, og krever at den finner 100 %
4. fjerner torrenten fra kildeklienten, **alltid uten å slette data** (kan slås av, så begge seeder).
   Svarer ikke kildeklienten (travel med disken), ser Stim etter om torrenten likevel ble fjernet, og
   spør på nytt et par ganger før den gir opp
5. starter den i målklienten, og flytter eventuelt filene til en ny mappe. Ingen klient forteller hvor
   langt den har kommet med en flytting, så har målklienten SSH, måler Stim hvor mye som har kommet til
   den nye mappen og viser prosent, fart og tid igjen

Har den nye mappen allerede filene (for eksempel fordi samme utgivelse fra en annen tracker ble flyttet dit
først), beholder Deluge dem og lar de gamle ligge. Har målklienten SSH, fjerner Stim da de gamle filene når
de er like store som de nye, ikke er de samme filene på disken, ingen torrent i noen klient på serveren er
lagret der, og ingen symlink peker inn i dem. Ellers sier fremdriftslisten hvor de ligger og hvorfor de ble
liggende, og «Finn filer uten torrent» (se under) kan ta dem senere.

Finner ikke målklienten alle filene, eller du avbryter før steg 4, fjernes kopien fra målklienten igjen og
kilden er urørt.

Har målklienten torrenten fra før, flyttes den ikke, med ett unntak: en **stoppet kopi på de samme filene**,
på samme server. Det er det en flytting som ble avbrutt underveis etterlater seg, for eksempel hvis Stim ble
startet på nytt mens målklienten sjekket filene. Da hopper Stim over steg 2, lar målklienten sjekke kopien
og fortsetter derfra. Feiler sjekken, står kopien stoppet som før: Stim fjerner aldri noe den ikke selv har
lagt til. Dialogen sier fra om begge deler, og hopper over torrenter målklienten har på annen måte.

### Samme utgivelse på flere trackere

Bruker andre torrenter nøyaktig de samme filene, for eksempel samme utgivelse på flere trackere, tilbyr
dialogen å **ta dem med** (på som standard). Da flyttes de sammen, og filene flyttes eller kopieres bare én
gang: den siste av dem flytter filene, og de andre pekes dit og sjekkes på nytt før de starter igjen. Ved
flytting mellom servere slettes de gamle filene først når den siste har flyttet.

Torrenter i **målklienten** som bruker de samme filene, for eksempel en utgave fra en annen tracker som ble
flyttet dit tidligere, følger med når filene flyttes til en ny mappe: Stim stopper dem mens filene flyttes,
peker dem til den nye mappen, lar klienten sjekke dem, og starter dem igjen hvis de var i gang. De må være
ferdig nedlastet og ikke opptatt med noe annet.

Tar du dem ikke med, flytter Stim bare torrenten du valgte, og de andre seeder videre som før. Filene blir
da liggende der de er, også med «Flytt filene til en annen mappe» eller «Slett filene på den gamle
serveren», så de andre ikke mister dem. Det samme gjelder hvis en av dem ikke lar seg flytte, eller hvis
filene bare delvis overlapper (en episode seedet fra inni en sesongpakke). Fremdriftslisten sier fra. Kategori/etikett og tagger følger med der målklienten støtter det. Ufullstendige torrenter
hoppes over.

Under **Filene** velger du om klientene deler disk:

- **Samme server:** begge klientene må se filene på **samme sti**. Det gjelder for klienter som kjører som
  samme bruker på samme server, slik som på en seedboks. Kjører en av dem i Docker med andre mount-punkter,
  vil sjekken i steg 3 feile, og ingenting blir endret. Vil du ha filene på en annen disk på samme server,
  velg dette og «Flytt filene til en annen mappe»: da flytter målklienten filene selv, rett fra disk til
  disk.
- **En annen server:** Stim kopierer filene dit først (se under). Stim foreslår dette selv når kilden og
  målet ligger på ulike servere, ut fra SSH-verten, eller verten i adressen når SSH ikke er satt opp.
  Velger du det for to klienter på samme server, advarer dialogen, for da går alle filene via Stim og
  tilbake, og tilbyr å flytte på serveren i stedet.

### Mellom servere

Med «En annen server» kopierer Stim filene til mappen du velger på målserveren før steg 2, og
målklienten peker på kopien. Mappen er forhåndsutfylt med målklientens standardmappe for nedlastinger.

- **Begge** klientene trenger SSH-tilgang (se under). Målserverens SSH-nøkkel må være lagret, altså at du
  har trykket «Test tilkobling» og lagret klienten, fordi Stim skal skrive dit.
- Filene går **gjennom Stim**: lastes ned fra den gamle serveren og opp til den nye. Kjører Stim hjemme,
  er det altså hjemmelinjens opplastingshastighet som setter farten. Dataene går ikke over BitTorrent, så
  ingenting telles som nedlasting eller opplasting på trackeren.
- Stim sjekker at hver fil finnes med riktig størrelse, og at det er plass på målserveren (med 256 MiB
  til overs), før kopieringen starter. Filer skrives som `navn.stimpart` og får riktig navn når de er
  ferdige. Filer som allerede ligger der med riktig størrelse, kopieres ikke på nytt; målklientens sjekk i
  steg 3 avgjør om de er like. Flytter du flere utgaver av samme utgivelse til samme mappe, kopieres filene
  altså bare én gang. Ligger det en annen fil med samme navn og annen størrelse der, stopper Stim i stedet
  for å skrive over den.
- Feiler sjekken, eller du avbryter, slettes det Stim kopierte (og mappene Stim laget) igjen, og kilden er
  urørt. Ryker forbindelsen midt i en torrent med flere filer, beholdes de ferdige filene, så neste forsøk
  fortsetter der.
- **Slett filene på den gamle serveren etterpå** gjøres bare når målklienten har sjekket kopien og tatt
  over, og gjennom kildeklienten selv. Stim sletter ikke filer som andre torrenter på den gamle serveren
  bruker, i **alle** klientene du har lagt inn der (kryss-seeding, eller en episode seedet fra inni en
  sesongpakke). Klarer ikke Stim å sjekke det, for eksempel fordi en av klientene er utilgjengelig,
  beholdes filene. Fremdriftslisten sier fra når filene ble beholdt, og hvorfor.

### SSH-tilgang

Alle klienttyper bruker SSH for å flytte mellom servere. Noen trenger det også ellers:

| Klient | Trenger ellers SSH for | Hvor Stim leser torrentfilen |
| --- | --- | --- |
| qBittorrent | ingenting | gjennom API-et |
| Deluge | å flytte torrenter herfra | mappen du oppgir, vanligvis `.config/deluge/state` |
| Transmission | å flytte torrenter herfra | stien Transmission selv oppgir |
| rTorrent | bak ruTorrent: å flytte herfra og å slette filer | rTorrents session-mappe |

Over en ren `/RPC2`-adresse henter Stim torrentfilen og sletter filer gjennom rTorrent selv. Nyere ruTorrent
stopper kommandoene som trengs for det, og da bruker Stim SSH. Uten SSH nekter Stim å slette filene og lar
torrenten ligge (stoppet), i stedet for å fjerne den og etterlate filene. Sletting over SSH krever at
serverens nøkkel er lagret, altså at du har trykket «Test tilkobling» og lagret klienten.

rTorrent kan ikke flytte filer selv, så «Flytt filene til en annen mappe» er ikke tilgjengelig med rTorrent
som mål. Flytting til rTorrent bak ruTorrent krever at mappen ligger innenfor ruTorrents `$topDirectory`;
ellers dropper ruTorrent mappen, rTorrent finner ikke filene, og Stim ruller flyttingen tilbake.

Kjører klienten i Docker, oppgir Transmission og rTorrent stier slik containeren ser dem. Da må SSH-brukeren se
de samme stiene, ellers finner ikke Stim torrentfilen.

### Fra Deluge: SSH-tilgang

qBittorrent gir fra seg `.torrent`-filen over API-et (4.5 og nyere). Deluge gjør ikke det, så for å flytte
**fra** Deluge henter Stim filen fra Deluges `state`-mappe på serveren over SFTP. Fyll inn under
**Innstillinger → Endre → SSH-tilgang** på Deluge-klienten:

- **SSH-vert, port, brukernavn** og enten **passord** eller **privat nøkkel** (uten passordfrase)
- **Mappen med torrentfilene**, vanligvis `.config/deluge/state` relativt til hjemmemappen. Har du flere
  Deluge-instanser på samme server, har hver sin mappe (for eksempel `.config/deluge2/state`).

«Test tilkobling» viser hvor mange torrentfiler Stim fant, hvor mange av klientens torrenter som har filen
sin i mappen, og serverens SSH-nøkkel. Står mappen tom, finnes ikke eller tilhører en annen Deluge, leter
Stim i `.config/deluge*/state` og foreslår mappen der klientens torrenter ligger. Nøkkelen lagres, og
endres den senere, nekter Stim å koble til til du har godtatt den nye under Endre.

Over SFTP leser Stim `.torrent`-filer, og ved flytting mellom servere filene til torrentene som flyttes.
Stim skriver bare til mappen du velger når du flytter, og sletter bare det Stim selv kopierte. Men
SSH-innloggingen gir full tilgang til kontoen på serveren, og den lagres i klartekst i
`config/instances.json`. Bruk gjerne en egen nøkkel kun for Stim.

## Søk på trackerne

**Søk på trackerne** øverst i sidemenyen (eller `/#sok`) søker i alle trackerne du har satt opp i
[Prowlarr](https://prowlarr.com) samtidig. Prowlarr har innloggingene og vet hvordan hver tracker skal spørres;
Stim logger ikke inn på trackerne selv.

1. Under **Innstillinger → Søk på trackerne**: adressen til Prowlarr (for eksempel
   `http://192.168.50.5:9696`) og API-nøkkelen fra Prowlarrs *Settings → General*. «Test tilkobling» viser
   hvilke trackere Prowlarr har.
2. Søk, velg trackere og eventuelt TV eller film. Treffene vises med de nyeste først. Trykk på et
   kolonnenavn for å sortere på seedere, størrelse, alder osv.; Stim husker sorteringen du valgte sist.
3. **Last ned** henter `.torrent`-filen gjennom Prowlarr og legger den i klienten du velger, i mappen og
   kategorien/etiketten du oppgir (tomt: klienten bestemmer selv).

Treffene merkes:

- **Har den:** akkurat denne torrenten ligger allerede i en klient (samme info-hash). Den klienten kan ikke
  velges.
- **Har utgivelsen:** samme utgivelse fra en annen tracker ligger i en klient (samme navn og omtrent samme
  størrelse, som for kryss-seeds). Last ned-vinduet foreslår da den klienten og mappen der filene ligger, så
  klienten sjekker dem og seeder uten å laste ned på nytt.
- **Freeleech** når trackeren sier det.

Prowlarrs nedlastingslenker inneholder API-nøkkelen, så de blir på Stim-serveren; nettleseren får bare en
ID per treff, som gjelder i to timer. API-nøkkelen lagres i `config/instances.json` og sendes aldri til
nettleseren.

For rTorrent lager Stim mappen du velger først (gjennom rTorrent, eller over SSH bak ruTorrent), siden
rTorrent ellers bare lager torrentens egen mappe og står stille hvis mappen over mangler.

## Laste opp til NBy og TorrentLeech

Utgivelser du allerede seeder kan lastes opp til [NordicBytes](https://nordicbytes.org) og
[TorrentLeech](https://www.torrentleech.org) rett fra listen, med det samme `devine upload` sender. Begge
sidene kan tas i én omgang: Stim leser utgivelsen og lager MediaInfo én gang.

1. Sett opp sidene under **Innstillinger**:
   - **NBy:** lag en API-nøkkel under *API-nøkler* på kontoen din (`/account/apikey`) med tilgangene
     `torrents:read` og `torrents:upload`, og lim den inn under **Opplasting til NBy**. «Test nøkkelen»
     sjekker den.
   - **TorrentLeech:** lim inn «Torrent Passkey» fra profilen din under **Opplasting til TorrentLeech**.
     Opplastings-API-et er bare for fullverdige uploadere; en Trial Uploader får «Invalid announce key».
2. Merk torrentene i listen og trykk **Last opp …**. Øverst krysser du av for sidene. For hver torrent viser
   vinduet hva den blir på hver side, og du kan krysse av eller fra per side: navnet på NBy (det kan du
   endre) og om NBy allerede har en torrent med samme navn eller andre utgivelser av samme episode, sesong
   eller film, og kategorien på TorrentLeech (den kan du bytte). Det som ikke kan lastes opp, står med grunnen.
   En utgivelse du seeder som flere torrenter (cross-seed på flere trackere, eller i flere klienter), er én
   linje og lastes opp én gang. Seeder du den fra NBy eller TorrentLeech allerede, står det at den ligger der.
3. **Last opp** tar én torrent om gangen:
   - leser NFO-en og lager MediaInfo av videofilen over SSH (første episode i en sesongpakke). `mediainfo`
     leser bare de delene av filen den trenger.
   - lager en ny `.torrent` per side av den du har, uten å hashe filene på nytt: samme filer og biter,
     merket med sidens `source` (`NBy`, `TorrentLeech.org`) og privat, uten den gamle trackeren og
     kommentaren. TorrentLeech-torrenten får TorrentLeech-trackerne med passkeyen din.
   - **NBy** får NFO-en (når det finnes en), MediaInfo, kategori, type, oppløsning, TMDB- og IMDb-ID, sesong
     og episode, anonymt hvis det er valgt. Stim henter så NBy-torrenten med passkeyen din.
   - **TorrentLeech** får torrenten, NFO-en (eller MediaInfo når utgivelsen ikke har noen), kategorien,
     «nonscene» og IMDb-ID for film. TorrentLeech endrer ikke torrenten, så Stim seeder den den sendte.
   - legger sidens torrent til i samme klient, på de samme filene og med samme kategori eller etikett, og
     den seeder med en gang uten at klienten sjekker filene på nytt (qBittorrents «skip hash check», Deluges
     seed mode); torrenten du har, har jo sjekket dem. Stim ber qBittorrent om ikke å stoppe den, uansett hva
     «Stoppbetingelse for torrent» står på; med «Filer sjekket» der sjekker qBittorrent ellers alle filene
     likevel. Transmission og rTorrent sjekker filene først og seeder når de er hele.
   - TorrentLeech kjenner ikke en ny torrent de første minuttene, og en klient som hører det, venter en halv
     time før den spør igjen. Stim ber derfor qBittorrent eller Deluge spørre trackeren på nytt hvert minutt i
     opptil 20 minutter, til TorrentLeech har registrert den, slik devine gjør. Panelet viser hvordan det går.

Som devine regner Stim ut, for NBy:

- **Navn:** torrentens navn. I norske og danske utgivelser skrives Aa, Ae og Oe som Å, Æ og Ø i tittelen
  (`Paa.Tynn.Is.2024…` blir `På.Tynn.Is.2024…`); det kan slås av i innstillingene.
- **Type:** WEB og WEB-DL blir WEB-DL; Remux, Full Disc og Encode ut fra navnet.
- **Oppløsning:** fra bredden i MediaInfo, som tåler beskjæring (1920 piksler blir 1080p), ellers høyden.
- **TMDB og IMDb:** fra lenkene i NFO-en. NBy krever TMDB-ID; mangler lenken eller hele NFO-en, skriver du
  ID-en (eller lenken) i vinduet.
- **Sesong og episode:** en sesongpakke får episode 0, COMPLETE og pakker med flere sesonger sesong 0.

Og for TorrentLeech:

- **Kategori:** ut fra språket i første lydspor i MediaInfo. Alt som ikke er på engelsk, går til
  *Movies: Foreign* eller *TV: Foreign*. Engelske serier blir *TV: Episodes HD* (fra 720p), *TV: Episodes*
  eller *TV: Boxsets* for sesongpakker; engelske filmer *Movies: 4K*, *WEBRip*, *Bluray* osv. ut fra navnet.
- **IMDb:** fra lenken i NFO-en, bare for film.

Klienten må ha SSH satt opp (som for flytting mellom servere). Stim ser etter at hver fil i torrenten ligger
der over SSH med full størrelse før noe lastes opp: mangler en fil (valgt bort i klienten, for eksempel), står
det i vinduet, og utgivelsen lastes ikke opp. En utgivelse uten NFO lastes opp til NBy uten.
Stim sender ingen beskrivelse, skjermbilder eller tagger, slik devine heller ikke gjør.

Ser klienten filene under en annen sti enn SSH-brukeren gjør (en klient i Docker som har nedlastingene i
`/data`, mens de over SSH ligger i `/home/bruker/data`, eller en SFTP-innlogging som er låst til
hjemmemappen), leter Stim dem opp i hjemmemappen og husker hvordan stiene henger sammen. Finner den dem ikke,
står stien klienten oppgir i vinduet. Avbryter du, blir det som allerede er lastet opp, seedet likevel.

API-nøkkelen og passkeyen blir på Stim-serveren og sendes aldri til nettleseren. Det gjør heller ikke
nedlastingslenken fra NBy, som inneholder RSS-nøkkelen din. Panelet lenker til torrentens side på NBy og
TorrentLeech, som ikke inneholder noen nøkler.

## Trackerfeil og avregistrerte torrenter

Stim leser trackerstatus fra hver klient og deler problemene i to filtre i sidemenyen:

- **Avregistrert:** trackeren kjenner ikke torrenten lenger (slettet, «trumped», erstattet). Det går ikke over
  av seg selv. Stim kjenner igjen de vanlige meldingene, for eksempel «Unregistered torrent», «torrent not
  found» og «not registered», også norske varianter. «Host not found» og andre nettverksfeil regnes ikke med.
- **Trackerfeil:** alt annet som feiler, for eksempel at trackeren er nede eller ikke svarer. Det går ofte over.

En torrent regnes bare som et problem når ingen av trackerne dens virker. Trackerkolonnen markerer den, og
meldingen vises når du holder musen over eller åpner detaljene.

| Klient | Hvor statusen kommer fra |
| --- | --- |
| qBittorrent 5.1+ | feilflagg i listen; meldingene hentes samlet for de som har feil, og gjenbrukes i 2 minutter |
| qBittorrent eldre | torrenter uten fungerende tracker slås opp hver for seg, 25 om gangen |
| Deluge | trackerstatusen; en feil huskes i 30 minutter mens Deluge prøver igjen («Announce Sent») |
| Transmission | feilfeltet (trackerfeil og -advarsler) |
| rTorrent | meldingen rTorrent selv viser («Tracker: [...]») |

## Ledig plass

Under **Innstillinger** står plassen som er igjen der hver klient lagrer nye torrenter, og i sidemenyen
vises den under klienten når det er under 50 GiB igjen. Tallet kommer fra qBittorrent og Deluge direkte,
fra Transmission hvert 30. sekund, og fra rTorrent via en torrent som kjører i standardmappen.

## Filer uten torrent

Under **Innstillinger → Servere** har hver server **Finn filer uten torrent**. Stim logger inn over SSH,
lister mappene som torrentene på serveren lagres i, og sammenligner med torrentene i *alle* klientene i
Stim:

- Bare det som ligger rett i disse mappene sammenlignes. En mappe som hører til en torrent, får være i fred i
  sin helhet, også om den har ekstra filer. Mapper inne i en torrents egen mappe ses ikke gjennom.
- Skjulte filer og ting endret den siste timen vises aldri.
- Ting med samme navn som en torrent (uten hensyn til punktum, mellomrom og `.mkv`) vises bare som en
  **gammel kopi**: når alle torrentene med det navnet ligger i klienter på denne serveren, og finnes et
  annet sted der. Det er det en flytting til en ny mappe kan etterlate seg. Stim sammenligner enhet og
  inode, ikke bare stien, så den samme mappen sett gjennom en symlink eller en bind-montering aldri regnes
  som en kopi. Hver kopi viser hvilken klient som seeder fra hvor.
- Ingenting som en symlink på serveren peker inn i, vises. Stim finner symlinkene med `find` over SSH, i
  hjemmemappen og mappene torrentene lagres i. Tillater ikke serveren kommandoer over SSH (bare SFTP), vises
  ikke gamle kopier.
- Hjemmemappen og mapper rett under roten ses ikke gjennom.
- Svarer ikke alle klientene på serveren, stopper skanningen. Svarer ikke en klient på en annen server, sier
  Stim fra, siden det kan være samme maskin lagt inn under et annet navn.

Du velger selv hva som skal slettes. Rett før sletting skanner Stim på nytt, og sletter bare det som fortsatt
ikke brukes. En klient som ikke er lagt inn i Stim kan bruke de samme mappene; filene dens vil da stå i
listen. Se over før du sletter.

## Detaljer

Klikk på navnet til en torrent for å åpne detaljpanelet: oversikt (sti, datoer, info-hash, biter, kommentar),
filer med fremdrift, trackere med status, melding og antall seedere og leechere, og tilkoblede peers.
Passkeys i trackeradressene maskeres i Stim før de sendes til nettleseren. Panelet oppdateres hvert 3.
sekund. Klikk på navnet til en samlet kryss-seed-rad for å folde den ut.

## Kryss-seeds i listen

Torrenter med samme navn og omtrent samme størrelse regnes som samme utgivelse, for eksempel seedet på flere
trackere. Navn sammenlignes uten forskjell på store og små bokstaver, punktum, mellomrom og understrek, og
uten filendelse (`.mkv`). Størrelsene kan skille med opptil 2 %, som i cross-seed, fordi én tracker kan ha
en `.nfo` eller sample som en annen mangler.
Med **Samle kryss-seeds** på (standard; slås av under Innstillinger, og valget huskes i nettleseren) vises
de som én rad:

- **Tracker** viser alle trackerne, og merket ved navnet sier hvor mange
- **Lastet opp** er summen, og **Ratio** er summen delt på størrelsen, altså hvor mange ganger filene er
  lastet opp til sammen
- **Status** viser det som trenger oppmerksomhet først (feil, nedlasting, pause), ellers «Seeder»
- pilen foran navnet folder ut én rad per torrent

Å velge raden velger alle torrentene i den, så Pause, Flytt og Slett gjelder alle. Fold ut for å velge
enkelttorrenter. Filtre og søk gjelder hver torrent for seg: skjuler du en tracker, forsvinner bare den fra
raden.

## Dobbeltseeding

Ligger samme torrent i mer enn én klient, viser Stim et varsel, og torrentene får et «2×»-merke. Samme
torrent i to klienter melder seg på trackeren to ganger. Cross-seeds (samme filer, men en annen torrent fra
en annen tracker) telles ikke.

**Vis dem** filtrerer listen til kopiene, sortert så de havner ved siden av hverandre. **Behold kopien i …**
velger kopiene i de andre klientene, som du så fjerner med **Slett …**. Ligger kopiene i samme mappe, deler de
filer: velg da «Fjern bare torrentene». **Skjul** fjerner varselet til det dukker opp nye.

Hybride torrenter (v1+v2) kan ha ulik ID i ulike klienter (v1-hash i klienter på libtorrent 1.2, avkortet
v2-hash på libtorrent 2). qBittorrent oppgir begge, og Stim bruker det til å kjenne dem igjen.

## Opplastet mengde

Sidemenyen viser hvor mye torrentene i listen har lastet opp, med ratio, og følger filtrene du har valgt.
**Se statistikk** viser det samme per tracker og per klient.

- **Lastet opp** er summen av det hver torrent har lastet opp, slik klienten oppgir det. Bare torrenter
  som ligger i klientene nå er med, og en torrent som flyttes til en annen klient begynner på 0 der.
- **Totalt i klienten** er klientens egen sum over alle tider, også for fjernede torrenter, inkludert
  protokolltrafikk. qBittorrent fører den alltid. Deluge fører den bare med Stats-pluginen slått på, og
  teller da fra den ble slått på.

## Kjøre uten Docker

Stim er én binærfil med webgrensesnittet innebygd. Krever Go 1.26+ og Node 22+ for å bygge.

```sh
make build
STIM_HOST=0.0.0.0 ./bin/stim
```

| Miljøvariabel | Standard | Betydning |
| --- | --- | --- |
| `STIM_HOST` | `127.0.0.1` | Adressen Stim lytter på. Docker-imaget setter `0.0.0.0`. |
| `STIM_PORT` | `7846` | Port. |
| `STIM_CONFIG_DIR` | `config` | Mappen der `instances.json` lagres. |
| `STIM_NBY_URL` | `https://nordicbytes.org` | Hvor opplastinger til NBy går. Bare for testing mot en etterligning. |
| `STIM_TL_URL` | `https://www.torrentleech.org` | Hvor opplastinger til TorrentLeech går. Bare for testing. |

Opplasting trenger `mediainfo` (kommandolinjeversjonen) i `PATH`. Docker-imaget har den.

## Utvikling

To terminaler:

```sh
make dev-api   # Go-backend på http://127.0.0.1:7846
make dev-web   # Vite på http://localhost:5173, proxyer /api til backend
```

`make test` kjører `go vet` og enhetstestene.

### Oppbygging

```
cmd/stim/                 oppstart
internal/client/          felles modell + Client-grensesnittet alle adaptere implementerer
internal/client/qbittorrent/
internal/client/deluge/
internal/store/           klientoppsettet (instances.json)
internal/transfer/        flytting mellom klienter (jobber, tilbakerulling)
internal/torrentfile/     leser .torrent-filer (info-hash, filliste), og lager kopien som lastes opp
internal/remotefiles/     filer over SFTP: lese, kopiere, liste, slette
internal/orphans/         finner filer uten torrent
internal/prowlarr/        søker og henter torrentfiler gjennom Prowlarr
internal/search/          søk fra grensesnittet og nedlasting til en klient
internal/mediainfo/       MediaInfo av en fil over SFTP, uten å hente hele filen
internal/nby/             NBy-API-et, og navn, type og oppløsning slik devine regner dem ut
internal/tl/              TorrentLeechs opplastings-API, og kategorien slik devine regner den ut
internal/upload/          opplasting til sidene (jobber), seeding av sidens torrent etterpå, og
                          oppfølging til TorrentLeech har registrert den
internal/manager/         én levende klient per instans, samlet og kort mellomlagret visning
internal/api/             HTTP-API + servering av webgrensesnittet
internal/webui/           innebygd frontend-build
web/                      React + Vite + TypeScript
```

### Legge til en ny klienttype

1. Lag en pakke under `internal/client/<navn>/` som implementerer `client.Client`
   (`Version`, `Torrents`, `Pause`, `Resume`, `Remove`) og oversetter klientens tilstander til
   `client.State`. For flytting implementerer den også `client.Transferer`, `client.Mover` hvis klienten kan
   flytte filer, og `client.Exporter` og/eller `client.TorrentFilePather` for å få tak i `.torrent`-filen.
2. Registrer den i pakkens `init()` med `client.Register(...)`. `client.Info` forteller
   webgrensesnittet hva skjemaet skal vise (trengs brukernavn, eksempel-URL, støtte for etiketter/tagger).
3. Importer pakken i `cmd/stim/main.go`.

Webgrensesnittet henter klienttypene fra `/api/kinds` og trenger ingen endringer.

### API

| Metode | Sti | |
| --- | --- | --- |
| `GET` | `/api/kinds` | klienttyper som støttes |
| `GET` | `/api/instances` | klientoppsett (uten passord) |
| `POST` | `/api/instances` | legg til klient |
| `PUT` | `/api/instances/{id}` | endre klient (utelatt passord = behold) |
| `DELETE` | `/api/instances/{id}` | fjern klient |
| `POST` | `/api/instances/test` | test tilkobling uten å lagre |
| `POST` | `/api/instances/{id}/retry` | prøv igjen etter avvist innlogging |
| `GET` | `/api/instances/{id}/savepath` | klientens standardmappe for nedlastinger |
| `GET` | `/api/torrents` | status per klient + alle torrenter |
| `POST` | `/api/torrents/action` | `{"action": "pause" \| "resume", "items": [{"instanceId", "hash"}]}` |
| `POST` | `/api/torrents/remove` | `{"items": [{"instanceId", "hash"}], "deleteData": false}`; filene slettes bare med `"deleteData": true` |
| `GET` | `/api/details?instance=…&hash=…` | filer, trackere (passkeys maskert), peers og egenskaper for én torrent |
| `POST` | `/api/orphans/scan` | `{"server"}`: filer uten torrent i serverens nedlastingsmapper |
| `POST` | `/api/orphans/delete` | `{"server", "paths": []}`: sjekker på nytt og sletter det som fortsatt er rester |
| `GET`/`PUT` | `/api/search/settings` | Prowlarr-adressen (nøkkelen vises aldri; utelatt nøkkel = behold) |
| `POST` | `/api/search/test` | `{"prowlarrUrl", "apiKey"}`: test uten å lagre |
| `GET` | `/api/search/indexers` | trackerne i Prowlarr |
| `POST` | `/api/search` | `{"query", "indexerIds": [], "categories": []}` |
| `POST` | `/api/search/grab` | `{"id", "instanceId", "savePath", "label", "paused"}`: last ned et treff til en klient |
| `GET` | `/api/transfers` | flyttejobber, nyeste først |
| `POST` | `/api/transfers` | `{"targetId", "removeFromSource", "newPath", "items": [{"instanceId", "hash"}]}`; mellom servere også `"copyFiles": true, "targetPath", "deleteSourceFiles"` |
| `POST` | `/api/transfers/{id}/cancel` | avbryt en flyttejobb |
| `GET`/`PUT` | `/api/nby/settings` | NBy-innstillingene (nøkkelen vises aldri; utelatt nøkkel = behold, `"clearKey": true` fjerner den) |
| `POST` | `/api/nby/test` | `{"apiKey"}`: test en nøkkel uten å lagre (tom: den lagrede) |
| `GET`/`PUT` | `/api/tl/settings` | TorrentLeech-innstillingene (passkeyen vises aldri; `"clearKey": true` fjerner den) |
| `POST` | `/api/uploads/preview` | `{"items": [{"instanceId", "hash"}]}`: hva som vil bli lastet opp til hver side som er satt opp, og hva NBy har fra før |
| `GET` | `/api/uploads` | opplastingsjobber, nyeste først |
| `POST` | `/api/uploads` | `{"items": [{"instanceId", "hash", "sites": ["nby", "tl"], "changes": {"name", "tmdb", …}, "tlCategory"}]}` |
| `POST` | `/api/uploads/{id}/cancel` | avbryt en opplastingsjobb |
| `DELETE` | `/api/uploads/{id}` | fjern en ferdig jobb fra listen |

## Kjente begrensninger

- qBittorrent synkroniseres inkrementelt (`sync/maindata`), så bare endringer hentes. Fra Deluge
  hentes hele listen ved hver oppdatering (mellomlagret i 2 sekunder), noe som holder for noen
  tusen torrenter.
- Etter et avvist passord slutter Stim å prøve på egen hånd, fordi qBittorrent sperrer
  adresser etter noen få mislykkede innlogginger. Lagre klienten på nytt eller velg «prøv igjen».
- Trackere vises som nettstedets domene (`tracker.example.org` blir `example.org`), slik at samme
  tracker grupperes likt fra qBittorrent og Deluge. Har en torrent flere trackere, vises én av dem.
- Deluge 1.x er forsøkt støttet (egne metodenavn for pause/gjenoppta), men ikke testet.
- rTorrent fører ingen totalsum over tid, bare siden omstart. «Lagt til» er tidspunktet ruTorrent registrerte,
  eller når rTorrent lastet torrenten.
- Transmission-etiketter vises som tagger, siden en torrent kan ha flere.
- Flytting mellom servere sender dataene via Stim, ikke direkte fra server til server.
