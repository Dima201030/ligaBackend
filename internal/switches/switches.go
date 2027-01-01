package switches

import "strings"

const KindTab = "tab"

// Tabs are the organizer menu items, in cabinet order.
var Tabs = []struct {
	Key   string
	Label string
}{
	{"overview", "Обзор"},
	{"tournaments", "Турниры"},
	{"matches", "Матчи и счёт"},
	{"bracket", "Генератор сеток"},
	{"panel", "Панель"},
	{"players", "Игроки"},
	{"applications", "Заявки игроков"},
	{"ratings", "Рейтинг"},
	{"clubs", "Клубы"},
	{"content", "Контент"},
	{"analytics", "Аналитика"},
	{"admins", "Панель управления администраторами"},
	{"audit", "Журнал действий"},
}

var tabSet = func() map[string]struct{} {
	out := make(map[string]struct{}, len(Tabs))
	for _, tab := range Tabs {
		out[tab.Key] = struct{}{}
	}
	return out
}()

var elementKinds = map[string]struct{}{
	"tournament":        {},
	"match":             {},
	"registration":      {},
	"team":              {},
	"team_tie":          {},
	"tournament_image":  {},
	"player":            {},
	"application":       {},
	"rating":            {},
	"club":              {},
	"court":             {},
	"member":            {},
	"news":              {},
	"news_image":        {},
	"event":             {},
	"page":              {},
	"identity_conflict": {},
	"audit":             {},
}

func KnownTab(key string) bool {
	_, ok := tabSet[key]
	return ok
}

func KnownKind(kind string) bool {
	if kind == KindTab {
		return true
	}
	_, ok := elementKinds[kind]
	return ok
}

func TabLabel(key string) string {
	for _, tab := range Tabs {
		if tab.Key == key {
			return tab.Label
		}
	}
	return key
}

// TabForOrganizerAPI maps an organizer API path to the menu tab that owns it.
// Empty string means the path is not tied to a switchable tab.
func TabForOrganizerAPI(path string) string {
	path = strings.TrimPrefix(path, "/api/organizer")
	switch {
	case path == "/switches" || strings.HasPrefix(path, "/switches/"):
		return ""
	case strings.HasPrefix(path, "/capabilities"), strings.Contains(path, "/capabilities"):
		return "admins"
	case strings.HasPrefix(path, "/analytics"):
		return "analytics"
	case strings.HasPrefix(path, "/audit-logs"):
		return "audit"
	case strings.HasPrefix(path, "/applications"):
		return "applications"
	case strings.HasPrefix(path, "/news"), strings.HasPrefix(path, "/events"), strings.HasPrefix(path, "/pages"):
		return "content"
	case strings.HasPrefix(path, "/ratings"):
		return "ratings"
	case strings.HasPrefix(path, "/courts"), strings.HasPrefix(path, "/members"), strings.HasPrefix(path, "/clubs"), path == "/club":
		return "clubs"
	case strings.HasPrefix(path, "/players"), strings.HasPrefix(path, "/identity"):
		return "players"
	case strings.Contains(path, "/bracket"):
		return "bracket"
	case path == "/matches" || strings.HasPrefix(path, "/matches/") || strings.Contains(path, "/matches"):
		return "matches"
	case strings.HasPrefix(path, "/tournaments"), strings.HasPrefix(path, "/teams"), strings.HasPrefix(path, "/team-ties"), strings.HasPrefix(path, "/files"):
		return "tournaments"
	default:
		return ""
	}
}

// ExtraTabs are additional tabs that must also be on for a nested tournament action.
func ExtraTabs(path string) []string {
	path = strings.TrimPrefix(path, "/api/organizer")
	if strings.HasPrefix(path, "/tournaments/") && (strings.Contains(path, "/matches") || strings.Contains(path, "/bracket") || strings.Contains(path, "/teams") || strings.Contains(path, "/team-ties") || strings.Contains(path, "/registrations") || strings.Contains(path, "/ratings")) {
		return []string{"tournaments"}
	}
	return nil
}
