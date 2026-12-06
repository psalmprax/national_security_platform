# Go-live checklist for a new deployment

What a country's deployment needs before real users sign in. Commands run
inside the core-api image (`docker exec` or `kubectl exec`), where
`geo-import` and `nsp-admin` sit next to `core-api`; they read
`DATABASE_URL`.

## 1. Country

Set in the core-api configuration (`infra/k8s/10-configmap.yaml` or the
compose file):

| Setting | Example | What it does |
| --- | --- | --- |
| `NSP_COUNTRY` | `GH` | The country served: map, outline, neighbours, area names, time zone, dialling code. |
| `NSP_TENANT` | `gh` | The deployment's name on the message broker. |
| `NSP_PRIVACY_LAW`, `NSP_PRIVACY_AUTHORITY`, `NSP_PRIVACY_CONTACT` | `Data Protection Act, 2012` | Shown on the consent screen. Built in for Nigeria only. |
| `NSP_TRADITIONAL_RULERS` | `off` | The traditional-ruler role and hierarchy. On by default in Nigeria only. |
| `NSP_ID_CHECK` | `off` | The national ID number at registration: the country's own format (13 built in) or `NSP_ID_PATTERN`, `NSP_ID_CODE`, `NSP_ID_LABEL`, `NSP_ID_AUTHORITY`, `NSP_ID_EXAMPLE` for another. |
| `NSP_ID_VERIFY_URL`, `NSP_ID_VERIFY_TOKEN` (secret) | `https://id.example.gov/v1/verify` | The register's (or a licensed partner's) service that confirms numbers. Without it, production confirms none. |
| `NSP_BORDER_VIEW` | `default` | Whose view of disputed borders the offline map follows. Defaults to the country's own where Natural Earth has one. |
| `NSP_MAP_WORLDVIEW` | `IN` | The same for the street map (Mapbox: CN, IN, JP, US). |
| `NSP_TIMEZONE`, `NSP_ADMIN1_LABEL`, `NSP_ADMIN2_LABEL` | `Africa/Accra`, `Region`, `District` | Only when the defaults are wrong. |
| `NSP_ROAD_SPEED_KMH`, `NSP_ROAD_DETOUR_FACTOR` | `40`, `1.35` | Arrival estimates for response units. |
| `SMS_PROVIDER` | `twilio` | `africastalking` (parts of Africa) or `twilio` (most countries), with its credentials. |

The analysis service needs `NSP_COUNTRY` and `NSP_CORE_API_URL` as well.

## 2. Areas

```sh
geo-import -country GH -all                 # outline, regions, districts (geoBoundaries)
geo-import -country GH -level 2 -file districts.geojson -source "Ghana Statistical Service"   # or official files
```

## 3. First administrator, and no demo accounts

Every database is seeded with Nigerian demo accounts, incidents, devices
and test agencies. The demo accounts share a public default password; they
cannot sign in outside local development, but must not stay.

```sh
NSP_ADMIN_PASSWORD='…' nsp-admin create-admin -phone +233201234567 -name "Ama Mensah"
nsp-admin remove-demo -dry-run                 # see what goes
nsp-admin remove-demo                          # outside Nigeria add: -nigerian-agencies
```

Then restart core-api so any demo session ends. Any other account still on
the default password is refused at sign-in until `nsp-admin set-password`
gives it one.

## 4. Connections

| Setting | Example | What it does |
| --- | --- | --- |
| `NSP_TRUSTED_PROXIES` | `10.0.0.0/8` or `private` | Proxies whose `X-Forwarded-For` is believed (default: this machine only). Rate limits and logs use the address they report. |
| `NSP_RATE_USER`, `NSP_RATE_ANON`, `NSP_RATE_AUTH` | `20/60`, `10/30`, `5/10` | Requests a second / burst, per signed-in user, per address without a session, and for sign-in. SOS and gateway callbacks are never limited. |
| `NSP_PUBLIC_URL`, `NSP_EMERGENCY_NUMBER` | `https://api.example.gov`, `112` | Links in CAP feeds and Twilio signatures; the number in SMS and USSD replies. |
| `NSP_INBOUND_TOKEN` (secret) | random | Reports by SMS and USSD: the token in the gateway's callback URL (`/api/v1/inbound/...`). Empty = off. |
| `NSP_CAP_SENDER`, `NSP_CAP_FEEDS`, `NSP_CAP_POLL` | `warnings@example.gov`, feed URLs, `2m` | Public warnings in CAP 1.2: who they are from, and other agencies' feeds passed on to phones. |
| `NSP_EXCHANGE_KEY` (secret), `NSP_EXCHANGE_NAME` | `nsp-admin exchange-key` | Sharing incidents with partner deployments; partners are added in Access → Partners. |
| `FCM_SERVICE_ACCOUNT_FILE` | path | Push through Firebase. |
| `NSP_UNIFIEDPUSH_HOSTS`, `NSP_VAPID_KEY` (secret), `NSP_VAPID_SUBJECT` | `push.example.gov` | Push without Firebase, through the deployment's own UnifiedPush server ([offline.md](offline.md)). |
| `NSP_MAP_STYLE_URL` | `/tiles/style.json` | Street map from the deployment's own tiles, no Mapbox ([offline.md](offline.md)). |
| `NSP_DB_POOL_SIZE` | `8` | Database connections for everything else (default 4, or one per CPU; `pool_max_conns` in `DATABASE_URL` wins). Raise it only if `/metrics` shows requests waiting (`nsp_db_pool_waited_acquires_total`) while the database has spare CPU. |
| `NSP_SOS_POOL_SIZE` | `4` | Database connections kept for SOS reports alone. |

## 5. Apps

- Build the app with the deployment's API address, and Firebase settings
  (`--dart-define=FIREBASE_*`) unless push goes through UnifiedPush only.
  Do not pass `ENABLE_ADS` for an official build.
- Never set `NSP_ALLOW_DEFAULT_PASSWORD` outside a developer's machine.
- Serve the dashboard over HTTPS (cookies are then marked Secure), or set
  `NSP_SECURE_COOKIES=true` behind a proxy that does not say it is HTTPS.
