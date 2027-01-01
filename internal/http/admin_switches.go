package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
	"github.com/Dima201030/ligaBackend/internal/switches"
	"github.com/jackc/pgx/v5"
)

type switchState struct {
	off map[string]map[string]struct{}
}

type switchCacheKey struct{}

func (st switchState) hidden(kind, key string) bool {
	if st.off == nil || key == "" {
		return false
	}
	keys := st.off[kind]
	if keys == nil {
		return false
	}
	_, ok := keys[key]
	return ok
}

func (s *Server) loadSwitchState(ctx context.Context) (switchState, error) {
	if cached, ok := ctx.Value(switchCacheKey{}).(switchState); ok {
		return cached, nil
	}
	state := switchState{off: map[string]map[string]struct{}{}}
	if s.store == nil || s.store.Pool == nil {
		return state, nil
	}
	rows, err := s.store.Pool.Query(ctx, `SELECT kind, item_key FROM admin_switches WHERE enabled = false`)
	if err != nil {
		// Migration may not be applied yet in a partial rollout; treat as all on.
		if strings.Contains(err.Error(), "admin_switches") {
			return state, nil
		}
		return state, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, key string
		if err := rows.Scan(&kind, &key); err != nil {
			return state, err
		}
		if state.off[kind] == nil {
			state.off[kind] = map[string]struct{}{}
		}
		state.off[kind][key] = struct{}{}
	}
	return state, rows.Err()
}

func (s *Server) requestSwitchState(r *http.Request) switchState {
	state, err := s.loadSwitchState(r.Context())
	if err != nil {
		return switchState{off: map[string]map[string]struct{}{}}
	}
	return state
}

func (s *Server) switchHidden(r *http.Request, kind, key string) bool {
	return s.requestSwitchState(r).hidden(kind, key)
}

func (s *Server) tabDisabled(r *http.Request, tab string) bool {
	if tab == "" {
		return false
	}
	return s.switchHidden(r, switches.KindTab, tab)
}

func (s *Server) requireAdminTab(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tab := switches.TabForOrganizerAPI(r.URL.Path)
		if s.tabDisabled(r, tab) {
			writeError(w, http.StatusNotFound, "switched_off", "Раздел выключен")
			return
		}
		for _, extra := range switches.ExtraTabs(r.URL.Path) {
			if s.tabDisabled(r, extra) {
				writeError(w, http.StatusNotFound, "switched_off", "Раздел выключен")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) rejectHidden(w http.ResponseWriter, r *http.Request, kind, key, message string) bool {
	if s.switchHidden(r, kind, key) {
		writeError(w, http.StatusNotFound, "not_found", message)
		return true
	}
	return false
}

func (s *Server) disabledTabs(r *http.Request) []string {
	state := s.requestSwitchState(r)
	out := make([]string, 0)
	for _, tab := range switches.Tabs {
		if state.hidden(switches.KindTab, tab.Key) {
			out = append(out, tab.Key)
		}
	}
	return out
}

type switchWriteRequest struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Enabled *bool  `json:"enabled"`
	Label   string `json:"label"`
}

func (s *Server) handleSwitchState(w http.ResponseWriter, r *http.Request) {
	state, err := s.loadSwitchState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить выключатели")
		return
	}
	disabled := make([]map[string]string, 0)
	for kind, keys := range state.off {
		for key := range keys {
			disabled = append(disabled, map[string]string{"kind": kind, "key": key})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"disabled_tabs": s.disabledTabs(r),
		"disabled":      disabled,
	})
}

func (s *Server) handleGetAdminSwitches(w http.ResponseWriter, r *http.Request) {
	if !s.actorIsCapabilityEditor(r) {
		writeError(w, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}
	state, err := s.loadSwitchState(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить выключатели")
		return
	}
	tabs := make([]map[string]any, 0, len(switches.Tabs))
	for _, tab := range switches.Tabs {
		tabs = append(tabs, map[string]any{
			"key":     tab.Key,
			"label":   tab.Label,
			"enabled": !state.hidden(switches.KindTab, tab.Key),
		})
	}
	disabled := make([]map[string]any, 0)
	rows, err := s.store.Pool.Query(r.Context(), `
		SELECT kind, item_key, label
		FROM admin_switches
		WHERE enabled = false AND kind <> 'tab'
		ORDER BY kind, label, item_key`)
	if err != nil && !strings.Contains(err.Error(), "admin_switches") {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить выключатели")
		return
	}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var kind, key, label string
			if scanErr := rows.Scan(&kind, &key, &label); scanErr != nil {
				writeError(w, http.StatusInternalServerError, "internal", "Не удалось загрузить выключатели")
				return
			}
			if label == "" {
				label = key
			}
			disabled = append(disabled, map[string]any{"kind": kind, "key": key, "label": label, "enabled": false})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tabs": tabs, "disabled": disabled})
}

func (s *Server) handlePutAdminSwitch(w http.ResponseWriter, r *http.Request) {
	if !s.actorIsCapabilityEditor(r) {
		writeError(w, http.StatusForbidden, "forbidden", "Недостаточно прав")
		return
	}
	var req switchWriteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Некорректное тело запроса")
		return
	}
	kind := strings.TrimSpace(req.Kind)
	key := strings.TrimSpace(req.Key)
	if !switches.KnownKind(kind) || key == "" || len(key) > 80 {
		writeError(w, http.StatusBadRequest, "validation", "Некорректный выключатель")
		return
	}
	if kind == switches.KindTab && !switches.KnownTab(key) {
		writeError(w, http.StatusBadRequest, "validation", "Неизвестная вкладка")
		return
	}
	if req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "validation", "Укажите состояние")
		return
	}
	label := strings.TrimSpace(req.Label)
	if len(label) > 180 {
		label = label[:180]
	}
	if kind == switches.KindTab && label == "" {
		label = switches.TabLabel(key)
	}
	actor := auth.UserFromContext(r.Context())
	var actorID any
	if actor != nil {
		actorID = actor.ID
	}
	_, err := s.store.Pool.Exec(r.Context(), `
		INSERT INTO admin_switches (kind, item_key, enabled, label, updated_at, updated_by)
		VALUES ($1, $2, $3, $4, now(), $5)
		ON CONFLICT (kind, item_key) DO UPDATE
		SET enabled = EXCLUDED.enabled,
		    label = CASE WHEN EXCLUDED.label <> '' THEN EXCLUDED.label ELSE admin_switches.label END,
		    updated_at = now(),
		    updated_by = EXCLUDED.updated_by`,
		kind, key, *req.Enabled, label, actorID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "Не удалось сохранить выключатель")
		return
	}
	s.insertAudit(r, "admin.switch", kind, key, map[string]any{"enabled": *req.Enabled})
	writeJSON(w, http.StatusOK, map[string]any{"kind": kind, "key": key, "enabled": *req.Enabled})
}

func (s *Server) fileSwitchHidden(r *http.Request, fileID string) bool {
	if s.store == nil || s.store.Pool == nil || fileID == "" {
		return false
	}
	var imageID string
	err := s.store.Pool.QueryRow(r.Context(), `
		SELECT id::text FROM tournament_images WHERE file_id::text = $1
		UNION ALL
		SELECT id::text FROM news_post_images WHERE file_id::text = $1
		LIMIT 1`, fileID).Scan(&imageID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return false
		}
		return false
	}
	return s.switchHidden(r, "tournament_image", imageID) || s.switchHidden(r, "news_image", imageID)
}

func (s *Server) filterTeamTies(r *http.Request, in teamTiesJSON) teamTiesJSON {
	out := in
	out.Ties = make([]teamTieJSON, 0, len(in.Ties))
	for _, tie := range in.Ties {
		if s.switchHidden(r, "team_tie", tie.ID) {
			continue
		}
		out.Ties = append(out.Ties, tie)
	}
	return out
}

func (s *Server) filterMatches(r *http.Request, in []matchJSON) []matchJSON {
	out := make([]matchJSON, 0, len(in))
	for _, item := range in {
		if s.switchHidden(r, "match", item.ID) || s.switchHidden(r, "tournament", item.TournamentID) {
			continue
		}
		out = append(out, item)
	}
	return out
}
