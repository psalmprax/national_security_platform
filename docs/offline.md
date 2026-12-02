# Running without the internet

A deployment can run on a network with no route to the internet (an
air-gapped government network, or a country that will not depend on foreign
services). Everything the platform needs then lives on that network.

| Piece | Online default | Offline |
|---|---|---|
| Street map in the dashboard | Mapbox (needs a token) | The country's own tiles, served by the gateway at `/tiles/`, drawn with MapLibre |
| National map (outline, areas, neighbours) | Built in | Built in (nothing to do) |
| Phone notifications while the app is closed | Firebase | UnifiedPush through the deployment's own push server (ntfy) |
| Phone notifications while the app is open | MQTT live link | MQTT live link (nothing to do) |
| Reports by SMS and USSD | Africa's Talking, Twilio | A local SMS gateway posting to `/api/v1/inbound/sms/generic/{token}` |
| National ID checks | The register's or a partner's service | A service on the network (`NSP_ID_VERIFY_URL`), or none |
| CAP warnings from other agencies | Their feeds (`NSP_CAP_FEEDS`) | Feeds reachable on the network, or none |
| Ads in the public app | Off unless built with `ENABLE_ADS=true` | Off (never build with ads) |

## 1. Street map from the deployment's own tiles

On a machine with internet access, once:

```sh
# needs go, node, curl, unzip and the pmtiles command
# (https://github.com/protomaps/go-pmtiles/releases)
tools/tiles/make-tiles.sh GH tiles-gh        # the country plus 0.5° around it
FLAVOR=light LANG_CODE=fr tools/tiles/make-tiles.sh SN tiles-sn 15
```

This cuts the country out of the Protomaps planet build (OpenStreetMap data,
ODbL: keep the attribution the style carries) into one `country.pmtiles` file
and writes the fonts, icons and a MapLibre `style.json` that reads everything
from `/tiles`. A country is typically a few hundred MB at zoom 14.

Copy the folder to the deployment and point core-api at it:

- **docker-compose:** copy into `./data/tiles/`, set
  `NSP_MAP_STYLE_URL=/tiles/style.json`, restart `gateway` and `core-api`.
- **Kubernetes:** add the offline component to the overlay
  (`components: [../../k8s/components/offline]`), copy the folder into the
  `map-tiles` volume, and the component sets `NSP_MAP_STYLE_URL` for you.

The dashboard draws the street map with MapLibre whenever the deployment's
style is not a `mapbox://` one: no token, no request leaves the network. If
the dashboard and the tiles are on different origins, build the dashboard
with `NEXT_PUBLIC_TILES_ORIGIN=https://tiles.example.gov` so its content
security policy allows them. Without tiles or a Mapbox token the built-in
national map is shown, as before.

## 2. Phone notifications without Firebase

Phones learn about messages and warnings while the app is closed through
[UnifiedPush](https://unifiedpush.org): a distributor app on the phone keeps
one connection to a push server, and the Community Alert app registers
through it. The push server is the deployment's own:

1. Run a push server on the network. The Kubernetes offline component
   includes one (`push-server`, ntfy) behind the Ingress host
   `push.example.gov`; change the host to yours. With docker-compose, run
   `binwiederhier/ntfy serve` behind the gateway or its own TLS name.
2. Tell core-api which push servers it may send to (it will not post
   anywhere else, as endpoints come from phones):
   `NSP_UNIFIEDPUSH_HOSTS=push.example.gov` (several separated by commas;
   `*.example.gov` for names under a domain; `http://host` only for plain
   HTTP inside a closed network).
3. Optionally give core-api a VAPID key, for push servers that ask for one:
   `nsp-admin vapid-key` prints `NSP_VAPID_KEY=…`; set it with
   `NSP_VAPID_SUBJECT=mailto:ops@example.gov` (or it uses `NSP_PUBLIC_URL`).
   Apps receive the public key automatically.
4. On each Android phone, install the ntfy app (from F-Droid or your own
   app distribution), add the deployment's server in its settings as the
   default server. The Community Alert app finds it at sign-in and
   registers; nothing else to do.

Messages are encrypted for each phone (RFC 8291) before they leave core-api,
so the push server sees only that something was sent. A notification says
little ("New message", or a warning's headline and instruction); what a
message is about is fetched from the platform when the app opens.

Firebase and UnifiedPush can run side by side while phones move over: the
app uses UnifiedPush when the deployment offers it and the phone has a
distributor, and Firebase otherwise. `GET /api/v1/push/config` says which
are on. iPhones have no UnifiedPush; they receive messages while the app is
open, or through Firebase/APNs where the deployment allows it.

## 3. What to check

- `docker compose logs core-api | grep Push` shows
  `Push notifications on (UnifiedPush …)`.
- The dashboard's map shows streets with no `Offline map` badge, and the
  browser's network panel shows requests only to the deployment.
- On a phone with the app closed, a public warning for its district arrives
  as a notification.
- CI's country end-to-end test sends a warning through a local UnifiedPush
  stand-in and checks it arrives encrypted; the encryption itself is checked
  against the worked example of RFC 8291.
