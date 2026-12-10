package httpapi

import (
	"testing"

	"github.com/Dima201030/ligaBackend/internal/db/sqlc"
)

func existingPublication() sqlc.NewsPost {
	return sqlc.NewsPost{
		Title:       "Старый заголовок",
		Excerpt:     "Старый лид",
		BodyJson:    []byte(`["Первый абзац"]`),
		Tag:         "Pairly",
		AuthorName:  "Организатор",
		Status:      sqlc.ContentStatusPublished,
		ReadingTime: 1,
	}
}

func TestBuildNewsUpdateChangesAuthorAndContent(t *testing.T) {
	params, err := buildNewsUpdate(existingPublication(), newsWriteRequest{
		Title:      "Новый заголовок",
		Excerpt:    "Новый лид",
		Body:       []string{"Первый", "Второй"},
		Tag:        "Итоги",
		AuthorName: "Иван Петров",
		Status:     "published",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if params.Title != "Новый заголовок" {
		t.Fatalf("title = %q", params.Title)
	}
	if params.AuthorName != "Иван Петров" {
		t.Fatalf("author = %q, want Иван Петров", params.AuthorName)
	}
	if params.Excerpt != "Новый лид" {
		t.Fatalf("excerpt = %q", params.Excerpt)
	}
	if params.Tag != "Итоги" {
		t.Fatalf("tag = %q", params.Tag)
	}
	body := existingBody(params.BodyJson)
	if len(body) != 2 || body[0] != "Первый" || body[1] != "Второй" {
		t.Fatalf("body = %#v", body)
	}
}

func TestBuildNewsUpdateKeepsFieldsOnPartialRequest(t *testing.T) {
	existing := existingPublication()
	params, err := buildNewsUpdate(existing, newsWriteRequest{Status: "archived"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if params.Title != existing.Title {
		t.Fatalf("title changed: %q", params.Title)
	}
	if params.AuthorName != existing.AuthorName {
		t.Fatalf("author changed: %q", params.AuthorName)
	}
	if params.Excerpt != existing.Excerpt {
		t.Fatalf("excerpt changed: %q", params.Excerpt)
	}
	if params.Status != sqlc.ContentStatusArchived {
		t.Fatalf("status = %q, want archived", params.Status)
	}
}

func TestBuildNewsUpdateRejectsShortTitle(t *testing.T) {
	if _, err := buildNewsUpdate(existingPublication(), newsWriteRequest{Title: "ok"}); err == nil {
		t.Fatal("expected validation error for short title")
	}
}

func TestBuildNewsUpdateRejectsUnknownStatus(t *testing.T) {
	if _, err := buildNewsUpdate(existingPublication(), newsWriteRequest{Status: "deleted"}); err == nil {
		t.Fatal("expected validation error for unknown status")
	}
}

func TestBuildNewsUpdateAllowsEmptyAuthorName(t *testing.T) {
	params, err := buildNewsUpdate(existingPublication(), newsWriteRequest{AuthorName: ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if params.AuthorName != "Организатор" {
		t.Fatalf("author = %q, want existing", params.AuthorName)
	}
}
