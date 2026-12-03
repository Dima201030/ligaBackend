# NIST PQC и ligaBackend

App-level криптография Pairly **не** переводится на ML-KEM / ML-DSA:

- пароли — Argon2id;
- секреты и uploads — AES-256-GCM + `APP_ENCRYPTION_KEY`;
- сессии — opaque token, в БД SHA-256.

Практический NIST PQC для Pairly = **hybrid TLS на nginx** (репозиторий
ligaMPushkin, `docs/PQC.md`, решение D-023).

Ротация master key приложения: `docs/KEY-ROTATION.md`.
