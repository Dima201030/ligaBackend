package matches

import "testing"

func TestConfirmPhraseOK(t *testing.T) {
	title := "Новогодний турнир"
	cases := []struct {
		phrase string
		ok     bool
	}{
		{"", false},
		{"   ", false},
		{"сброс", false},
		{"СБРОС", true},
		{"  СБРОС  ", true},
		{title, true},
		{"  " + title + " ", true},
		{"Другое", false},
	}
	for _, tc := range cases {
		if got := ConfirmPhraseOK(tc.phrase, title); got != tc.ok {
			t.Fatalf("phrase %q: got %v want %v", tc.phrase, got, tc.ok)
		}
	}
}
