# Ротация APP_ENCRYPTION_KEY

**Дата:** 2026-12-03  
**Связано:** Pairly PQC (D-023 / MP-139) — hygiene, не NIST PQC.  
**Полная dual-key re-encrypt миграция в коде не реализована.**

---

## Что шифрует ключ

| Данные | Как |
|---|---|
| Uploads на диске | `internal/files`: magic `PLYENC1`, AES-256-GCM; ключ = HMAC-SHA256 derive от `APP_ENCRYPTION_KEY` |
| Прочие AES-секреты | `internal/crypto.EncryptAESGCM` с тем же master key (если появятся в БД) |

Пароли (Argon2id) и session tokens (opaque + SHA-256) **не** зависят от
`APP_ENCRYPTION_KEY`. Смена ключа сама по себе сессии не инвалидирует.

---

## Плановая / инцидентная ротация (короткий runbook)

1. **Окно обслуживания.** API и mailworker остановить (`docker compose stop api mailworker` или systemd), UI можно оставить с empty-state.
2. **Бэкап.** Снять копию каталога uploads и `.env` (секрет не в git / не в чат).
3. **Новый ключ (32 байта, base64):**
   ```bash
   openssl rand -base64 32
   ```
4. **Вариант A — wipe encrypted uploads (быстрее, допустимо если файлы перезаливаемы):**
   - удалить зашифрованные объекты uploads (или весь uploads volume после бэкапа);
   - прописать новый `APP_ENCRYPTION_KEY` в `.env` на Pi;
   - поднять api/mailworker;
   - организатор заново загружает обложки при необходимости.
5. **Вариант B — offline re-encrypt (если wipe нельзя):**
   - одноразовый локальный скрипт/утилита: читать файлы со старым ключом, писать с новым (код dual-key в сервисе пока отсутствует);
   - только после успешной проверки — сменить env и стартовать api;
   - не делать «на живую» без бэкапа.
6. **Проверка:** `GET /api/health`; открыть известный `/api/files/{id}`; логин организатора.
7. **Старый ключ** хранить offline до уверенности, затем уничтожить.

---

## Чего не делать

- Не коммитить ключ и не печатать его в PR/чатах.
- Не внедрять ML-DSA / PQ JWT «вместо» ротации AES-ключа.
- Не менять LE/nginx сертификаты из-за ротации app key.

Hybrid TLS на nginx — отдельно: репозиторий ligaMPushkin, `docs/PQC.md`.
