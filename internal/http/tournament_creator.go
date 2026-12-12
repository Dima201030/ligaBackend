package httpapi

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// resolveTournamentCreatorID interprets optional created_by_id.
// nil → keep fallback (actor on create, existing value on update).
// "" → clear (no public creator).
// uuid → that user, must exist.
func (s *Server) resolveTournamentCreatorID(ctx context.Context, raw *string, fallback pgtype.UUID) (pgtype.UUID, string) {
	if raw == nil {
		return fallback, ""
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return pgtype.UUID{}, ""
	}
	id, err := parseUUID(trimmed)
	if err != nil {
		return pgtype.UUID{}, "Некорректный идентификатор создателя"
	}
	if _, err := s.store.Queries.GetUserByID(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgtype.UUID{}, "Создатель турнира не найден"
		}
		return pgtype.UUID{}, "Не удалось проверить создателя"
	}
	return id, ""
}

func (s *Server) attachTournamentCreators(ctx context.Context, items []tournamentJSON) {
	if len(items) == 0 {
		return
	}
	ids := make([]pgtype.UUID, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if item.CreatedByID == "" {
			continue
		}
		if _, ok := seen[item.CreatedByID]; ok {
			continue
		}
		id, err := parseUUID(item.CreatedByID)
		if err != nil {
			continue
		}
		seen[item.CreatedByID] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return
	}
	rows, err := s.store.Queries.ListUserContactBriefsByIDs(ctx, ids)
	if err != nil {
		return
	}
	byID := make(map[string]creatorJSON, len(rows))
	for _, row := range rows {
		// Public payloads must not expose creator email (PII).
		byID[uuidString(row.ID)] = creatorJSON{
			ID:        uuidString(row.ID),
			FirstName: row.FirstName,
			LastName:  row.LastName,
		}
	}
	for i := range items {
		if c, ok := byID[items[i].CreatedByID]; ok {
			cp := c
			items[i].CreatedBy = &cp
		}
	}
}

func (s *Server) withTournamentCreator(ctx context.Context, tj tournamentJSON) tournamentJSON {
	items := []tournamentJSON{tj}
	s.attachTournamentCreators(ctx, items)
	return items[0]
}
