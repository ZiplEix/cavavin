# Cave à Vin — Mono-repo

Gestionnaire multi-caves (famille) pour tablette murale (Samsung Galaxy Tab 2 10.1 sous LineageOS 14.1 / Android 7.1.2) + serveur Go / SQLite.

## Structure

- `backend/` — API REST en Go + SQLite (`modernc.org/sqlite`, pur Go sans CGO), gestion de comptes multi-caves, webhook Discord pour les demandes de compte, dashboard admin web (`/admin`), et scanner mobile (`/scan/{id}`)
- `android/` — Application Android native en Kotlin (Views/XML, `minSdk 25`, mode paysage plein écran / kiosque, connexion / demande de compte, QR code de scan)
- `docker-compose.yaml` — Déploiement Docker / Dokploy avec volume persistant `caveavin_data:/app/data`

## Variables d'environnement (Dokploy / Docker)

- `ADMIN_USERNAME` — identifiant admin initial (défaut `baptiste` dans Compose)
- `ADMIN_DISPLAY_NAME` — nom affiché de la cave admin (défaut `Baptiste`)
- `ADMIN_PASSWORD` — mot de passe admin initial *(à définir dans Dokploy)*
- `DISCORD_WEBHOOK_URL` — URL du webhook Discord qui reçoit chaque demande de compte
- `PUBLIC_BASE_URL` — *(optionnel)* force l'URL publique HTTPS des QR codes et liens `/admin`

## Démarrage rapide

### Déploiement Docker / Dokploy
```bash
docker compose up -d --build
```
La base SQLite (comptes, sessions, demandes et bouteilles de toutes les caves) est stockée dans `/app/data/caveavin.db` (volume `caveavin_data`).

- **Dashboard admin & création de comptes :** `https://<ton-domaine>/admin`
- **Page connexion / demande de compte :** `https://<ton-domaine>/login`

### Backend en local (Go)
```bash
cd backend
go run ./cmd/server -port=8080 -db=./cave.db -admin-user=baptiste -admin-password=admin
```

### Android (Kotlin)
```bash
cd android
export JAVA_HOME="/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home"
export ANDROID_HOME="$HOME/Library/Android/sdk"
./gradlew assembleRelease
```

### Publier une mise à jour OTA vers toutes les tablettes
1. Incrémente `versionCode` et `versionName` dans `android/app/build.gradle.kts`.
2. Lance le script (ou uploade `android/app/build/outputs/apk/release/app-release.apk` depuis `https://<ton-domaine>/admin`) :
```bash
./scripts/publish-apk.sh https://<ton-domaine> baptiste "Description des nouveautés"
```
> **Important :** sauvegarde `android/release.keystore` et `android/keystore.properties` (non suivis par Git). Toutes les mises à jour futures doivent être signées avec cette même clé pour pouvoir s'installer par-dessus l'appli existante.

