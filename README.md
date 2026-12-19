# Cave à Vin — Mono-repo

Gestionnaire de cave à vin pour tablette murale (Samsung Galaxy Tab 2 10.1 sous LineageOS 14.1 / Android 7.1.2) + serveur Go / SQLite.

## Structure

- `backend/` — API REST en Go + SQLite (`modernc.org/sqlite`, pur Go sans CGO) + page web mobile de scan code-barres (`/scan/{id}`) + `Dockerfile`
- `android/` — Application Android native en Kotlin (Views/XML, `minSdk 25`, mode paysage plein écran / kiosque, génération de QR code de scan)
- `docker-compose.yaml` — Déploiement Docker / Dokploy avec volume persistant `caveavin_data:/app/data`

## Démarrage rapide

### Déploiement Docker / Dokploy
```bash
docker compose up -d --build
```
La base SQLite est stockée dans `/app/data/caveavin.db` (volume `caveavin_data`).

> **Note caméra mobile :** pour que la caméra du téléphone fonctionne sur `/scan/{id}`, le serveur doit être accessible en **HTTPS** (ex. derrière Traefik / Dokploy). L'URL des QR codes est déduite automatiquement de `X-Forwarded-Proto` / `X-Forwarded-Host`, ou forcée via `PUBLIC_BASE_URL`.

### Backend en local (Go)
```bash
cd backend
go run ./cmd/server -port=8080 -db=./cave.db
```

### Android (Kotlin)
```bash
cd android
export JAVA_HOME="/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home"
export ANDROID_HOME="$HOME/Library/Android/sdk"
./gradlew assembleDebug
# Si la tablette est branchée en USB :
./gradlew installDebug
```
