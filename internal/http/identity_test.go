package httpapi

import "testing"

func TestNormalizeIdentityProvider(t *testing.T) {
	got, ok := normalizeIdentityProvider("Firebase")
	if !ok || got != "firebase" {
		t.Fatalf("expected firebase, got %q ok=%v", got, ok)
	}
	for _, in := range []string{"firebase", "apple", "a1"} {
		got, ok := normalizeIdentityProvider(in)
		if !ok || got != in {
			t.Fatalf("expected ok for %q, got %q ok=%v", in, got, ok)
		}
	}
	for _, in := range []string{"", "1x", "has-dash", "abcdefghijklmnopqrstuvwxyz0123456789"} {
		if _, ok := normalizeIdentityProvider(in); ok {
			t.Fatalf("expected reject for %q", in)
		}
	}
}

func TestNormalizeProviderUID(t *testing.T) {
	got, ok := normalizeProviderUID("  abc123  ")
	if !ok || got != "abc123" {
		t.Fatalf("got %q ok=%v", got, ok)
	}
	if _, ok := normalizeProviderUID(""); ok {
		t.Fatal("empty should fail")
	}
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	if _, ok := normalizeProviderUID(string(long)); ok {
		t.Fatal("overlong should fail")
	}
}

func TestNormalizeIdentityConflictReason(t *testing.T) {
	for _, in := range []string{"fio_mismatch", "phone_hint", "ambiguous_email", "manual", "FIO_MISMATCH"} {
		got, ok := normalizeIdentityConflictReason(in)
		if !ok {
			t.Fatalf("expected ok for %q", in)
		}
		if got != "fio_mismatch" && got != "phone_hint" && got != "ambiguous_email" && got != "manual" {
			t.Fatalf("unexpected reason %q", got)
		}
	}
	for _, in := range []string{"", "auto", "phone"} {
		if _, ok := normalizeIdentityConflictReason(in); ok {
			t.Fatalf("expected reject for %q", in)
		}
	}
}

func TestNamesEqualFoldForIdentityMerge(t *testing.T) {
	if !namesEqualFold("Иван", "Петров", "иван", "петров") {
		t.Fatal("expected fold match")
	}
	if namesEqualFold("Иван", "Петров", "Иван", "Сидоров") {
		t.Fatal("expected mismatch on last name")
	}
}

func TestPhoneDigitsForMatchIsHintOnly(t *testing.T) {
	// Reliable phone → last 10 digits for hint lookup, never for automerge.
	got := phoneDigitsForMatch("+7 (921) 555-12-34")
	if got != "9215551234" {
		t.Fatalf("got %q", got)
	}
	if phoneDigitsForMatch("+79990001122") != "" {
		t.Fatal("unreliable agent phone must not produce a hint key")
	}
}
