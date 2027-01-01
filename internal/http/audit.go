package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// insertAudit appends an immutable audit_log row. Failures are ignored so the
// primary mutation is not rolled back; callers that need transactional audit
// should InsertAuditLog themselves inside the tx.
func (s *Server) insertAudit(r *http.Request, action, entity, entityID string, diff map[string]any) {
	actor := auth.UserFromContext(r.Context())
	if actor == nil || s.store == nil {
		return
	}
	if diff == nil {
		diff = map[string]any{}
	}
	if _, ok := diff["club_id"]; !ok {
		diff["club_id"] = uuidString(s.currentClubID(r))
	}
	raw, err := json.Marshal(diff)
	if err != nil {
		raw = []byte(`{}`)
	}
	entityIDText := pgtype.Text{}
	if entityID != "" {
		entityIDText = pgtype.Text{String: entityID, Valid: true}
	}
	if _, err := s.store.Queries.InsertAuditLog(r.Context(), sqlc.InsertAuditLogParams{
		ActorID:   actor.ID,
		Action:    action,
		Entity:    entity,
		EntityID:  entityIDText,
		Diff:      raw,
		Ip:        auth.ClientIPAddr(r),
		UserAgent: auth.TextOrNull(r.UserAgent()),
	}); err != nil {
		log.Printf("audit insert %s %s: %v", action, entity, err)
	}
}

func (s *Server) handleListOrganizerAuditLogs(w http.ResponseWriter, r *http.Request) {
	clubID := s.currentClubID(r)
	clubIDStr := uuidString(clubID)
	limit := queryInt(r, "limit", 50, 1, 200)
	offset := queryInt(r, "offset", 0, 0, 100000)

	total, err := s.store.Queries.CountClubOrganizerAuditLogs(r.Context(), clubIDStr)
	if err != nil {
		log.Printf("audit count: %v", err)
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить журнал")
		return
	}
	rows, err := s.store.Queries.ListClubOrganizerAuditLogs(r.Context(), sqlc.ListClubOrganizerAuditLogsParams{
		ClubID:      clubIDStr,
		LimitCount:  int32(limit),
		OffsetCount: int32(offset),
	})
	if err != nil {
		log.Printf("audit list: %v", err)
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить журнал")
		return
	}

	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if s.switchHidden(r, "audit", strconv.FormatInt(row.ID, 10)) {
			continue
		}
		item := map[string]any{
			"id":         row.ID,
			"action":     row.Action,
			"entity":     row.Entity,
			"entity_id":  textOrEmpty(row.EntityID),
			"created_at": formatTS(row.CreatedAt),
		}
		if row.ActorID.Valid {
			item["actor_id"] = uuidString(row.ActorID)
		}
		if row.ActorEmail.Valid {
			item["actor_email"] = row.ActorEmail.String
		}
		name := stringsTrimJoin(row.ActorFirstName, row.ActorLastName)
		if name != "" {
			item["actor_name"] = name
		}
		if len(row.Diff) > 0 && string(row.Diff) != "null" {
			var diff any
			if err := json.Unmarshal(row.Diff, &diff); err == nil {
				item["diff"] = diff
			}
		}
		if row.Ip != nil {
			item["ip"] = row.Ip.String()
		}
		items = append(items, item)
	}

	clubSlug, clubName := s.currentClubMeta(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"club_id":   clubIDStr,
		"club_slug": clubSlug,
		"club_name": clubName,
		"total":     total,
		"limit":     limit,
		"offset":    offset,
		"items":     items,
	})
}

func textOrEmpty(t pgtype.Text) string {
	if !t.Valid {
		return ""
	}
	return t.String
}

func stringsTrimJoin(parts ...pgtype.Text) string {
	out := ""
	for _, p := range parts {
		if !p.Valid {
			continue
		}
		v := p.String
		if v == "" {
			continue
		}
		if out != "" {
			out += " "
		}
		out += v
	}
	return out
}
