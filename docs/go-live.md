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
| `NSP_ID_CHECK` | `off` | Nigeria's NIN check; no other country has one yet. |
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

## 4. Apps

- Build the app with the deployment's API address and Firebase settings
  (`--dart-define=FIREBASE_*`). Do not pass `ENABLE_ADS` for an official
  build.
- Never set `NSP_ALLOW_DEFAULT_PASSWORD` outside a developer's machine.
- Serve the dashboard over HTTPS (cookies are then marked Secure), or set
  `NSP_SECURE_COOKIES=true` behind a proxy that does not say it is HTTPS.
